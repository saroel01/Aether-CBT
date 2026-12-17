<script lang="ts">
	import { onDestroy, onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { apiRequest, apiUrl } from '#lib/api/client.js';
	import {
		clearPendingSubmission,
		classifyWebhookDecline,
		confirmedSubmissionState,
		isSupersededExamLease,
		loadPendingSubmission,
		parseWebhookResponseMeta,
		savePendingSubmission,
		shouldAutoRetry,
		shouldClearPendingOnExit,
		updatePendingSubmissionState,
		type ClientSubmissionState,
		type SubmissionScope
	} from '#lib/exam/pendingSubmission.js';
	import { readStudentReceipt, receiptLabel } from '#lib/exam/studentReceipt.js';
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
	let forceSubmitSent = $state(false);
	let needsManualSubmit = $state(false);
	let timerReady = $state(false);
	let syncDelayed = $state(false);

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

	// Connection and retry state for captured final submissions
	let isOnline = $state(true);
	let wasOffline = false;
	let showReconnectedBanner = $state(false);
	let submissionPending = $state(false);
	let pendingPayload = $state<string | null>(null);
	let submissionState = $state<ClientSubmissionState>('local_only');
	let submissionReceiptId = $state('');
	let submissionErrorDetail = $state('');
	let receiptDisposition = $state<'rejected' | 'failed' | null>(null);
	let checkingReceipt = $state(false);
	let destroyed = false;
	let receiptCheckError = $state('');
	let localSaveFailed = $state(false);
	let localSaveError = $state('');
	let retryCount = $state(0);
	let isSubmitting = $state(false);

	// Iframe
	let iframeEl = $state<HTMLIFrameElement | null>(null);
	let iframeLoaded = $state(false);
	let iframeError = $state(false);
	let reopenedPage = $state(false);

	// Fullscreen & orientation
	let viewportWidth = $state(0);
	let viewportHeight = $state(0);
	let canFullscreen = $state(false);
	let isFullscreen = $state(false);
	let dismissPortraitHint = $state(false);

	// Use viewport height, which is unaffected by showing or hiding the hint.
	const isNarrowPortrait = $derived(viewportWidth > 0 && viewportWidth < 560 && viewportHeight > viewportWidth * 1.15);
	const timerTone = $derived(
		remainingSeconds > 0 && remainingSeconds <= 60
			? 'text-[var(--status-danger)]'
			: remainingSeconds > 0 && remainingSeconds <= 300
				? 'text-[var(--status-warning)]'
				: 'text-[var(--text-primary)]'
	);

	const resultVisible = $derived(submitted || submissionPending || lateRejected || quarantinedReview || receiptDisposition !== null || sessionSuperseded);
	const allowFinish = $derived(iframeLoaded && !iframeError && !locked && !resultVisible && !forceSubmitSent);

	// Timer handles cleaned up strictly onDestroy
	let tickTimer: ReturnType<typeof setInterval> | null = null;
	let resyncTimer: ReturnType<typeof setInterval> | null = null;
	let healthTimer: ReturnType<typeof setInterval> | null = null;
	let lockPollTimer: ReturnType<typeof setInterval> | null = null;
	let retryTimer: ReturnType<typeof setTimeout> | null = null;
	let iframeLoadTimer: ReturnType<typeof setTimeout> | null = null;
	let reconnectBannerTimer: ReturnType<typeof setTimeout> | null = null;
	let forceFallbackTimer: ReturnType<typeof setTimeout> | null = null;

	function clearAllTimers(): void {
		if (tickTimer) clearInterval(tickTimer);
		if (resyncTimer) clearInterval(resyncTimer);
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
		reopenedPage = true;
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

	function submissionStorage(): Storage | null {
		try {
			return typeof window !== 'undefined' ? window.localStorage : null;
		} catch {
			return null;
		}
	}

	// ---- Local retry for captured final submissions ----
	function savePendingPayload(
		rawPayload: string,
		state: ClientSubmissionState = 'local_only',
		meta?: { receiptId?: string; payloadHash?: string; lastHttpStatus?: number; lastError?: string }
	): boolean {
		if (!rawPayload) return false;
		const storage = submissionStorage();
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
			const storage = submissionStorage();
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
		receiptId?: string
	): void {
		if (retryTimer) {
			clearTimeout(retryTimer);
			retryTimer = null;
		}
		const storage = submissionStorage();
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
		submitted = true;
		receiptDisposition = null;
		showConfirmExit = false;
		showResultModal = true;
	}

	// A receipt can change after the first response or survive a lost response.
	// Query it before resending a saved payload, on open/reconnect, and on demand.
	async function checkSubmissionReceipt(showError = false): Promise<boolean> {
		if (!attemptToken || (submitted && submissionState === 'graded') || checkingReceipt) return false;
		checkingReceipt = true;
		receiptCheckError = '';
		try {
			const query = new URLSearchParams({ attempt_token: attemptToken, session_id: String(sessionId) });
			if (submissionReceiptId) query.set('receipt_id', submissionReceiptId);
			const res = await apiRequest<unknown>(`/student/submission-status?${query}`, { timeoutMs: 4000 });
			if (destroyed || (submitted && submissionState === 'graded')) return false;
			const record = readStudentReceipt(res.data, submissionReceiptId);
			if (!record) {
				if (showError) receiptCheckError = 'Status tanda terima belum dapat dipastikan.';
				return false;
			}
			if (record.state === 'accepted' || record.state === 'graded') {
				markAcceptedOrGraded(record.state, record.id);
			} else if (record.state === 'pending_review') {
				// Never replace a confirmed acceptance with a duplicate review receipt.
				if (!submitted) {
					receiptDisposition = null;
					markQuarantinedForReview(record.id, record.hash);
				}
			} else {
				if (retryTimer) clearTimeout(retryTimer);
				retryTimer = null;
				receiptDisposition = record.state;
				submitted = false;
				showResultModal = false;
				submissionReceiptId = record.id;
				lateRejected = false;
				quarantinedReview = false;
				submissionPending = false;
				// Do not discard a captured copy or retry a review decision.
				if (pendingPayload) savePendingPayload(pendingPayload, 'pending_review', {
					receiptId: record.id, payloadHash: record.hash
				});
			}
			return true;
		} catch {
			if (showError) receiptCheckError = 'Status belum dapat diperiksa. Coba lagi setelah tersambung.';
			return false;
		} finally {
			checkingReceipt = false;
		}
	}

	async function copyBackupPayload(): Promise<void> {
		if (!pendingPayload) return;
		try {
			await navigator.clipboard.writeText(pendingPayload);
			toastState.success('Cadangan disalin. Tunjukkan kepada pengawas.');
		} catch {
			toastState.warning('Gagal menyalin otomatis. Jangan tutup halaman ini dan panggil pengawas ruang.');
		}
	}

	function pauseSubmissionForLock(payload?: string, reason?: string): void {
		if (payload) savePendingPayload(payload, 'local_only', { lastHttpStatus: 403, lastError: reason });
		if (retryTimer) clearTimeout(retryTimer);
		retryTimer = null;
		locked = true;
		submissionPending = false;
		startLockPolling();
	}

	async function retrySubmission(): Promise<void> {
		if (locked || isSubmitting || !pendingPayload || submitted || !shouldAutoRetry(submissionState)) return;
		if (checkingReceipt) {
			scheduleNextRetry(1000);
			return;
		}
		isSubmitting = true;
		if (await checkSubmissionReceipt() || destroyed || !pendingPayload || submitted || locked || sessionSuperseded) {
			isSubmitting = false;
			return;
		}
		retryCount++;
		const controller = new AbortController();
		const deadline = setTimeout(() => controller.abort(), 12_000);

		try {
			const res = await fetch(apiUrl('/ispring/webhook'), {
				method: 'POST',
				redirect: 'error',
				signal: controller.signal,
				headers: {
					'Content-Type': 'application/x-www-form-urlencoded',
					'X-Aether-Client-Protocol': '2'
				},
				body: pendingPayload
			});
			const text = await res.text().catch(() => '');
			const meta = parseWebhookResponseMeta(res.status, res.headers, text);

			if (meta.submissionStatus === 'pending_review') {
				markQuarantinedForReview(meta.receiptId ?? '', meta.payloadHash, pendingPayload, meta.message);
				return;
			}

			if (meta.submissionStatus === 'accepted' || meta.submissionStatus === 'graded') {
				markAcceptedOrGraded(meta.submissionStatus, meta.receiptId);
				return;
			}

			if (meta.decline === 'locked') {
				pauseSubmissionForLock();
				return;
			}
			if (meta.decline === 'rejected_permanent') {
				markPermanentRejected(meta.message, pendingPayload, res.status);
				return;
			}

			scheduleNextRetry();
		} catch {
			isOnline = false;
			scheduleNextRetry();
		} finally {
			clearTimeout(deadline);
			isSubmitting = false;
		}
	}

	function scheduleNextRetry(initialDelay?: number): void {
		if (!shouldAutoRetry(submissionState)) return;
		if (retryTimer) clearTimeout(retryTimer);
		const delayMs = initialDelay ?? Math.min(30_000, 2000 * Math.pow(1.5, Math.min(retryCount, 8)));
		retryTimer = setTimeout(() => {
			void retrySubmission();
		}, delayMs);
	}

	function restorePendingSubmission(): void {
		const storage = submissionStorage();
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
		if (restored.record.state === 'local_only') submissionPending = true;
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
			if (isSupersededExamLease(err)) {
				markSessionSuperseded(err);
				return;
			}
			queueOfflineInfraction();
		}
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
		if (forceSubmitSent || resultVisible || checkingReceipt || locked) return;
		forceSubmitSent = true;
		showConfirmExit = false;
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
			if (!resultVisible) {
				needsManualSubmit = true;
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
			timerReady = true;
			syncDelayed = false;
			remainingSeconds = data.remaining_seconds;
			countdown = makeCountdown(deadlineFromServerRemaining(data.remaining_seconds));

			if (data.locked) {
				locked = true;
				startLockPolling();
			} else if (locked && !data.locked) {
				locked = false;
				stopLockPolling();
				toastState.success('Kunci sesi Anda telah dibuka oleh pengawas.');
				if (pendingPayload && shouldAutoRetry(submissionState)) {
					submissionPending = true;
					void retrySubmission();
				}
				// Keep the already-open iSpring document. Replacing it discards in-progress
				// answers in packages without resume support. The existing load-error
				// screen offers a manual retry if the player really isn't available.
			}

			if (data.force_submit || data.remaining_seconds <= 0) {
				triggerForceSubmit();
			}
		} catch (err: unknown) {
			if (isSupersededExamLease(err)) {
				markSessionSuperseded(err);
			} else syncDelayed = true;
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
		const controller = new AbortController();
		const deadline = setTimeout(() => controller.abort(), 4000);
		try {
			const res = await fetch(apiUrl('/health'), { cache: 'no-store', redirect: 'error', signal: controller.signal });
			if (res.ok && (await res.json())?.status === 'ok') {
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
					} else {
						void checkSubmissionReceipt();
					}
				}
				return;
			}
		} catch {
			// Fall through to offline state.
		} finally {
			clearTimeout(deadline);
		}
		isOnline = false;
		wasOffline = true;
	}

	function handleShimMessage(e: MessageEvent): void {
		if (e.origin !== window.location.origin || e.source !== iframeEl?.contentWindow) return;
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
			errorContentType?: string;
			payload?: string;
		} | null;
		if (!data || data.aether !== true) return;

		if (data.type === 'aether_submission_started') {
			if (!data.payload || resultVisible || locked) return;
			// Preserve a complete final report before relying on the reply.
			// This does not capture answers while the student is still working.
			savePendingPayload(data.payload);
			submissionPending = true;
			scheduleNextRetry(12_000);
		} else if (data.type === 'aether_result') {
			if (submitted) return;
			const confirmed = confirmedSubmissionState(data.status ?? 0, data.submissionStatus, data.receiptId, data.payloadHash);
			if (confirmed === 'pending_review') {
				markQuarantinedForReview(
					data.receiptId ?? '',
					data.payloadHash,
					data.payload,
					data.error
				);
				return;
			}
			if (confirmed === 'accepted' || confirmed === 'graded') {
				markAcceptedOrGraded(confirmed, data.receiptId);
				return;
			}
			const decline = classifyWebhookDecline(data.status ?? 0, data.error, data.errorContentType);
			if (decline === 'rejected_permanent') {
				markPermanentRejected(data.error, data.payload, data.status);
				return;
			}
			if (decline === 'locked') {
				pauseSubmissionForLock(data.payload, data.error);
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
				needsManualSubmit = true;
			}
		}
	}

	function handleEndExamConfirm(): void {
		showConfirmExit = false;
		triggerForceSubmit();
	}

	async function handleFinishAndExit(): Promise<void> {
		const storage = submissionStorage();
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

		reopenedPage = Boolean(authState.attempt.resumed) || performance.getEntriesByType('navigation').some((entry) => (entry as PerformanceNavigationTiming).type === 'reload');
		canFullscreen = supportsFullscreen();
		armIframeTimeout();
		restorePendingSubmission();
		if (submissionPending) void retrySubmission();
		else void checkSubmissionReceipt();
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
			if (next > 300 && next <= 600 && !warned10) {
				warned10 = true;
				toastState.info('Waktu tersisa 10 menit atau kurang.');
			} else if (next > 60 && next <= 300 && !warned5) {
				warned5 = true;
				toastState.warning('Waktu tersisa 5 menit atau kurang. Periksa kembali jawaban Anda.');
			} else if (next > 0 && next <= 60 && !warned1) {
				warned1 = true;
				toastState.error('Waktu tersisa 1 menit atau kurang. Jawaban akan dikirim otomatis.');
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

	onDestroy(() => {
		destroyed = true;
		clearAllTimers();
	});
</script>

<svelte:head>
	<title>{examLabel} | Aether CBT</title>
</svelte:head>

<svelte:window bind:innerWidth={viewportWidth} bind:innerHeight={viewportHeight} />

<div
	role="application"
	aria-label="Ruang ujian aktif"
	oncontextmenu={blockClipboardEvent}
	oncopy={blockClipboardEvent}
	oncut={blockClipboardEvent}
	onpaste={blockClipboardEvent}
	class="flex h-dvh flex-col overflow-hidden bg-[var(--bg-exam-stage)] text-[var(--text-primary)] select-none"
>
	<header class="flex min-h-12 shrink-0 items-center justify-between gap-2 border-b border-[var(--border-default)] bg-[var(--bg-surface)] px-3 py-1 sm:min-h-14 sm:gap-4 sm:px-5">
		<div class="min-w-0 max-[479px]:sr-only">
			<h1 class="t-body truncate font-semibold" title={examLabel}>{examLabel}</h1>
		</div>
		<div role="timer" aria-label="Sisa waktu ujian" class="tabular flex shrink-0 items-center gap-2 font-semibold {timerTone}">
			<Icon name="clock" size={17} />
			<span class="t-sm hidden font-medium min-[360px]:max-[479px]:inline lg:inline">Sisa waktu</span>
			<span class="text-lg tracking-tight">{timerReady ? formatHMS(remainingSeconds) : '--:--'}</span>
		</div>
		<div class="flex shrink-0 items-center gap-2 sm:gap-3">
			{#if canFullscreen}
				<div class="hidden sm:block">
					<Button variant="ghost" size="sm" onclick={handleFullscreenToggle} aria-label={isFullscreen ? 'Keluar layar penuh' : 'Mode layar penuh'}>
						<Icon name={isFullscreen ? 'minimize' : 'maximize'} size={16} />
					</Button>
				</div>
			{/if}
			<div class="hidden md:block"><ThemeToggle iconOnly /></div>
			<Button size="sm" onclick={() => (showConfirmExit = true)} disabled={!allowFinish}>
				{forceSubmitSent ? 'Mengirim…' : 'Akhiri ujian'}
			</Button>
		</div>
	</header>

	{#if !isOnline}
		<div role="alert" class="t-sm flex items-center gap-2 bg-[var(--status-danger-soft)] px-4 py-2 text-[var(--status-danger)]">
			<Icon name="wifi-off" size={16} class="shrink-0" />
			Koneksi terputus. Tetap di halaman ini dan beri tahu pengawas.
		</div>
	{:else if syncDelayed}
		<p role="status" class="t-sm bg-[var(--status-warning-soft)] px-4 py-2 text-[var(--status-warning)]">
			Waktu belum tersinkron. Jika berlanjut, hubungi pengawas.
		</p>
	{:else if showReconnectedBanner}
		<p role="status" class="t-sm bg-[var(--status-success-soft)] px-4 py-2 text-[var(--status-success)]">
			Koneksi tersambung kembali.
		</p>
	{/if}
	{#if reopenedPage && iframeLoaded && !iframeError && !resultVisible && !locked}
		<p role="status" class="t-sm bg-[var(--status-warning-soft)] px-4 py-2 text-[var(--status-warning)]">
			Periksa jawaban sebelum melanjutkan. Jawaban yang belum dikirim belum tentu dipulihkan.
		</p>
	{/if}
	{#if needsManualSubmit && !resultVisible}
		<p role="alert" class="t-sm bg-[var(--status-warning-soft)] px-4 py-2 text-[var(--status-warning)]">
			Jawaban belum dikonfirmasi. Tekan Kirim di lembar soal atau hubungi pengawas.
		</p>
	{:else if isNarrowPortrait && !dismissPortraitHint && isOnline}
		<div class="t-sm flex items-center justify-between gap-3 bg-[var(--bg-surface)] px-4 py-1">
			<p class="text-[var(--text-secondary)]">Putar perangkat agar soal lebih besar.</p>
			<button type="button" onclick={() => (dismissPortraitHint = true)} class="shrink-0 py-2 font-medium text-[var(--accent)]">Tutup</button>
		</div>
	{/if}

	<!-- Give the embedded player its actual viewport. An outer scale changes the
	     relationship between its pointer coordinates and drag targets. -->
	<main class="relative min-h-0 flex-1 overflow-hidden">
		{#if iframeError}
			<div role="alert" class="h-full overflow-y-auto px-4 py-6 text-center">
				<h2 class="t-section text-[var(--text-primary)]">Soal belum dapat ditampilkan</h2>
				<p class="t-body prose-measure mx-auto mt-2 text-[var(--text-secondary)]">
					Periksa koneksi lalu muat ulang soal. Jika masih kosong, hubungi pengawas.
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
			{#if !iframeLoaded}
				<p class="absolute inset-0 z-10 grid place-items-center bg-[var(--bg-exam-stage)] text-[var(--text-secondary)]" role="status">Memuat soal…</p>
			{/if}
			<iframe
				bind:this={iframeEl}
				id="exam-iframe"
				title="Lembar soal ujian"
				src={apiUrl('/exam/content/index.html')}
				sandbox="allow-scripts allow-same-origin allow-forms allow-popups"
				allow="fullscreen; autoplay"
				onload={onIframeLoad}
				class="block h-full w-full border-0 bg-white"
			></iframe>
		{/if}
	</main>
</div>

<!-- Confirm Early Exit Modal -->
<Modal open={showConfirmExit && allowFinish && !showCheatModal} onclose={() => (showConfirmExit = false)} title="Akhiri ujian sekarang?" size="sm">
	<p class="t-body text-[var(--text-secondary)]">
		<strong>{examLabel}</strong><br />
		Setelah dikirim, jawaban tidak dapat diubah. Tunggu konfirmasi penerimaan sebelum keluar.
	</p>
	{#snippet footer()}
		<Button variant="secondary" onclick={() => (showConfirmExit = false)}>Periksa lagi</Button>
		<Button variant="danger" onclick={handleEndExamConfirm}>Kirim dan akhiri</Button>
	{/snippet}
</Modal>

<!-- Anti-Cheat Warning Modal -->
<Modal open={showCheatModal && !locked && !resultVisible} title="Peringatan perpindahan layar" size="sm" closeOnBackdrop={false}>
	<p class="t-body text-[var(--text-secondary)]">
		Sistem mendeteksi Anda meninggalkan jendela ujian (pelanggaran ke-<span class="tabular font-semibold text-[var(--status-danger)]">{tabSwitchCount}</span>). Tetap berada di layar ujian agar sesi tidak terkunci otomatis oleh server.
	</p>
	{#snippet footer()}
		<Button variant="primary" onclick={() => (showCheatModal = false)}>Saya mengerti</Button>
	{/snippet}
</Modal>

<!-- Server Lock Overlay -->
<Modal open={locked && !submitted && !quarantinedReview && !receiptDisposition && !sessionSuperseded} title="Sesi ujian dikunci sementara" size="sm" closeOnBackdrop={false}>
	<div class="flex flex-col gap-3">
		<div class="inline-flex h-11 w-11 items-center justify-center rounded-lg bg-[var(--status-danger-soft)] text-[var(--status-danger)]">
			<Icon name="lock" size={20} />
		</div>
		<p class="t-body text-[var(--text-secondary)]">
			Angkat tangan dan minta pengawas membuka kunci. Halaman ini akan terbuka kembali secara otomatis.
		</p>
	</div>
</Modal>

<!-- Pending Offline Submission Retry Overlay -->
<Modal open={submissionPending && !submitted && !lateRejected && !quarantinedReview && !locked && !sessionSuperseded} title="Menunggu konfirmasi pengiriman" size="sm" closeOnBackdrop={false}>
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
				Salinan jawaban tersimpan di perangkat, tetapi belum dikonfirmasi oleh server. Jangan tutup halaman ini.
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
<Modal open={lateRejected && !submitted && !locked && !sessionSuperseded} title="Server menolak jawaban" size="sm" closeOnBackdrop={false}>
	<div class="flex flex-col gap-3">
		{#if localSaveFailed}
			<div class="rounded-lg border border-[var(--status-danger)]/40 bg-[var(--status-danger-soft)] px-3 py-2.5">
				<p class="t-sm font-semibold text-[var(--status-danger)]">Penyimpanan lokal perangkat gagal</p>
				<p class="t-dense mt-1 text-[var(--text-secondary)]">
					{localSaveError || 'Peramban tidak dapat menyimpan salinan jawaban.'} Jangan tutup halaman ini dan segera panggil pengawas ruang.
				</p>
			</div>
		{:else if pendingPayload}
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
<Modal open={quarantinedReview && !submitted} title="Menunggu pemeriksaan pengawas" size="sm" closeOnBackdrop={false}>
	<div class="flex flex-col gap-3">
		<div class="rounded-lg border border-[var(--status-warning)]/40 bg-[var(--status-warning-soft)] px-3 py-2.5">
			<p class="t-sm font-semibold text-[var(--status-warning)]">Jawaban belum dinilai</p>
			{#if submissionReceiptId}
				<p class="t-sm tabular [overflow-wrap:anywhere] mt-1 text-[var(--text-secondary)]">
					Kode tanda terima: <span class="font-semibold text-[var(--text-primary)]">{submissionReceiptId}</span>
				</p>
			{/if}
		</div>
		<p class="t-body text-[var(--text-secondary)]">
			Kiriman diterima untuk diperiksa. Tunjukkan tanda terima kepada pengawas.
		</p>
		{#if receiptCheckError}<p role="status" class="t-sm text-[var(--status-warning)]">{receiptCheckError}</p>{/if}
	</div>
	{#snippet footer()}
		{#if pendingPayload}
			<Button variant="secondary" onclick={() => void copyBackupPayload()}>
				Salin cadangan
			</Button>
		{/if}
		<Button variant="secondary" loading={checkingReceipt} onclick={() => void checkSubmissionReceipt(true)}>Cek status</Button>
		<Button variant="primary" onclick={handleFinishAndExit}>Kembali ke daftar sesi</Button>
	{/snippet}
</Modal>

{#if receiptDisposition}
	<Modal open={!submitted} title={receiptLabel(receiptDisposition)} size="sm" closeOnBackdrop={false}>
		<p class="t-body text-[var(--text-secondary)]">Tunjukkan tanda terima kepada pengawas.</p>
		<p class="t-sm tabular mt-2 [overflow-wrap:anywhere]">Kode tanda terima: <strong>{submissionReceiptId}</strong></p>
		{#snippet footer()}
			{#if pendingPayload}<Button variant="secondary" onclick={() => void copyBackupPayload()}>Salin cadangan</Button>{/if}
			<Button variant="primary" onclick={handleFinishAndExit}>Kembali ke daftar sesi</Button>
		{/snippet}
	</Modal>
{/if}

<!-- Session Superseded / Transferred Modal -->
<Modal open={sessionSuperseded && !submitted && !quarantinedReview && !receiptDisposition} title="Sesi pada perangkat ini tidak lagi aktif" size="sm" closeOnBackdrop={false}>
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
				Jawaban diterima dan penilaian selesai.
			{:else}
				Jawaban masuk antrean penilaian.
			{/if}
		</p>
		{#if receiptCheckError}<p role="status" class="t-sm text-[var(--status-warning)]">{receiptCheckError}</p>{/if}
		{#if submissionReceiptId}
			<p class="t-sm tabular [overflow-wrap:anywhere] rounded-lg border border-[var(--border-default)] bg-[var(--bg-subtle)] px-3 py-2 text-[var(--text-secondary)]">
				Kode tanda terima: <span class="font-semibold text-[var(--text-primary)]">{submissionReceiptId}</span>
			</p>
		{/if}
	</div>
	{#snippet footer()}
		{#if submissionState === 'accepted'}
			<Button variant="secondary" loading={checkingReceipt} onclick={() => void checkSubmissionReceipt(true)}>Cek status</Button>
		{/if}
		<Button variant="primary" onclick={handleFinishAndExit}>Kembali ke daftar sesi</Button>
	{/snippet}
</Modal>
