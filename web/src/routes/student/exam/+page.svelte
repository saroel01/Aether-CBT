<script lang="ts">
	import { onDestroy, onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { apiRequest, apiUrl } from '#lib/api/client.js';
	import {
		clearPendingSubmission,
		loadPendingSubmission,
		parseWebhookResponseMeta,
		savePendingSubmission,
		shouldAutoRetry,
		shouldClearPendingOnExit,
		updatePendingSubmissionState,
		type ClientSubmissionState,
		type SubmissionScope
	} from '#lib/exam/pendingSubmission.js';
	import { authState } from '#lib/stores/auth.svelte.js';
	import { toastState } from '#lib/stores/toast.svelte.js';
	import { deadlineFromServerRemaining, formatHMS, makeCountdown, type Countdown } from '#lib/timer.js';
	import type { InfractionData, RemainingTimeData } from '#lib/types/api.js';
	import { isMacOS, supportsFullscreen, toggleFullscreen } from '#lib/utils/platform.js';
	import Button from '#lib/components/ui/Button.svelte';
	import Icon from '#lib/components/ui/Icon.svelte';
	import Modal from '#lib/components/ui/Modal.svelte';
	import ThemeToggle from '#lib/components/ui/ThemeToggle.svelte';

	const OFFLINE_INFRACTIONS_PREFIX = 'aether_offline_infractions_v3';
	const INFRACTION_DEBOUNCE_MS = 1800;
	const IFRAME_LOAD_TIMEOUT_MS = 10_000;

	let tenantId = $state(1);
	let pesertaId = $state(0);
	let pesertaNoId = $state('');
	let sessionId = $state(0);
	let attemptToken = $state('');
	let examLabel = $state('Ujian berlangsung');

	// Countdown state (wall-clock anchored)
	let remainingSeconds = $state(0);
	let countdown: Countdown | null = null;
	let warned10 = false;
	let warned5 = false;
	let warned1 = false;
	let forceSubmitSent = false;

	// Anti-cheat & submission state
	let tabSwitchCount = $state(0);
	let showCheatModal = $state(false);
	let locked = $state(false);
	let submitted = $state(false);
	let showConfirmExit = $state(false);
	let showResultModal = $state(false);
	let lateRejected = $state(false);
	let quarantinedReview = $state(false);
	let sessionSuperseded = $state(false);
	let supersededMessage = $state('');
	let lastInfractionAt = 0;

	// Network & zero-data-loss retry state
	let isOnline = $state(true);
	let wasOffline = false;
	let showReconnectedBanner = $state(false);
	let submissionPending = $state(false);
	let pendingPayload = $state<string | null>(null);
	let submissionState = $state<ClientSubmissionState>('local_only');
	let submissionReceiptId = $state('');
	let submissionErrorDetail = $state('');
	let localSaveFailed = $state(false);
	let localSaveError = $state('');
	let retryCount = $state(0);
	let isSubmitting = $state(false);

	// Iframe & responsive scaling
	let iframeEl = $state<HTMLIFrameElement | null>(null);
	let nativeW = $state(984);
	let nativeH = $state(676);
	let stageW = $state(0);
	let stageH = $state(0);
	let stablePortraitH = 0;
	let iframeLoaded = $state(false);
	let iframeError = $state(false);

	// Fullscreen & orientation
	let canFullscreen = $state(false);
	let isFullscreen = $state(false);
	let dismissPortraitHint = $state(false);

	const effectiveH = $derived.by(() => {
		// Prevent mobile virtual keyboard resize from shrinking the iSpring canvas while typing.
		if (stageW > 0 && stageW < 640 && stablePortraitH > stageH && stageH < stablePortraitH * 0.72) {
			return stablePortraitH;
		}
		return stageH;
	});

	const scaleMetrics = $derived.by(() => {
		const w = stageW > 0 ? stageW : nativeW;
		const h = effectiveH > 0 ? effectiveH : nativeH;
		const s = Math.min(w / nativeW, h / nativeH);
		return {
			scale: s,
			offsetX: Math.max(0, (w - nativeW * s) / 2),
			offsetY: Math.max(0, (h - nativeH * s) / 2)
		};
	});

	const isNarrowPortrait = $derived(stageW > 0 && stageH > 0 && stageW < 560 && stageH > stageW * 1.15);
	const timerTone = $derived(
		remainingSeconds > 0 && remainingSeconds <= 60
			? 'text-[var(--status-danger)]'
			: remainingSeconds > 0 && remainingSeconds <= 300
				? 'text-[var(--status-warning)]'
				: 'text-[var(--text-primary)]'
	);

	// Progress debounce state
	let latestProgress: { answered: number; total: number } | null = null;
	let lastSentProgress = '';

	// Timer handles cleaned up strictly onDestroy
	let tickTimer: ReturnType<typeof setInterval> | null = null;
	let resyncTimer: ReturnType<typeof setInterval> | null = null;
	let progressTimer: ReturnType<typeof setInterval> | null = null;
	let healthTimer: ReturnType<typeof setInterval> | null = null;
	let lockPollTimer: ReturnType<typeof setInterval> | null = null;
	let retryTimer: ReturnType<typeof setTimeout> | null = null;
	let iframeLoadTimer: ReturnType<typeof setTimeout> | null = null;
	let reconnectBannerTimer: ReturnType<typeof setTimeout> | null = null;
	let forceFallbackTimer: ReturnType<typeof setTimeout> | null = null;

	function clearAllTimers(): void {
		if (tickTimer) clearInterval(tickTimer);
		if (resyncTimer) clearInterval(resyncTimer);
		if (progressTimer) clearInterval(progressTimer);
		if (healthTimer) clearInterval(healthTimer);
		if (lockPollTimer) clearInterval(lockPollTimer);
		if (retryTimer) clearTimeout(retryTimer);
		if (iframeLoadTimer) clearTimeout(iframeLoadTimer);
		if (reconnectBannerTimer) clearTimeout(reconnectBannerTimer);
		if (forceFallbackTimer) clearTimeout(forceFallbackTimer);
	}

	function armIframeTimeout(): void {
		if (iframeLoadTimer) clearTimeout(iframeLoadTimer);
		iframeLoadTimer = setTimeout(() => {
			if (!iframeLoaded) iframeError = true;
		}, IFRAME_LOAD_TIMEOUT_MS);
	}

	function reloadIframe(): void {
		iframeError = false;
		iframeLoaded = false;
		if (iframeEl) {
			const src = iframeEl.src;
			iframeEl.src = 'about:blank';
			requestAnimationFrame(() => {
				if (iframeEl) iframeEl.src = src;
			});
		}
		armIframeTimeout();
	}

	function onIframeLoad(): void {
		iframeLoaded = true;
		if (iframeLoadTimer) clearTimeout(iframeLoadTimer);
		try {
			const doc = iframeEl?.contentDocument;
			if (!doc) return;
			const contentType = (doc.contentType || '').toLowerCase();
			if (contentType && !contentType.includes('html')) {
				iframeError = true;
				return;
			}
			const rawText = (doc.body?.textContent ?? '').trim();
			const looksLikeJsonError =
				rawText.includes('Exam content is not available') ||
				(rawText.startsWith('{') && rawText.includes('"success":false')) ||
				Boolean(doc.querySelector('.json-formatter-container'));
			if (looksLikeJsonError || (doc.body && doc.body.innerHTML.replace(/\s/g, '').length < 80)) {
				iframeError = true;
				return;
			}
			iframeError = false;
			// Detect custom iSpring canvas dimensions if declared on body/player container.
			const playerRoot = doc.querySelector<HTMLElement>('#content, .player, [data-width]');
			if (playerRoot) {
				const dw = Number(playerRoot.getAttribute('data-width') || 0);
				const dh = Number(playerRoot.getAttribute('data-height') || 0);
				if (dw >= 400 && dh >= 300) {
					nativeW = dw;
					nativeH = dh;
				}
			}
		} catch {
			iframeError = false;
		}
	}

	function currentScope(): SubmissionScope {
		return {
			tenantId,
			pesertaId,
			pesertaNoId,
			sessionId,
			attemptToken
		};
	}

	function offlineInfractionsKey(): string {
		return `${OFFLINE_INFRACTIONS_PREFIX}:${tenantId}:${pesertaId}:${sessionId}:${attemptToken}`;
	}

	// ---- Zero-Data-Loss Submission Queue ----
	function savePendingPayload(
		rawPayload: string,
		state: ClientSubmissionState = 'local_only',
		meta?: { receiptId?: string; payloadHash?: string; lastHttpStatus?: number; lastError?: string }
	): boolean {
		if (!rawPayload) return false;
		const storage = typeof window !== 'undefined' ? window.localStorage : null;
		const res = savePendingSubmission(storage, currentScope(), rawPayload, {
			state,
			...meta
		});
		pendingPayload = res.record.body;
		submissionState = res.record.state;
		if (res.record.receiptId) submissionReceiptId = res.record.receiptId;
		if (!res.ok) {
			localSaveFailed = true;
			localSaveError = res.error ?? 'Gagal menulis cadangan jawaban ke penyimpanan lokal perangkat.';
			return false;
		}
		localSaveFailed = false;
		localSaveError = '';
		return true;
	}

	function markPermanentRejected(reason?: string, incomingPayload?: string, httpStatus = 409): void {
		if (retryTimer) {
			clearTimeout(retryTimer);
			retryTimer = null;
		}
		const payloadToKeep = incomingPayload || pendingPayload || '';
		if (payloadToKeep) {
			const storage = typeof window !== 'undefined' ? window.localStorage : null;
			const saved = updatePendingSubmissionState(storage, currentScope(), payloadToKeep, {
				state: 'rejected_permanent',
				lastHttpStatus: httpStatus,
				lastError: reason || 'Pengiriman ditolak server (melewati batas waktu atau sesi ditutup).'
			});
			pendingPayload = saved.record.body;
			if (!saved.ok) {
				localSaveFailed = true;
				localSaveError = saved.error ?? 'Penyimpanan lokal perangkat gagal menyimpan cadangan jawaban.';
			} else {
				localSaveFailed = false;
				localSaveError = '';
			}
		}
		submissionState = 'rejected_permanent';
		submissionErrorDetail =
			reason || 'Server menolak pengiriman otomatis karena melampaui batas toleransi waktu atau sesi telah ditutup.';
		submissionPending = false;
		isSubmitting = false;
		lateRejected = true;
		quarantinedReview = false;
	}

	function markQuarantinedForReview(
		receiptId: string,
		payloadHash?: string,
		incomingPayload?: string,
		detailMessage?: string
	): void {
		if (retryTimer) {
			clearTimeout(retryTimer);
			retryTimer = null;
		}
		const payloadToKeep = incomingPayload || pendingPayload || '';
		if (payloadToKeep) {
			savePendingPayload(payloadToKeep, 'pending_review', {
				receiptId,
				payloadHash,
				lastHttpStatus: 202,
				lastError: detailMessage
			});
		}
		submissionState = 'pending_review';
		if (receiptId) submissionReceiptId = receiptId;
		submissionErrorDetail =
			detailMessage ||
			'Kiriman terlambat diterima dalam antrean pemeriksaan pengawas dan belum menjadi nilai final.';
		submissionPending = false;
		isSubmitting = false;
		lateRejected = false;
		quarantinedReview = true;
	}

	function markAcceptedOrGraded(
		state: 'accepted' | 'graded',
		receiptId?: string,
		payloadHash?: string
	): void {
		if (retryTimer) {
			clearTimeout(retryTimer);
			retryTimer = null;
		}
		const storage = typeof window !== 'undefined' ? window.localStorage : null;
		clearPendingSubmission(storage, currentScope());
		pendingPayload = null;
		submissionPending = false;
		isSubmitting = false;
		lateRejected = false;
		quarantinedReview = false;
		localSaveFailed = false;
		localSaveError = '';
		submissionState = state;
		if (receiptId) submissionReceiptId = receiptId;
		if (payloadHash) {
			// Receipt verified by server hash.
		}
		submitted = true;
		showConfirmExit = false;
		showResultModal = true;
	}

	async function copyBackupPayload(): Promise<void> {
		if (!pendingPayload) return;
		try {
			await navigator.clipboard.writeText(pendingPayload);
			toastState.success('Salinan cadangan jawaban disalin ke clipboard. Tunjukkan ke pengawas ruang.');
		} catch {
			toastState.warning('Gagal menyalin otomatis. Jangan tutup halaman ini dan panggil pengawas ruang.');
		}
	}

	async function retrySubmission(): Promise<void> {
		if (isSubmitting || !pendingPayload || submitted || !shouldAutoRetry(submissionState)) return;
		isSubmitting = true;
		retryCount++;

		try {
			const res = await fetch(apiUrl('/ispring/webhook'), {
				method: 'POST',
				headers: {
					'Content-Type': 'application/x-www-form-urlencoded',
					'X-Aether-Client-Protocol': '2'
				},
				body: pendingPayload
			});
			const text = await res.text().catch(() => '');
			const meta = parseWebhookResponseMeta(res.status, res.headers, text);

			if (res.status === 202 || meta.submissionStatus === 'pending_review') {
				markQuarantinedForReview(meta.receiptId ?? '', meta.payloadHash, pendingPayload, meta.message);
				return;
			}

			if (res.ok) {
				const finalState = meta.submissionStatus === 'graded' ? 'graded' : 'accepted';
				markAcceptedOrGraded(finalState, meta.receiptId, meta.payloadHash);
				toastState.success(
					finalState === 'graded'
						? 'Jawaban ujian telah diterima dan dinilai oleh server.'
						: 'Jawaban ujian diterima server dan sedang diproses penilaian.'
				);
				return;
			}

			if (res.status >= 400 && res.status < 500 && res.status !== 408 && res.status !== 429) {
				if (res.status === 409) {
					markPermanentRejected(meta.message || text || 'grace period exceeded', pendingPayload, 409);
					return;
				}
				if (res.status === 403 && text.toLowerCase().includes('locked')) {
					locked = true;
					submissionPending = false;
					startLockPolling();
					return;
				}
				if (res.status === 403 || res.status === 400) {
					markPermanentRejected(meta.message || text || `HTTP ${res.status}`, pendingPayload, res.status);
					return;
				}
			}

			scheduleNextRetry();
		} catch {
			isOnline = false;
			scheduleNextRetry();
		} finally {
			isSubmitting = false;
		}
	}

	function scheduleNextRetry(): void {
		if (!shouldAutoRetry(submissionState)) return;
		if (retryTimer) clearTimeout(retryTimer);
		const delayMs = Math.min(30_000, 2000 * Math.pow(1.5, Math.min(retryCount, 8)));
		retryTimer = setTimeout(() => {
			void retrySubmission();
		}, delayMs);
	}

	function restorePendingSubmission(): void {
		const storage = typeof window !== 'undefined' ? window.localStorage : null;
		const restored = loadPendingSubmission(storage, currentScope());
		if (restored.error) {
			localSaveFailed = true;
			localSaveError = restored.error;
		}
		if (!restored.record) return;

		pendingPayload = restored.record.body;
		submissionState = restored.record.state;
		submissionReceiptId = restored.record.receiptId ?? '';
		submissionErrorDetail = restored.record.lastError ?? '';

		if (restored.record.state === 'rejected_permanent') {
			lateRejected = true;
			submissionPending = false;
			return;
		}
		if (restored.record.state === 'pending_review') {
			quarantinedReview = true;
			submissionPending = false;
			return;
		}
		if (restored.record.state === 'local_only') {
			submissionPending = true;
			void retrySubmission();
		}
	}

	// ---- Anti-Cheat & Offline Infraction Queue ----
	function queueOfflineInfraction(): void {
		try {
			const key = offlineInfractionsKey();
			const current = Number(localStorage.getItem(key) || '0');
			localStorage.setItem(key, String(current + 1));
		} catch {
			// Ignore.
		}
	}

	async function flushOfflineInfractions(): Promise<void> {
		if (!isOnline || submitted || locked || !sessionId || !pesertaId) return;
		const key = offlineInfractionsKey();
		let pending = 0;
		try {
			pending = Number(localStorage.getItem(key) || '0');
		} catch {
			return;
		}
		if (pending <= 0) return;
		try {
			localStorage.removeItem(key);
		} catch {
			// Ignore.
		}
		for (let i = 0; i < pending; i++) {
			await sendInfractionToServer();
			if (locked) break;
		}
	}

	async function sendInfractionToServer(): Promise<void> {
		try {
			const res = await apiRequest<InfractionData>('/student/infraction', {
				method: 'POST',
				body: {
					peserta_id: pesertaId,
					session_id: sessionId,
					attempt_token: attemptToken,
					device_id: authState.getDeviceId()
				}
			});
			tabSwitchCount = res.data.infraction_count;
			if (res.data.locked) {
				locked = true;
				showCheatModal = false;
				startLockPolling();
			}
		} catch (err: unknown) {
			if (isConflictSuperseded(err)) {
				markSessionSuperseded(err);
				return;
			}
			queueOfflineInfraction();
		}
	}

	function isConflictSuperseded(err: unknown): boolean {
		return typeof err === 'object' && err !== null && 'status' in err && (err as { status?: number }).status === 409;
	}

	function markSessionSuperseded(err: unknown): void {
		clearAllTimers();
		sessionSuperseded = true;
		supersededMessage =
			err instanceof Error && err.message
				? err.message
				: 'Sesi ujian pada perangkat ini telah dipindahkan ke perangkat lain atau ditutup oleh pengawas.';
	}

	function recordInfraction(): void {
		if (submitted || locked || lateRejected) return;
		const now = Date.now();
		if (now - lastInfractionAt < INFRACTION_DEBOUNCE_MS) return;
		lastInfractionAt = now;

		tabSwitchCount++;
		showCheatModal = true;
		if (!isOnline) {
			queueOfflineInfraction();
			return;
		}
		void sendInfractionToServer();
	}

	function handleVisibilityChange(): void {
		if (document.visibilityState === 'hidden') {
			recordInfraction();
		} else if (document.visibilityState === 'visible') {
			void syncRemainingTime();
		}
	}

	function handleWindowBlur(): void {
		// Ignore focus moving inside the same-origin iSpring iframe; only flag genuine
		// split-screen / dual-monitor / external application switches.
		setTimeout(() => {
			if (document.visibilityState === 'hidden') return;
			if (document.activeElement && document.activeElement === iframeEl) return;
			if (!document.hasFocus()) {
				recordInfraction();
			}
		}, 120);
	}

	function handleExamKeydown(e: KeyboardEvent): void {
		const mod = isMacOS() ? e.metaKey : e.ctrlKey;
		const key = e.key.toLowerCase();
		if (
			e.key === 'F12' ||
			e.key === 'F5' ||
			(mod && ['c', 'v', 'x', 'p', 's', 'u', 'r'].includes(key)) ||
			(mod && e.shiftKey && ['i', 'j', 'c'].includes(key)) ||
			(isMacOS() && e.metaKey && e.altKey && ['i', 'j', 'u'].includes(key))
		) {
			e.preventDefault();
			toastState.warning('Pintasan papan ketik ini dinonaktifkan selama ujian berlangsung.');
		}
	}

	function blockClipboardEvent(e: Event): void {
		const target = e.target as HTMLElement | null;
		if (target && (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA')) return;
		e.preventDefault();
	}

	// ---- Server Time Sync & Force Submit ----
	function triggerForceSubmit(): void {
		if (forceSubmitSent || submitted || lateRejected) return;
		forceSubmitSent = true;
		try {
			iframeEl?.contentWindow?.postMessage(
				{ type: 'aether_force_submit', aether: true },
				window.location.origin
			);
		} catch {
			// Ignore postMessage failure.
		}
		if (forceFallbackTimer) clearTimeout(forceFallbackTimer);
		forceFallbackTimer = setTimeout(() => {
			if (!submitted && !submissionPending && !lateRejected) {
				toastState.warning('Waktu ujian berakhir. Klik kirim pada lembar soal jika belum tertutup.');
			}
		}, 6000);
	}

	async function syncRemainingTime(): Promise<void> {
		if (!sessionId || !pesertaId || submitted || sessionSuperseded) return;
		try {
			const q = new URLSearchParams({
				peserta_id: String(pesertaId),
				session_id: String(sessionId),
				attempt_token: attemptToken,
				device_id: authState.getDeviceId()
			});
			const res = await apiRequest<RemainingTimeData>(`/student/remaining-time?${q.toString()}`);
			const data = res.data;
			remainingSeconds = data.remaining_seconds;
			countdown = makeCountdown(deadlineFromServerRemaining(data.remaining_seconds));

			if (data.locked) {
				locked = true;
				startLockPolling();
			} else if (locked && !data.locked) {
				locked = false;
				stopLockPolling();
				toastState.success('Kunci sesi Anda telah dibuka oleh pengawas.');
				reloadIframe();
			}

			if (data.force_submit || data.remaining_seconds <= 0) {
				triggerForceSubmit();
			}
		} catch (err: unknown) {
			if (isConflictSuperseded(err)) {
				markSessionSuperseded(err);
			}
			// Ignore transient network errors; health check handles offline banner.
		}
	}

	function startLockPolling(): void {
		if (lockPollTimer) return;
		lockPollTimer = setInterval(() => {
			if (!locked || submitted) {
				stopLockPolling();
				return;
			}
			void syncRemainingTime();
		}, 3000);
	}

	function stopLockPolling(): void {
		if (lockPollTimer) {
			clearInterval(lockPollTimer);
			lockPollTimer = null;
		}
	}

	async function pingHealth(): Promise<void> {
		try {
			const res = await fetch(apiUrl('/health'), { cache: 'no-store' });
			if (res.ok) {
				if (!isOnline || wasOffline) {
					isOnline = true;
					wasOffline = false;
					showReconnectedBanner = true;
					if (reconnectBannerTimer) clearTimeout(reconnectBannerTimer);
					reconnectBannerTimer = setTimeout(() => {
						showReconnectedBanner = false;
					}, 4000);
					void flushOfflineInfractions();
					if (submissionPending && pendingPayload && shouldAutoRetry(submissionState)) {
						void retrySubmission();
					}
				}
				return;
			}
		} catch {
			// Fall through to offline state.
		}
		isOnline = false;
		wasOffline = true;
	}

	function handleShimMessage(e: MessageEvent): void {
		if (e.origin !== window.location.origin) return;
		const data = e.data as {
			aether?: boolean;
			type?: string;
			ok?: boolean;
			quarantined?: boolean;
			status?: number;
			receiptId?: string;
			submissionStatus?: string;
			payloadHash?: string;
			error?: string;
			payload?: string;
			answered?: number;
			total?: number;
		} | null;
		if (!data || data.aether !== true) return;

		if (data.type === 'aether_result') {
			if (data.status === 202 || data.quarantined || data.submissionStatus === 'pending_review') {
				markQuarantinedForReview(
					data.receiptId ?? '',
					data.payloadHash,
					data.payload,
					data.error
				);
				return;
			}
			if (data.ok) {
				const finalState = data.submissionStatus === 'graded' ? 'graded' : 'accepted';
				markAcceptedOrGraded(finalState, data.receiptId, data.payloadHash);
				return;
			}
			if (data.status === 409) {
				markPermanentRejected(data.error, data.payload, 409);
				return;
			}
			if (data.status === 403 && (data.error ?? '').toLowerCase().includes('locked')) {
				if (data.payload) {
					savePendingPayload(data.payload, 'local_only', { lastHttpStatus: 403, lastError: data.error });
				}
				locked = true;
				submissionPending = false;
				startLockPolling();
				return;
			}
			if (data.payload) {
				savePendingPayload(data.payload, 'local_only', {
					lastHttpStatus: data.status,
					lastError: data.error
				});
				submissionPending = true;
				void retrySubmission();
			} else {
				toastState.warning('Pengiriman otomatis belum mendeteksi jawaban. Silakan klik tombol kirim di lembar soal.');
			}
		} else if (data.type === 'aether_progress') {
			if (typeof data.answered === 'number' && typeof data.total === 'number') {
				latestProgress = { answered: data.answered, total: data.total };
			}
		}
	}

	async function flushProgress(): Promise<void> {
		if (!latestProgress || submitted || locked || sessionSuperseded || !isOnline || !sessionId) return;
		const key = `${latestProgress.answered}/${latestProgress.total}`;
		if (key === lastSentProgress) return;
		lastSentProgress = key;
		try {
			await apiRequest('/student/progress', {
				method: 'POST',
				body: {
					peserta_id: pesertaId,
					session_id: sessionId,
					attempt_token: attemptToken,
					device_id: authState.getDeviceId(),
					answered_count: latestProgress.answered,
					total_questions: latestProgress.total
				}
			});
		} catch (err: unknown) {
			if (isConflictSuperseded(err)) {
				markSessionSuperseded(err);
				return;
			}
			lastSentProgress = '';
		}
	}

	function handleEndExamConfirm(): void {
		showConfirmExit = false;
		triggerForceSubmit();
	}

	async function handleFinishAndExit(): Promise<void> {
		const storage = typeof window !== 'undefined' ? window.localStorage : null;
		if (shouldClearPendingOnExit(submissionState)) {
			clearPendingSubmission(storage, currentScope());
			authState.clearAttempt();
		}
		try {
			localStorage.removeItem(offlineInfractionsKey());
		} catch {
			// Ignore.
		}
		await goto('/student/select-subject', { replaceState: true });
	}

	async function handleFullscreenToggle(): Promise<void> {
		isFullscreen = await toggleFullscreen();
	}

	onMount(() => {
		if (!authState.isAuthenticated || authState.role !== 'student' || !authState.attempt) {
			void goto('/student/select-subject', { replaceState: true });
			return;
		}
		tenantId = authState.tenantId;
		pesertaId = authState.attempt.pesertaId;
		pesertaNoId = authState.attempt.pesertaNoId;
		sessionId = authState.attempt.sessionId;
		attemptToken = authState.attempt.attemptToken;
		examLabel = authState.attempt.examLabel?.trim() || 'Ruang ujian';

		canFullscreen = supportsFullscreen();
		armIframeTimeout();
		restorePendingSubmission();
		void syncRemainingTime();

		const onFsChange = () => {
			isFullscreen = Boolean(document.fullscreenElement);
		};
		const onOnline = () => {
			void pingHealth();
		};
		const onOffline = () => {
			isOnline = false;
			wasOffline = true;
		};

		document.addEventListener('visibilitychange', handleVisibilityChange);
		window.addEventListener('blur', handleWindowBlur);
		window.addEventListener('keydown', handleExamKeydown);
		window.addEventListener('message', handleShimMessage);
		document.addEventListener('fullscreenchange', onFsChange);
		window.addEventListener('online', onOnline);
		window.addEventListener('offline', onOffline);

		tickTimer = setInterval(() => {
			if (!countdown || submitted || locked || iframeError) return;
			const next = countdown.remaining();
			remainingSeconds = next;
			if (next > 0 && next <= 600 && !warned10) {
				warned10 = true;
				toastState.info('Sisa waktu ujian 10 menit lagi.');
			} else if (next > 0 && next <= 300 && !warned5) {
				warned5 = true;
				toastState.warning('Sisa waktu ujian 5 menit lagi. Periksa kembali jawaban Anda.');
			} else if (next > 0 && next <= 60 && !warned1) {
				warned1 = true;
				toastState.error('Sisa waktu kurang dari 1 menit. Jawaban akan dikirim otomatis.');
			}
			if (next <= 0) {
				triggerForceSubmit();
			}
		}, 1000);

		resyncTimer = setInterval(() => {
			if (!iframeError) {
				void syncRemainingTime();
			}
		}, 15_000);

		progressTimer = setInterval(() => {
			void flushProgress();
		}, 5000);

		healthTimer = setInterval(() => {
			void pingHealth();
		}, 10_000);

		return () => {
			document.removeEventListener('visibilitychange', handleVisibilityChange);
			window.removeEventListener('blur', handleWindowBlur);
			window.removeEventListener('keydown', handleExamKeydown);
			window.removeEventListener('message', handleShimMessage);
			document.removeEventListener('fullscreenchange', onFsChange);
			window.removeEventListener('online', onOnline);
			window.removeEventListener('offline', onOffline);
		};
	});

	$effect(() => {
		if (stageW > 0 && stageW < 640 && stageH > stablePortraitH) {
			stablePortraitH = stageH;
		}
	});

	onDestroy(() => {
		clearAllTimers();
	});
</script>

<svelte:head>
	<title>{examLabel} | Aether CBT</title>
</svelte:head>

<div
	role="application"
	aria-label="Ruang ujian aktif"
	oncontextmenu={blockClipboardEvent}
	oncopy={blockClipboardEvent}
	oncut={blockClipboardEvent}
	onpaste={blockClipboardEvent}
	class="flex h-dvh flex-col overflow-hidden bg-[var(--bg-exam-stage)] text-[var(--text-primary)] select-none"
>
	<!-- Distraction-free single-row exam header -->
	<header class="z-20 flex h-14 shrink-0 items-center justify-between gap-3 border-b border-[var(--border-default)] bg-[var(--bg-surface)] px-4 sm:px-6">
		<div class="min-w-0">
			<h1 class="t-body truncate font-semibold text-[var(--text-primary)]">{examLabel}</h1>
		</div>

		<div class="flex shrink-0 items-center gap-2 sm:gap-3">
			<div
				aria-live="off"
				class="tabular flex items-center gap-1.5 rounded-lg border border-[var(--border-default)] bg-[var(--bg-subtle)] px-3 py-1.5 font-semibold {timerTone}"
			>
				<Icon name="clock" size={15} />
				<span class="t-sm min-w-[4.5rem] text-center">{formatHMS(remainingSeconds)}</span>
			</div>

			{#if canFullscreen}
				<Button
					variant="ghost"
					size="sm"
					onclick={handleFullscreenToggle}
					title={isFullscreen ? 'Keluar layar penuh' : 'Mode layar penuh'}
					class="hidden sm:inline-flex"
				>
					<Icon name={isFullscreen ? 'minimize' : 'maximize'} size={16} />
				</Button>
			{/if}

			<div class="hidden md:block">
				<ThemeToggle iconOnly />
			</div>

			<Button variant="danger" size="sm" onclick={() => (showConfirmExit = true)} disabled={submitted || locked || iframeError}>
				<span>Akhiri ujian</span>
			</Button>
		</div>
	</header>

	<!-- Offline / Reconnected / Portrait banners (only when actually triggered) -->
	{#if !isOnline}
		<div class="flex flex-wrap items-center justify-between gap-2 border-b border-[var(--status-danger)]/35 bg-[var(--status-danger-soft)] px-4 py-2 text-[var(--status-danger)]">
			<div class="flex items-center gap-2">
				<Icon name="wifi-off" size={16} />
				<span class="t-sm font-medium">Koneksi ke server terputus. Tetap kerjakan soal, jawaban akan disinkronkan saat terhubung kembali.</span>
			</div>
		</div>
	{:else if showReconnectedBanner}
		<div class="flex items-center gap-2 border-b border-[var(--status-success)]/35 bg-[var(--status-success-soft)] px-4 py-2 text-[var(--status-success)]">
			<Icon name="check" size={16} />
			<span class="t-sm font-medium">Koneksi kembali tersambung.</span>
		</div>
	{/if}

	{#if isNarrowPortrait && !dismissPortraitHint}
		<div class="flex items-center justify-between gap-3 border-b border-[var(--border-default)] bg-[var(--bg-surface)] px-4 py-2">
			<p class="t-sm text-[var(--text-secondary)]">
				Putar perangkat ke posisi mendatar (lanskap) agar tampilan soal lebih besar dan nyaman dibaca.
			</p>
			<button
				type="button"
				onclick={() => (dismissPortraitHint = true)}
				class="t-sm shrink-0 font-medium text-[var(--accent)]"
			>
				Tutup
			</button>
		</div>
	{/if}

	<!-- Responsive iSpring Exam Canvas -->
	<main
		class="relative flex-1 overflow-hidden"
		bind:clientWidth={stageW}
		bind:clientHeight={stageH}
	>
		{#if iframeError}
			<div class="flex h-full flex-col items-center justify-center p-6 text-center">
				<h2 class="t-section text-[var(--text-primary)]">Soal belum dapat ditampilkan</h2>
				<p class="t-body prose-measure mt-2 text-[var(--text-secondary)]">
					Paket soal mungkin belum terpasang atau koneksi jaringan ruangan terganggu. Tetap di tempat dan hubungi pengawas ruang.
				</p>
				<div class="mt-6 flex flex-wrap items-center justify-center gap-3">
					<Button variant="primary" onclick={reloadIframe}>
						<Icon name="refresh" size={16} />
						<span>Muat ulang soal</span>
					</Button>
					<Button variant="secondary" onclick={handleFinishAndExit}>
						<span>Kembali ke daftar ujian</span>
					</Button>
				</div>
			</div>
		{:else}
			<div
				style="width: {nativeW}px; height: {nativeH}px; transform: translate({scaleMetrics.offsetX}px, {scaleMetrics.offsetY}px) scale({scaleMetrics.scale}); transform-origin: top left;"
				class="overflow-hidden bg-white shadow-[var(--shadow-surface)]"
			>
				<iframe
					bind:this={iframeEl}
					id="exam-iframe"
					title="Lembar soal ujian"
					src={apiUrl('/exam/content/index.html')}
					sandbox="allow-scripts allow-same-origin allow-forms allow-popups"
					allow="fullscreen; autoplay"
					onload={onIframeLoad}
					class="h-full w-full border-0"
				></iframe>
			</div>
		{/if}
	</main>
</div>

<!-- Confirm Early Exit Modal -->
<Modal bind:open={showConfirmExit} title="Akhiri ujian sekarang?" size="sm">
	<p class="t-body text-[var(--text-secondary)]">
		Sistem akan mengirimkan seluruh jawaban yang telah Anda pilih ke server dan menutup sesi ujian ini. Pastikan seluruh soal sudah diperiksa.
	</p>
	{#snippet footer()}
		<Button variant="secondary" onclick={() => (showConfirmExit = false)}>Kembali mengerjakan</Button>
		<Button variant="danger" onclick={handleEndExamConfirm}>Kirim dan akhiri</Button>
	{/snippet}
</Modal>

<!-- Anti-Cheat Warning Modal -->
<Modal bind:open={showCheatModal} title="Peringatan perpindahan layar" size="sm" closeOnBackdrop={false}>
	<p class="t-body text-[var(--text-secondary)]">
		Sistem mendeteksi Anda meninggalkan jendela ujian (pelanggaran ke-<span class="tabular font-semibold text-[var(--status-danger)]">{tabSwitchCount}</span>). Tetap berada di layar ujian agar sesi tidak terkunci otomatis oleh server.
	</p>
	{#snippet footer()}
		<Button variant="primary" onclick={() => (showCheatModal = false)}>Saya mengerti</Button>
	{/snippet}
</Modal>

<!-- Server Lock Overlay -->
<Modal open={locked} title="Sesi ujian dikunci sementara" size="sm" closeOnBackdrop={false}>
	<div class="flex flex-col gap-3">
		<div class="inline-flex h-11 w-11 items-center justify-center rounded-lg bg-[var(--status-danger-soft)] text-[var(--status-danger)]">
			<Icon name="lock" size={20} />
		</div>
		<p class="t-body text-[var(--text-secondary)]">
			Sesi Anda dikunci karena batas pelanggaran perpindahan layar tercapai. Silakan angkat tangan dan hubungi pengawas ruang untuk membuka kunci. Halaman ini akan terbuka otomatis setelah pengawas menyetujui.
		</p>
	</div>
</Modal>

<!-- Pending Offline Submission Retry Overlay -->
<Modal open={submissionPending && !submitted && !lateRejected && !quarantinedReview} title="Menyinkronkan jawaban ke server" size="sm" closeOnBackdrop={false}>
	<div class="flex flex-col gap-3">
		{#if localSaveFailed}
			<div class="rounded-lg border border-[var(--status-danger)]/40 bg-[var(--status-danger-soft)] px-3 py-2.5">
				<p class="t-sm font-semibold text-[var(--status-danger)]">Gagal menyimpan cadangan di perangkat</p>
				<p class="t-dense mt-1 text-[var(--text-secondary)]">
					{localSaveError || 'Penyimpanan lokal peramban gagal ditulis.'} Jangan tutup atau muat ulang halaman ini sebelum server mengonfirmasi penerimaan atau pengawas membantu Anda.
				</p>
			</div>
		{:else}
			<p class="t-body text-[var(--text-secondary)]">
				Status: <span class="font-semibold text-[var(--text-primary)]">Tersimpan di perangkat, belum diterima server</span>. Sistem sedang mengirim ulang otomatis (percobaan ke-<span class="tabular font-semibold">{retryCount}</span>). Jangan tutup halaman ini sebelum selesai.
			</p>
		{/if}
	</div>
	{#snippet footer()}
		{#if pendingPayload}
			<Button variant="secondary" onclick={() => void copyBackupPayload()}>
				Salin cadangan
			</Button>
		{/if}
		<Button variant="primary" loading={isSubmitting} onclick={() => void retrySubmission()}>
			Coba kirim sekarang
		</Button>
	{/snippet}
</Modal>

<!-- Late / Permanent Rejection (409) Modal: preserves local payload, never claims server acceptance -->
<Modal open={lateRejected} title={localSaveFailed ? 'Gagal menyimpan cadangan dan belum diterima server' : 'Tersimpan di perangkat, belum diterima server'} size="sm" closeOnBackdrop={false}>
	<div class="flex flex-col gap-3">
		{#if localSaveFailed}
			<div class="rounded-lg border border-[var(--status-danger)]/40 bg-[var(--status-danger-soft)] px-3 py-2.5">
				<p class="t-sm font-semibold text-[var(--status-danger)]">Penyimpanan lokal perangkat gagal</p>
				<p class="t-dense mt-1 text-[var(--text-secondary)]">
					{localSaveError || 'Browser tidak dapat menyimpan salinan ke localStorage.'} Jangan tutup halaman ini dan segera panggil pengawas ruang.
				</p>
			</div>
		{:else}
			<div class="rounded-lg border border-[var(--status-warning)]/40 bg-[var(--status-warning-soft)] px-3 py-2.5">
				<p class="t-sm font-semibold text-[var(--status-warning)]">Tersimpan di perangkat, belum diterima server</p>
				<p class="t-dense mt-1 text-[var(--text-secondary)]">
					Pengiriman otomatis dihentikan karena penolakan permanen dari server ({submissionErrorDetail || 'melewati batas toleransi waktu'}). Salinan jawaban Anda tetap dipertahankan di perangkat ini untuk pemulihan.
				</p>
			</div>
		{/if}
		<p class="t-body text-[var(--text-secondary)]">
			Tetap berada di tempat duduk dan segera hubungi pengawas ruang. Jangan hapus data peramban sampai pengawas selesai mencatat pemeriksaan.
		</p>
	</div>
	{#snippet footer()}
		{#if pendingPayload}
			<Button variant="secondary" onclick={() => void copyBackupPayload()}>
				Salin cadangan
			</Button>
		{/if}
		<Button variant="primary" onclick={handleFinishAndExit}>Kembali ke daftar sesi</Button>
	{/snippet}
</Modal>

<!-- Quarantined Late Submission (202 Pending Review) Modal -->
<Modal open={quarantinedReview} title="Menunggu pemeriksaan pengawas" size="sm" closeOnBackdrop={false}>
	<div class="flex flex-col gap-3">
		<div class="rounded-lg border border-[var(--status-warning)]/40 bg-[var(--status-warning-soft)] px-3 py-2.5">
			<p class="t-sm font-semibold text-[var(--status-warning)]">Status: Menunggu pemeriksaan pengawas (belum dinilai)</p>
			{#if submissionReceiptId}
				<p class="t-dense tabular mt-1 text-[var(--text-secondary)]">
					Kode tanda terima: <span class="font-semibold text-[var(--text-primary)]">{submissionReceiptId}</span>
				</p>
			{/if}
		</div>
		<p class="t-body text-[var(--text-secondary)]">
			{submissionErrorDetail || 'Kiriman Anda diterima dalam antrean pemeriksaan karena melewati batas waktu atau sesi telah ditutup. Jawaban belum menjadi nilai final sebelum diputuskan oleh pengawas ruang atau admin.'}
		</p>
	</div>
	{#snippet footer()}
		{#if pendingPayload}
			<Button variant="secondary" onclick={() => void copyBackupPayload()}>
				Salin cadangan
			</Button>
		{/if}
		<Button variant="primary" onclick={handleFinishAndExit}>Kembali ke daftar sesi</Button>
	{/snippet}
</Modal>

<!-- Session Superseded / Transferred Modal -->
<Modal open={sessionSuperseded} title="Sesi pada perangkat ini tidak lagi aktif" size="sm" closeOnBackdrop={false}>
	<p class="t-body text-[var(--text-secondary)]">
		{supersededMessage || 'Sesi ujian Anda telah dipindahkan ke perangkat lain atau ditutup oleh pengawas ruang. Perangkat ini tidak dapat lagi memperbarui jawaban.'}
	</p>
	{#snippet footer()}
		<Button variant="primary" onclick={handleFinishAndExit}>Kembali ke daftar sesi</Button>
	{/snippet}
</Modal>

<!-- Submission Accepted / Graded Modal -->
<Modal open={showResultModal} title={submissionState === 'graded' ? 'Jawaban ujian sudah dinilai' : 'Jawaban ujian diterima server'} size="sm" closeOnBackdrop={false}>
	<div class="flex flex-col gap-3">
		<p class="t-body text-[var(--text-secondary)]">
			{#if submissionState === 'graded'}
				Seluruh jawaban Anda telah diterima dan selesai dinilai oleh server Aether CBT.
			{:else}
				Seluruh jawaban Anda telah diterima dengan aman oleh server dan sedang dalam antrean penilaian otomatis.
			{/if}
		</p>
		{#if submissionReceiptId}
			<p class="t-dense tabular rounded-lg border border-[var(--border-default)] bg-[var(--bg-subtle)] px-3 py-2 text-[var(--text-secondary)]">
				Kode tanda terima server: <span class="font-semibold text-[var(--text-primary)]">{submissionReceiptId}</span>
			</p>
		{/if}
	</div>
	{#snippet footer()}
		<Button variant="primary" onclick={handleFinishAndExit}>Selesai dan keluar sesi</Button>
	{/snippet}
</Modal>
