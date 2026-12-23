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
	import { readStudentReceipt } from '#lib/exam/studentReceipt.js';
	import { authState } from '#lib/stores/auth.svelte.js';
	import { toastState } from '#lib/stores/toast.svelte.js';
	import { deadlineFromServerRemaining, formatHMS, makeCountdown, type Countdown } from '#lib/timer.js';
	import type { InfractionData, RemainingTimeData } from '#lib/types/api.js';
	import { isMacOS, supportsFullscreen, toggleFullscreen } from '#lib/utils/platform.js';
	import Button from '#lib/components/ui/Button.svelte';
	import Icon from '#lib/components/ui/Icon.svelte';
	import Modal from '#lib/components/ui/Modal.svelte';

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
	let leavingPage = false;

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
	// The result page of the quiz shows the score and a review with the correct answers.
	const sheetClosed = $derived(submitted || quarantinedReview);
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
		// Time can run out before the questions have loaded; the first request got lost then.
		if (forceSubmitSent) requestFinalAnswers();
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
				if (showError) receiptCheckError = 'Status jawaban belum dapat dipastikan.';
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
			if (showError) receiptCheckError = 'Status belum dapat diperiksa. Coba lagi setelah jaringan tersambung.';
			return false;
		} finally {
			checkingReceipt = false;
		}
	}

	async function copyBackupPayload(): Promise<void> {
		if (!pendingPayload) return;
		try {
			await navigator.clipboard.writeText(pendingPayload);
			toastState.success('Cadangan disalin.');
		} catch {
			toastState.warning('Cadangan tidak dapat disalin. Jangan tutup halaman ini dan panggil pengawas.');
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
				: 'Ujian ini sudah dipindahkan ke perangkat lain atau ditutup pengawas.';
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

	// A reload and a real departure look the same while the page unloads. Remember the unload
	// and decide on return: a reload is free, coming back any other way counts once.
	function leftPageKey(): string {
		return `aether_exam_left:${tenantId}:${pesertaId}:${sessionId}`;
	}

	function handlePageHide(): void {
		leavingPage = true;
		// A page that was already hidden has been counted by the visibility change.
		if (document.visibilityState === 'hidden' || locked || resultVisible) return;
		try {
			localStorage.setItem(leftPageKey(), '1');
		} catch {
			// Ignore.
		}
	}

	function handleReturn(byReload: boolean): void {
		leavingPage = false;
		try {
			const left = localStorage.getItem(leftPageKey()) !== null;
			localStorage.removeItem(leftPageKey());
			if (left && !byReload) recordInfraction();
		} catch {
			// Ignore.
		}
	}

	function handlePageShow(event: PageTransitionEvent): void {
		if (event.persisted) handleReturn(false);
	}

	/** True only when this very page was reloaded, not a login page reloaded earlier in the tab. */
	function openedByReload(): boolean {
		return performance.getEntriesByType('navigation').some(
			(entry) =>
				(entry as PerformanceNavigationTiming).type === 'reload' && new URL(entry.name).pathname === window.location.pathname
		);
	}

	function handleVisibilityChange(): void {
		if (leavingPage) return;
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
			if (leavingPage || document.visibilityState === 'hidden') return;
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
			toastState.warning('Tombol pintas tidak dapat dipakai saat ujian.');
		}
	}

	function blockClipboardEvent(e: Event): void {
		const target = e.target as HTMLElement | null;
		if (target && (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA')) return;
		e.preventDefault();
	}

	// ---- Server Time Sync & Force Submit ----
	function requestFinalAnswers(): void {
		try {
			iframeEl?.contentWindow?.postMessage(
				{ type: 'aether_force_submit', aether: true },
				window.location.origin
			);
		} catch {
			// Ignore postMessage failure.
		}
	}

	function triggerForceSubmit(): void {
		if (forceSubmitSent || resultVisible || checkingReceipt || locked) return;
		forceSubmitSent = true;
		showConfirmExit = false;
		requestFinalAnswers();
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
				toastState.success('Pengawas sudah membuka kunci. Silakan lanjutkan.');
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
			restored?: boolean;
		} | null;
		if (!data || data.aether !== true) return;

		if (data.type === 'aether_quiz_opened') {
			if (data.restored) reopenedPage = false;
		} else if (data.type === 'aether_submission_started') {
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

		handleReturn(openedByReload());
		window.addEventListener('pagehide', handlePageHide);
		window.addEventListener('pageshow', handlePageShow);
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
				toastState.info('Waktu tinggal kurang dari 10 menit.');
			} else if (next > 60 && next <= 300 && !warned5) {
				warned5 = true;
				toastState.warning('Waktu tinggal kurang dari 5 menit. Periksa kembali jawaban Anda.');
			} else if (next > 0 && next <= 60 && !warned1) {
				warned1 = true;
				toastState.error('Waktu tinggal kurang dari 1 menit. Jawaban akan dikumpulkan otomatis.');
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
			window.removeEventListener('pagehide', handlePageHide);
			window.removeEventListener('pageshow', handlePageShow);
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
	<header class="flex min-h-14 shrink-0 items-center gap-2 border-b border-[var(--border-default)] bg-[var(--bg-surface)] px-3 py-1 sm:gap-4 sm:px-5">
		<div class="min-w-0 flex-1 max-[359px]:sr-only">
			<h1 class="t-body truncate font-semibold" title={examLabel}>{examLabel}</h1>
		</div>
		<div role="timer" aria-label="Sisa waktu ujian" class="tabular flex shrink-0 items-center gap-2 font-semibold max-[359px]:flex-1 {timerTone}">
			<Icon name="clock" size={17} />
			<span class="t-sm hidden font-medium lg:inline">Sisa waktu</span>
			<span class="text-xl">{timerReady ? formatHMS(remainingSeconds) : '--:--'}</span>
		</div>
		<div class="flex shrink-0 items-center gap-2">
			{#if canFullscreen}
				<div class="hidden sm:block">
					<Button variant="ghost" size="sm" onclick={handleFullscreenToggle} aria-label={isFullscreen ? 'Keluar layar penuh' : 'Mode layar penuh'}>
						<Icon name={isFullscreen ? 'minimize' : 'maximize'} size={18} />
					</Button>
				</div>
			{/if}
			<Button size="sm" onclick={() => (showConfirmExit = true)} disabled={!allowFinish}>
				{forceSubmitSent ? 'Mengirim…' : 'Selesai'}
			</Button>
		</div>
	</header>

	{#if !isOnline}
		<div role="alert" class="t-sm flex items-center gap-2 bg-[var(--status-warning-soft)] px-4 py-2 font-medium text-[var(--status-warning)]">
			<Icon name="wifi-off" size={16} class="shrink-0" />
			Jaringan terputus. Jangan tutup halaman ini dan panggil pengawas.
		</div>
	{:else if syncDelayed}
		<p role="status" class="t-sm bg-[var(--status-warning-soft)] px-4 py-2 text-[var(--status-warning)]">
			Waktu belum diperbarui. Jika terus begini, panggil pengawas.
		</p>
	{:else if showReconnectedBanner}
		<p role="status" class="t-sm bg-[var(--status-success-soft)] px-4 py-2 text-[var(--status-success)]">
			Jaringan tersambung lagi.
		</p>
	{/if}
	{#if reopenedPage && iframeLoaded && !iframeError && !resultVisible && !locked}
		<p role="status" class="t-sm bg-[var(--status-warning-soft)] px-4 py-2 text-[var(--status-warning)]">
			Periksa jawaban sebelum melanjutkan. Jawaban yang belum dikumpulkan bisa jadi tidak kembali.
		</p>
	{/if}
	{#if needsManualSubmit && !resultVisible}
		<p role="alert" class="t-sm bg-[var(--status-warning-soft)] px-4 py-2 font-medium text-[var(--status-warning)]">
			Jawaban belum pasti terkirim. Tekan Kirim di lembar soal atau panggil pengawas.
		</p>
	{:else if isNarrowPortrait && !dismissPortraitHint && isOnline}
		<div class="t-sm flex items-center justify-between gap-3 bg-[var(--bg-surface)] px-4">
			<p class="text-[var(--text-secondary)]">Putar ponsel agar soal lebih besar.</p>
			<button type="button" onclick={() => (dismissPortraitHint = true)} class="min-h-11 shrink-0 px-2 font-medium text-[var(--accent)]">Tutup</button>
		</div>
	{/if}

	<!-- Give the embedded player its actual viewport. An outer scale changes the
	     relationship between its pointer coordinates and drag targets. -->
	<main class="relative min-h-0 flex-1 overflow-hidden">
		{#if iframeError}
			<div role="alert" class="h-full overflow-y-auto px-4 py-6 text-center">
				<h2 class="t-section text-[var(--text-primary)]">Soal belum dapat ditampilkan</h2>
				<p class="t-body prose-measure mx-auto mt-2 text-[var(--text-secondary)]">
					Muat ulang soal. Jika masih kosong, panggil pengawas.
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
		{:else if !sheetClosed}
			{#if !iframeLoaded}
				<p class="absolute inset-0 z-10 grid place-items-center bg-[var(--bg-exam-stage)] text-[var(--text-secondary)]" role="status">Memuat soal…</p>
			{:else if resultVisible}
				<div class="absolute inset-0 z-10 bg-[var(--bg-exam-stage)]"></div>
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

<!-- Three messages for disruptions: sent, still sending, call the supervisor. Details for staff stay closed. -->
{#snippet staffSummary()}
	<summary class="flex min-h-11 cursor-pointer items-center gap-1.5 font-medium">
		Untuk pengawas
		<Icon name="chevron-down" size={16} class="transition-[rotate] duration-150 ease-[var(--ease-out)] [details[open]_&]:rotate-180" />
	</summary>
{/snippet}

{#snippet backupButton()}
	{#if pendingPayload}
		<Button variant="secondary" size="sm" class="mt-2" onclick={() => void copyBackupPayload()}>
			<Icon name="copy" size={16} /> Salin cadangan
		</Button>
	{/if}
{/snippet}

{#snippet receiptCode()}
	{#if submissionReceiptId}
		<p class="t-body tabular [overflow-wrap:anywhere] rounded-xl bg-[var(--bg-subtle)] px-4 py-3 select-text">
			<span class="t-sm block text-[var(--text-muted)]">Kode tanda terima</span>
			<strong class="font-semibold">{submissionReceiptId}</strong>
		</p>
	{/if}
{/snippet}

<Modal open={showConfirmExit && allowFinish && !showCheatModal} onclose={() => (showConfirmExit = false)} title="Kumpulkan jawaban sekarang?" size="sm">
	<p class="t-body text-[var(--text-secondary)]">
		<strong>{examLabel}</strong><br />
		Jawaban yang sudah dikumpulkan tidak dapat diubah. Tunggu sampai muncul tanda terkirim sebelum keluar.
	</p>
	{#snippet footer()}
		<Button variant="secondary" onclick={() => (showConfirmExit = false)}>Periksa lagi</Button>
		<Button onclick={handleEndExamConfirm}>Kumpulkan</Button>
	{/snippet}
</Modal>

<Modal open={showCheatModal && !locked && !resultVisible} title="Anda keluar dari layar ujian" size="sm" closeOnBackdrop={false}>
	<p class="t-body text-[var(--text-secondary)]">
		Tetap di layar ujian. Jika terus terulang, ujian akan dikunci. Tercatat <strong class="tabular text-[var(--status-warning)]">{tabSwitchCount} kali</strong>.
	</p>
	{#snippet footer()}
		<Button onclick={() => (showCheatModal = false)}>Lanjutkan ujian</Button>
	{/snippet}
</Modal>

<Modal open={locked && !submitted && !quarantinedReview && !receiptDisposition && !sessionSuperseded} title="Angkat tangan, panggil pengawas" size="sm" closeOnBackdrop={false}>
	<div class="flex items-start gap-3">
		<Icon name="lock" size={22} class="mt-0.5 shrink-0 text-[var(--status-warning)]" />
		<p class="t-body text-[var(--text-secondary)]">
			Ujian Anda dikunci. Minta pengawas membuka kunci. Halaman ini akan terbuka kembali sendiri.
		</p>
	</div>
</Modal>

<Modal open={submissionPending && !submitted && !lateRejected && !quarantinedReview && !locked && !sessionSuperseded} title="Sedang mengirim, jangan tutup halaman ini" size="sm" closeOnBackdrop={false}>
	<div class="flex flex-col gap-3">
		{#if localSaveFailed}
			<p class="t-body rounded-xl bg-[var(--status-danger-soft)] px-4 py-3 font-medium text-[var(--status-danger)]" role="alert">
				Angkat tangan, panggil pengawas. Jangan tutup atau muat ulang halaman ini, karena jawaban tidak dapat dicadangkan di perangkat ini.
			</p>
		{:else}
			<p class="t-body text-[var(--text-secondary)]">
				Jawaban Anda belum pasti diterima. Tunggu di halaman ini, pengiriman diulang otomatis. Jika lama, panggil pengawas.
			</p>
		{/if}
		<details class="t-sm text-[var(--text-secondary)]">
			{@render staffSummary()}
			<div class="[overflow-wrap:anywhere] select-text">
				{#if localSaveError}<p>{localSaveError}</p>{/if}
				{#if submissionReceiptId}<p class="tabular">Kode tanda terima: {submissionReceiptId}</p>{/if}
				<p>{localSaveFailed ? 'Cadangan belum tersimpan di perangkat ini.' : 'Cadangan jawaban tersimpan di perangkat ini.'}</p>
				{@render backupButton()}
			</div>
		</details>
	</div>
	{#snippet footer()}
		<Button loading={isSubmitting} onclick={() => void retrySubmission()}>Coba kirim sekarang</Button>
	{/snippet}
</Modal>

<!-- Permanent rejection: the local copy is kept and nothing claims the answer was accepted. -->
<Modal open={lateRejected && !submitted && !locked && !sessionSuperseded} title="Angkat tangan, panggil pengawas" size="sm" closeOnBackdrop={false}>
	<div class="flex flex-col gap-3">
		<p class="t-body rounded-xl bg-[var(--status-danger-soft)] px-4 py-3 font-semibold text-[var(--status-danger)]" role="alert">
			Jawaban yang dikirim dari perangkat ini ditolak.
		</p>
		<p class="t-body text-[var(--text-secondary)]">
			Tetap di tempat duduk. Jangan tutup halaman ini sebelum pengawas memeriksanya.
			{#if localSaveFailed}Jawaban tidak dapat dicadangkan di perangkat ini.{/if}
		</p>
		<details class="t-sm text-[var(--text-secondary)]">
			{@render staffSummary()}
			<div class="[overflow-wrap:anywhere] select-text">
				<p>{submissionErrorDetail || 'Pengiriman otomatis dihentikan karena ditolak permanen.'}</p>
				{#if localSaveError}<p>{localSaveError}</p>{/if}
				{#if submissionReceiptId}<p class="tabular">Kode tanda terima: {submissionReceiptId}</p>{/if}
				{#if pendingPayload && !localSaveFailed}<p>Cadangan jawaban tersimpan di perangkat ini. Jangan hapus data situs sebelum dicatat.</p>{/if}
				{@render backupButton()}
			</div>
		</details>
	</div>
	{#snippet footer()}
		<Button variant="secondary" onclick={handleFinishAndExit}>Kembali ke daftar ujian</Button>
	{/snippet}
</Modal>

<!-- Received late (202): waiting for a supervisor, not graded. -->
<Modal open={quarantinedReview && !submitted} title="Angkat tangan, panggil pengawas" size="sm" closeOnBackdrop={false}>
	<div class="flex flex-col gap-3">
		<p class="t-body rounded-xl bg-[var(--status-warning-soft)] px-4 py-3 font-medium text-[var(--status-warning)]">
			Jawaban sudah sampai, tetapi belum dinilai. Pengawas harus memeriksanya lebih dulu.
		</p>
		{@render receiptCode()}
		{#if receiptCheckError}<p role="status" class="t-sm text-[var(--status-warning)]">{receiptCheckError}</p>{/if}
		{#if pendingPayload || submissionErrorDetail || localSaveError}
			<details class="t-sm text-[var(--text-secondary)]">
				{@render staffSummary()}
				<div class="[overflow-wrap:anywhere] select-text">
					{#if submissionErrorDetail}<p>{submissionErrorDetail}</p>{/if}
					{#if localSaveError}<p>{localSaveError}</p>{/if}
					{@render backupButton()}
				</div>
			</details>
		{/if}
	</div>
	{#snippet footer()}
		<Button variant="secondary" loading={checkingReceipt} onclick={() => void checkSubmissionReceipt(true)}>Cek status</Button>
		<Button onclick={handleFinishAndExit}>Kembali ke daftar ujian</Button>
	{/snippet}
</Modal>

{#if receiptDisposition}
	<Modal open={!submitted} title="Angkat tangan, panggil pengawas" size="sm" closeOnBackdrop={false}>
		<div class="flex flex-col gap-3">
			<p class="t-body rounded-xl bg-[var(--status-danger-soft)] px-4 py-3 font-semibold text-[var(--status-danger)]">
				{receiptDisposition === 'rejected' ? 'Jawaban Anda ditolak.' : 'Jawaban sudah sampai, tetapi belum dapat dinilai.'}
			</p>
			<p class="t-body text-[var(--text-secondary)]">Tunjukkan kode ini kepada pengawas.</p>
			{@render receiptCode()}
			{#if pendingPayload}
				<details class="t-sm text-[var(--text-secondary)]">
					{@render staffSummary()}
					{@render backupButton()}
				</details>
			{/if}
		</div>
		{#snippet footer()}
			<Button onclick={handleFinishAndExit}>Kembali ke daftar ujian</Button>
		{/snippet}
	</Modal>
{/if}

<Modal open={sessionSuperseded && !submitted && !quarantinedReview && !receiptDisposition} title="Angkat tangan, panggil pengawas" size="sm" closeOnBackdrop={false}>
	<p class="t-body text-[var(--text-secondary)]">
		Ujian Anda tidak lagi aktif di perangkat ini. Jawaban di perangkat ini tidak dapat diperbarui lagi.
	</p>
	{#if supersededMessage}
		<details class="t-sm mt-2 text-[var(--text-secondary)]">
			{@render staffSummary()}
			<p class="[overflow-wrap:anywhere]">{supersededMessage}</p>
		</details>
	{/if}
	{#snippet footer()}
		<Button onclick={handleFinishAndExit}>Kembali ke daftar ujian</Button>
	{/snippet}
</Modal>

<Modal open={showResultModal} title="Jawaban sudah terkirim" size="sm" closeOnBackdrop={false}>
	<div class="flex flex-col gap-3">
		<div class="flex items-start gap-3">
			<Icon name="check" size={22} class="mt-0.5 shrink-0 text-[var(--status-success)]" />
			<p class="t-body text-[var(--text-secondary)]">
				{submissionState === 'graded' ? 'Jawaban Anda sudah diterima dan dinilai.' : 'Jawaban Anda sudah diterima.'} Anda boleh keluar.
			</p>
		</div>
		{#if receiptCheckError}<p role="status" class="t-sm text-[var(--status-warning)]">{receiptCheckError}</p>{/if}
		{#if submissionReceiptId}
			<details class="t-sm text-[var(--text-secondary)]">
				{@render staffSummary()}
				<p class="tabular [overflow-wrap:anywhere] select-text">Kode tanda terima: {submissionReceiptId}</p>
			</details>
		{/if}
	</div>
	{#snippet footer()}
		{#if submissionState === 'accepted'}
			<Button variant="secondary" loading={checkingReceipt} onclick={() => void checkSubmissionReceipt(true)}>Cek status</Button>
		{/if}
		<Button onclick={handleFinishAndExit}>Kembali ke daftar ujian</Button>
	{/snippet}
</Modal>
