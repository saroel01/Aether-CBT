<script lang="ts">
	import { onDestroy, onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { apiRequest, apiUrl } from '#lib/api/client.js';
	import { getErrorMessage } from '#lib/utils/errors.js';
	import {
		clearPendingSubmission,
		isSupersededExamLease,
		loadPendingSubmission,
		parseWebhookResponseMeta,
		savePendingSubmission,
		shouldAutoRetry,
		shouldClearPendingOnExit,
		submissionTarget,
		updatePendingSubmissionState,
		type ClientSubmissionState,
		type SubmissionScope
	} from '#lib/exam/pendingSubmission.js';
	import { QuestionFiles } from '#lib/exam/files.svelte.js';
	import { answersBody, clearAnswers, dropOldAnswers, loadAnswers, loadByToken, saveAnswers } from '#lib/exam/savedAnswers.js';
	import { copyOutcome, createAnswerCopy, newestAnswers, readPlays, readServerCopy, type CopyResult } from '#lib/exam/answerCopy.js';
	import { closePart, isFresh, readPart, type ExamPart } from '#lib/exam/parts.js';
	import { mediaOf, progress, type Answer, type Sheet } from '#lib/exam/sheet.js';
	import { LATER_ANSWERS, readStudentReceipt } from '#lib/exam/studentReceipt.js';
	import { createStepLine, heldStep, holdStep, type StepEvent, type StepLine, type StepReply } from '#lib/exam/steps.js';
	import { leaveWarning } from '#lib/exam/leaving.js';
	import { hasAnswers } from '#lib/exam/unsentAnswers.js';
	import { authState } from '#lib/stores/auth.svelte.js';
	import { toastState } from '#lib/stores/toast.svelte.js';
	import { deadlineFromServerRemaining, makeCountdown, type Countdown } from '#lib/timer.js';
	import type { InfractionData, RemainingTimeData } from '#lib/types/api.js';
	import { isMacOS } from '#lib/utils/platform.js';
	import Button from '#lib/components/ui/Button.svelte';
	import Icon from '#lib/components/ui/Icon.svelte';
	import Modal from '#lib/components/ui/Modal.svelte';
	import CrafterExam, { type CrafterSheet, type StepSheet } from '#lib/components/exam/CrafterExam.svelte';
	import StudentExam from '#lib/components/exam/StudentExam.svelte';

	const OFFLINE_INFRACTIONS_PREFIX = 'aether_offline_infractions_v3';
	const INFRACTION_DEBOUNCE_MS = 1800;
	const LOAD_TIMEOUT_MS = 20_000;

	let tenantId = $state(1);
	let pesertaId = $state(0);
	let pesertaNoId = $state('');
	let sessionId = $state(0);
	let attemptToken = $state('');
	let examLabel = $state('Ujian berlangsung');
	let nextPart = $state('');

	// Countdown state (wall-clock anchored)
	let remainingSeconds = $state(0);
	let countdown: Countdown | null = null;
	let warned10 = false;
	let forceSubmitSent = $state(false);
	let timerReady = $state(false);
	let syncDelayed = $state(false);

	// Anti-cheat & submission state
	let tabSwitchCount = $state(0);
	let leaveLimit = $state(0);
	const leaveNote = $derived(leaveWarning(tabSwitchCount, leaveLimit));
	let showCheatModal = $state(false);
	let locked = $state(false);
	let submitted = $state(false);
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
	// The server handed in the answers it had, because this device was away when the time ended.
	let collected = false;
	let reviewReason = $state('');
	const laterAnswers = $derived(reviewReason === LATER_ANSWERS);
	let checkingReceipt = false;
	let destroyed = false;
	let localSaveFailed = $state(false);
	let localSaveError = $state('');
	let retryCount = $state(0);
	let isSubmitting = $state(false);

	// The questions, and the answers given so far
	let sheet = $state.raw<Sheet>();
	let files = $state.raw<QuestionFiles>();
	/** Set when this exam shows the student page of Aether Quiz Crafter. */
	let crafter = $state.raw<CrafterSheet>();
	/** Set when the questions come one by one. The server keeps the answers and decides what follows. */
	let steps = $state.raw<StepSheet>();
	let line: StepLine | undefined;
	let stepPage = $state<CrafterExam>();
	let lineFailing = $state(false);
	/** All questions are done and the student reads the result; handing in goes on behind it. */
	let reading = $state(false);
	let fileList: number[] = [];
	let attemptKey = '';
	let answers = $state.raw<Answer[]>([]);
	let unsure = $state.raw<boolean[]>([]);
	let index = $state(0);
	/** Of a test in two parts: the part on the screen. */
	let part = $state.raw<ExamPart>();
	let partBegins = $state(false);
	/** Part 1 is on its way to the server, which then gives Part 2. */
	let closing = $state.raw<ReturnType<typeof closePart>>();
	let reloading = false;
	let answersSaved = $state(true);
	// How new the answers are: the device that holds the attempt, and the changes made on it.
	let epoch = 0;
	let rev = 0;
	let copyFailing = $state(false);
	const copier = createAnswerCopy({
		current: () => rev, send: sendCopy, behind: held => { rev = held + 1; storeAnswers(); }, failing: v => { copyFailing = v; },
		later: (run, ms) => setTimeout(run, ms), cancel: clearTimeout
	});
	let loadError = $state('');
	let loadingSheet = $state(false);

	const resultVisible = $derived(submitted || submissionPending || lateRejected || quarantinedReview || receiptDisposition !== null || sessionSuperseded);
	/** The time ran out, so the student did not press Kumpulkan. */
	let timeUp = $state(false);
	const sheetClosed = $derived((submitted || quarantinedReview) && !reading);
	const allowFinish = $derived(!!sheet && !locked && !resultVisible && !forceSubmitSent && !closing);
	const scope = $derived({ tenantId, pesertaId, sessionId, attemptToken });

	/** What both screens need. Getters, so that the clock renews nothing but the clock. */
	const exam = {
		get student() { return authState.user?.nama_peserta?.trim() ?? ''; },
		get answers() { return answers; },
		get unsure() { return unsure; },
		get index() { return index; },
		get remaining() { return timerReady ? remainingSeconds : undefined; },
		get online() { return isOnline; },
		get reconnected() { return showReconnectedBanner; },
		get timeDelayed() { return syncDelayed; },
		get saved() { return answersSaved; },
		get copied() { return !copyFailing && !lineFailing; },
		get part() { return part; },
		get partBegins() { return partBegins; },
		onpart: () => { partBegins = false; },
		get blocked() { return locked || !!closing || showCheatModal || (resultVisible && !reading); },
		get canFinish() { return allowFinish; },
		onanswer: setAnswer, onunsure: toggleUnsure, onmove: moveTo, onfinish: () => { if (part?.part === 1) handInPart(); else triggerForceSubmit(); }
	};

	// Timer handles cleaned up strictly onDestroy
	let tickTimer: ReturnType<typeof setInterval> | null = null;
	let resyncTimer: ReturnType<typeof setInterval> | null = null;
	let healthTimer: ReturnType<typeof setInterval> | null = null;
	let lockPollTimer: ReturnType<typeof setInterval> | null = null;
	let retryTimer: ReturnType<typeof setTimeout> | null = null;
	let reconnectBannerTimer: ReturnType<typeof setTimeout> | null = null;

	function clearAllTimers(): void {
		if (tickTimer) clearInterval(tickTimer);
		if (resyncTimer) clearInterval(resyncTimer);
		if (healthTimer) clearInterval(healthTimer);
		if (lockPollTimer) clearInterval(lockPollTimer);
		if (retryTimer) clearTimeout(retryTimer);
		if (reconnectBannerTimer) clearTimeout(reconnectBannerTimer);
	}

	/** Reads a part of the exam with the cookie of this attempt. */
	async function examContent(path: string, signal: AbortSignal): Promise<Response> {
		const res = await fetch(apiUrl('/exam/content/' + path), { cache: 'no-store', redirect: 'error', signal });
		if (!res.ok) throw new Error(String(res.status));
		return res;
	}

	async function loadSheet(): Promise<void> {
		if (loadingSheet || sheet || !attemptToken) return;
		loadingSheet = true;
		loadError = '';
		try {
			const res = await examContent('questions', AbortSignal.timeout(LOAD_TIMEOUT_MS));
			const { data } = (await res.json()) as { data: { attempt_key: string; epoch?: number; sheet: Sheet; part?: unknown; saved?: unknown; crafter?: CrafterSheet; steps?: { start: StepReply; animate: boolean } } };
			if (destroyed) return;
			if (data.steps && !(await openSteps(data.attempt_key, data.steps))) return;
			const total = data.sheet.questions.length;
			const kept = loadAnswers(submissionStorage(), scope, data.attempt_key, total);
			const copy = readServerCopy(data.saved, total);
			const known = newestAnswers(kept, copy);
			attemptKey = data.attempt_key;
			epoch = data.epoch ?? 1;
			rev = known?.rev ?? 0;
			answers = known?.answers ?? Array.from({ length: total }, () => ({}));
			unsure = known?.unsure ?? [];
			part = readPart(data.part);
			index = Math.max(Math.min(known?.index ?? 0, total - 1), part?.from ?? 0, 0);
			partBegins = isFresh(part, index, answers, unsure);
			// Videos are read while they play; everything else is on the device before it is needed.
			videos.clear();
			for (const q of data.sheet.questions) {
				for (const m of mediaOf(q, q.passage === undefined ? undefined : data.sheet.passages?.[q.passage])) {
					if (m.kind === 'video') videos.add(m.file);
				}
			}
			noteVideos(data.crafter?.screen.files);
			if (data.steps) noteVideos((data.steps.start.reply as StepFiles).files);
			files?.close();
			files = new QuestionFiles(async file => videos.has(file)
				? apiUrl('/exam/content/files/' + file)
				: URL.createObjectURL(await (await examContent('files/' + file, AbortSignal.timeout(60_000))).blob()), 'aether_exam_plays:' + data.attempt_key, readPlays(data.saved), changed);
			crafter = data.crafter;
			fileList = data.crafter?.files ?? data.sheet.files;
			sheet = data.sheet;
			// This device has something the server does not, for example from before a power cut.
			const ahead = known?.from === 'device' && (!copy || copy.epoch !== known.epoch || copy.rev !== known.rev);
			if (ahead && countAnswered()) rev = Math.max(rev, 1);
			storeAnswers();
			if (ahead) copier.changed();
			void files.loadAll(fileList);
			// Time can run out before the questions have loaded.
			if (timerReady && remainingSeconds <= 0) triggerForceSubmit(true);
		} catch {
			if (!destroyed) loadError = isOnline ? 'Muat ulang soal. Kalau masih kosong, panggil pengawas.' : 'Sambungan terputus. Soal dimuat lagi setelah tersambung.';
		} finally {
			loadingSheet = false;
		}
	}

	const videos = new Set<number>();
	interface StepFiles { files?: Record<string, { file: number; type: string }> }
	function noteVideos(list: StepFiles['files']): void {
		for (const f of Object.values(list ?? {})) if (f.type.startsWith('video/')) videos.add(f.file);
	}
	/** Makes the line for the steps. False when the questions have to be asked for once more. */
	async function openSteps(key: string, data: { start: StepReply; animate: boolean }): Promise<boolean> {
		line?.stop();
		const mine = line = createStepLine({
			next: data.start.next,
			post: async (n, event) => {
				const res = await fetch(apiUrl('/exam/steps'), {
					method: 'POST', redirect: 'error', signal: AbortSignal.timeout(10_000),
					headers: { 'Content-Type': 'application/json', 'X-Aether-Attempt': attemptToken }, body: JSON.stringify({ n, event })
				});
				return { status: res.status, data: res.ok ? ((await res.json()) as { data: StepReply }).data : undefined };
			},
			failing: v => { lineFailing = v; },
			refused: () => { if (!destroyed && !forceSubmitSent) void syncRemainingTime(); },
			behind: () => void restartSteps()
		});
		// Written on this device, but the server never got it.
		const held = heldStep(submissionStorage(), key);
		if (held) {
			try {
				await mine.step(held);
			} catch { /* the server cannot read it: nothing to keep */ }
			mine.stop();
			holdStep(submissionStorage(), key, null);
			if (!destroyed) setTimeout(() => void loadSheet());
			return false;
		}
		steps = {
			start: data.start, animate: data.animate,
			step: async event => {
				const out = await mine.step(event);
				noteVideos((out.reply as StepFiles).files);
				return out;
			},
			hold: (event: StepEvent | null) => {
				unsent = event;
				answersSaved = holdStep(submissionStorage(), key, event) || !event;
			},
			done: () => {
				reading = true;
				triggerForceSubmit();
			},
			close: () => {
				reading = false;
				if (submitted) void handleFinishAndExit();
				else triggerForceSubmit(); // the first time another request was under way
			}
		};
		return true;
	}

	let unsent: StepEvent | null = null;
	/** The last words of practice that the server does not have yet. */
	const heldWords = (): StepEvent | null => {
		const key = attemptKey || loadByToken(submissionStorage(), scope)?.attemptKey;
		return unsent?.action === 'save' ? unsent : key ? heldStep(submissionStorage(), key) : null;
	};

	/** Begins again from what the server holds, as after a lock or in an old tab. */
	async function restartSteps(): Promise<void> {
		if (!line || destroyed || reading || forceSubmitSent) return;
		line.stop();
		loadingSheet = false;
		steps = undefined;
		sheet = undefined;
		await loadSheet();
	}

	/** The page of Quiz Crafter does not work on this device: go on with the same answers here. */
	function leaveCrafter(): void {
		if (steps) { // here only that page can show the questions
			line?.stop();
			steps = undefined;
			sheet = undefined;
			loadError = 'Halaman soal tidak bisa ditampilkan di perangkat ini. Muat ulang soal. Kalau masih kosong, panggil pengawas.';
			return;
		}
		crafter = undefined;
		fileList = sheet?.files ?? [];
		void files?.loadAll(fileList);
	}
	function storeAnswers(): void {
		answersSaved = saveAnswers(submissionStorage(), scope, { attemptKey, answers, unsure, index, epoch, rev, ...(part ? { part: part.part } : {}) });
	}
	function changed(): void {
		rev++;
		storeAnswers();
		copier.changed();
	}
	const countAnswered = (): number => sheet?.questions.filter((q, i) => q.type !== 'info' && progress(q, answers[i]) !== 'empty').length ?? 0;

	const copyBody = (rev: number): string => JSON.stringify({
		rev, answers, unsure, index, answered: countAnswered(), total: part?.total ?? sheet?.questions.filter(q => q.type !== 'info').length ?? 0, plays: files?.plays,
		...(part ? { part: part.part } : {})
	});

	/** Hands in Part 1. The questions stay locked until the server has chosen Part 2. */
	function handInPart(): void {
		if (!allowFinish) return;
		rev++;
		storeAnswers();
		const body = copyBody(rev);
		closing = closePart({
			send: async () => {
				const { status } = await fetch(apiUrl('/exam/part'), {
					method: 'POST', redirect: 'error', signal: AbortSignal.timeout(12_000),
					headers: { 'Content-Type': 'application/json', 'X-Aether-Attempt': attemptToken }, body
				});
				// Another page is further: what the server has counts from here on.
				if (status === 412 && !destroyed) {
					rev = 0;
					storeAnswers();
				}
				return status;
			},
			settled: outcome => {
				closing = undefined;
				if (destroyed || forceSubmitSent) return;
				if (outcome === 'done') void reloadSheet();
				else void syncRemainingTime(); // locked, out of time, or another device took over
			},
			later: (run, ms) => setTimeout(run, ms), cancel: clearTimeout
		});
	}

	/** Asks for the questions again, because the server is in another part than this page. */
	async function reloadSheet(): Promise<void> {
		if (destroyed || reloading || loadingSheet) return;
		reloading = true;
		try {
			sheet = undefined;
			await loadSheet();
		} finally {
			reloading = false;
		}
	}

	/** Gives the server a copy, so that another device can go on from here. */
	async function sendCopy(rev: number, leaving: boolean): Promise<CopyResult> {
		const body = copyBody(rev);
		const res = await fetch(apiUrl('/exam/answers'), {
			method: 'POST',
			redirect: 'error',
			signal: AbortSignal.timeout(10_000),
			// A page that closes may still finish a small request.
			keepalive: leaving && body.length < 20_000,
			headers: { 'Content-Type': 'application/json', 'X-Aether-Attempt': attemptToken },
			body
		});
		const outcome = copyOutcome(res.status);
		if (res.status === 412 && !leaving && !forceSubmitSent && !closing) void reloadSheet();
		if (outcome === 'stop' && !leaving && !destroyed) void syncRemainingTime();
		if (outcome !== 'saved') return { outcome };
		const { data } = (await res.json()) as { data?: { rev?: number } };
		return { outcome, rev: data?.rev ?? rev };
	}
	function setAnswer(i: number, answer: Answer): void {
		if (resultVisible || locked || forceSubmitSent || closing || i < (part?.from ?? 0)) return;
		answers = answers.map((a, n) => (n === i ? answer : a));
		changed();
	}
	function toggleUnsure(i: number): void {
		unsure = answers.map((_, n) => (n === i ? !unsure[n] : !!unsure[n]));
		changed();
	}
	function moveTo(i: number): void {
		index = i;
		storeAnswers();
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
		meta?: { receiptId?: string; payloadHash?: string; reason?: string; lastHttpStatus?: number; lastError?: string }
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
		detailMessage?: string,
		reason = ''
	): void {
		if (retryTimer) {
			clearTimeout(retryTimer);
			retryTimer = null;
		}
		reviewReason = reason;
		const payloadToKeep = incomingPayload || pendingPayload || '';
		if (payloadToKeep) {
			savePendingPayload(payloadToKeep, 'pending_review', {
				receiptId,
				payloadHash,
				reason,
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
		copier.stop();
		const storage = submissionStorage();
		clearPendingSubmission(storage, currentScope());
		clearAnswers(storage, scope);
		line?.stop();
		unsent = null;
		holdStep(storage, attemptKey, null);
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
		showResultModal = true;
	}

	// A receipt can change after the first response or survive a lost response.
	// Query it before resending a saved payload, on open/reconnect, and on demand.
	async function checkSubmissionReceipt(): Promise<boolean> {
		if (!attemptToken || (submitted && submissionState === 'graded') || checkingReceipt) return false;
		checkingReceipt = true;
		try {
			const query = new URLSearchParams({ attempt_token: attemptToken, session_id: String(sessionId) });
			if (submissionReceiptId) query.set('receipt_id', submissionReceiptId);
			const res = await apiRequest<unknown>(`/student/submission-status?${query}`, { timeoutMs: 4000 });
			if (destroyed || (submitted && submissionState === 'graded')) return false;
			const record = readStudentReceipt(res.data, submissionReceiptId);
			if (!record) return false;
			if (record.state === 'accepted' || record.state === 'graded') {
				if (record.savedCopy && !submitted && sendOwnAnswers()) return false;
				markAcceptedOrGraded(record.state, record.id);
			} else if (record.state === 'pending_review') {
				// Never replace a confirmed acceptance with a duplicate review receipt.
				if (!submitted) {
					receiptDisposition = null;
					markQuarantinedForReview(record.id, record.hash, undefined, undefined, record.reason);
				}
			} else {
				if (retryTimer) clearTimeout(retryTimer);
				retryTimer = null;
				reviewReason = record.reason;
				receiptDisposition = record.state;
				submitted = false;
				showResultModal = false;
				submissionReceiptId = record.id;
				lateRejected = false;
				quarantinedReview = false;
				submissionPending = false;
				// Do not discard a captured copy or retry a review decision.
				if (pendingPayload) savePendingPayload(pendingPayload, 'pending_review', {
					receiptId: record.id, payloadHash: record.hash, reason: record.reason
				});
			}
			return true;
		} catch {
			return false;
		} finally {
			checkingReceipt = false;
		}
	}

	/** The server handed in its copy, but the answers on this device may be newer. Sends them. */
	function sendOwnAnswers(): boolean {
		if (!pendingPayload) {
			const kept = loadByToken(submissionStorage(), scope);
			const own = sheet ? answers : kept?.answers;
			const held = heldWords();
			if (!own || (!held && !hasAnswers(own))) return false;
			savePendingPayload(answersBody(scope, pesertaNoId, own, { held, part: sheet ? part?.part : kept?.part, timeOver: true }));
		} else if (!shouldAutoRetry(submissionState)) return false;
		copier.stop();
		collected = true;
		sessionSuperseded = locked = false;
		forceSubmitSent = submissionPending = true;
		if (!isSubmitting) scheduleNextRetry(0);
		return true;
	}

	/** More time was given after the server handed in its copy: the student goes on where they were. */
	async function goOnWithMoreTime(): Promise<void> {
		clearPendingSubmission(submissionStorage(), currentScope());
		toastState.success('Waktu ujian Anda ditambah. Tekan Lanjutkan ujian.');
		await goto('/student/select-subject', { replaceState: true });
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
			const target = submissionTarget(pendingPayload);
			const res = await fetch(apiUrl(target.path), {
				method: 'POST',
				redirect: 'error',
				signal: controller.signal,
				headers: {
					'Content-Type': target.contentType,
					'X-Aether-Client-Protocol': '2'
				},
				body: pendingPayload
			});
			const text = await res.text().catch(() => '');
			const meta = parseWebhookResponseMeta(res.status, res.headers, text);

			if (meta.submissionStatus === 'pending_review') {
				markQuarantinedForReview(meta.receiptId ?? '', meta.payloadHash, pendingPayload, meta.message, meta.reason);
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
			if (meta.decline === 'other_part') {
				void goOnInPart();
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

	/** The server did not take the test, because it is in another part: this page catches up. Once
	 * the time is over it hands in again by itself. */
	async function goOnInPart(): Promise<void> {
		clearPendingSubmission(submissionStorage(), currentScope());
		pendingPayload = null;
		// The own clock said that the time was over, so it has to be right before it says so again.
		timerReady = false;
		await new Promise(done => setTimeout(done, 1000));
		submissionPending = forceSubmitSent = timeUp = false;
		await reloadSheet();
		await syncRemainingTime();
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
		reviewReason = restored.record.reason ?? '';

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
			leaveLimit = res.data.infraction_limit ?? leaveLimit;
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
		copier.stop();
		sessionSuperseded = true;
		supersededMessage =
			getErrorMessage(err, 'Ujian ini sudah dipindahkan ke perangkat lain atau ditutup pengawas.', 'exam');
	}

	function recordInfraction(): void {
		if (submitted || locked || lateRejected || reading) return;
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
		copier.flush();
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
			copier.flush();
			recordInfraction();
		} else if (document.visibilityState === 'visible') {
			void syncRemainingTime();
		}
	}

	function handleWindowBlur(): void {
		// Only flag genuine split-screen, second monitor or other application switches.
		setTimeout(() => {
			if (leavingPage || document.visibilityState === 'hidden') return;
			if (!document.hasFocus()) {
				recordInfraction();
			}
		}, 120);
	}

	function handleExamKeydown(e: KeyboardEvent): void {
		const mod = isMacOS() ? e.metaKey : e.ctrlKey;
		const key = e.key.toLowerCase();
		// Students may move their own words around while writing an answer.
		if (mod && !e.shiftKey && ['c', 'v', 'x'].includes(key) && isTextField(e)) return;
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

	// The page of Quiz Crafter lives in a shadow root, where only the path names the field.
	const isTextField = (e: Event): boolean => [e.composedPath()[0]].some(el => el instanceof HTMLInputElement || el instanceof HTMLTextAreaElement);

	function blockClipboardEvent(e: Event): void {
		if (isTextField(e)) return;
		e.preventDefault();
	}

	// ---- Server Time Sync & Force Submit ----
	/** Hands in the answers on the screen, or those kept on this device if the questions cannot be loaded. */
	function triggerForceSubmit(outOfTime = false): void {
		if (forceSubmitSent || resultVisible || checkingReceipt || locked) return;
		const kept = loadByToken(submissionStorage(), scope);
		const final = sheet ? answers : kept?.answers;
		if (!final) return;
		const shown = sheet ? part?.part : kept?.part;
		closing?.stop();
		closing = undefined;
		forceSubmitSent = true;
		timeUp = outOfTime;
		retryCount = 0;
		submissionPending = true;
		void (async () => {
			// The last words go the way of the steps, because the server holds these answers.
			if (line && !reading) await Promise.race([stepPage?.flush(), new Promise(done => setTimeout(done, 3000))]);
			line?.stop();
			savePendingPayload(answersBody(scope, pesertaNoId, final, { held: heldWords(), part: shown, timeOver: outOfTime }));
			await retrySubmission();
		})();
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
			if ((collected || laterAnswers) && data.remaining_seconds > 0) return void goOnWithMoreTime();
			timerReady = true;
			syncDelayed = false;
			leaveLimit = data.infraction_limit ?? leaveLimit;
			// The own count can be ahead for a moment; only opening the lock starts it again.
			tabSwitchCount = locked && !data.locked ? data.infraction_count ?? 0 : Math.max(tabSwitchCount, data.infraction_count ?? 0);
			remainingSeconds = data.remaining_seconds;
			countdown = makeCountdown(deadlineFromServerRemaining(data.remaining_seconds));

			if (data.locked) {
				locked = true;
				startLockPolling();
			} else if (locked && !data.locked) {
				locked = false;
				stopLockPolling();
				toastState.success('Pengawas sudah membuka kunci. Silakan lanjutkan.');
				void restartSteps(); // the time of the question stood still meanwhile
				if (pendingPayload && shouldAutoRetry(submissionState)) {
					submissionPending = true;
					void retrySubmission();
				}
			}

			if (data.force_submit || data.remaining_seconds <= 0) {
				triggerForceSubmit(true);
			}
		} catch (err: unknown) {
			if (isSupersededExamLease(err)) {
				await checkSubmissionReceipt();
				if (!collected && !submitted) markSessionSuperseded(err);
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
					copier.connected();
					closing?.again();
					if (sheet) void files?.loadAll(fileList);
					else if (loadError) void loadSheet();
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
		nextPart = authState.attempt.next ?? '';

		dropOldAnswers(submissionStorage() as Storage | null);
		restorePendingSubmission();
		if (submissionPending) void retrySubmission();
		else void checkSubmissionReceipt();
		void syncRemainingTime();
		void loadSheet();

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
		window.addEventListener('online', onOnline);
		window.addEventListener('offline', onOffline);

		tickTimer = setInterval(() => {
			if (!countdown || !timerReady || submitted || locked) return;
			const next = countdown.remaining();
			remainingSeconds = next;
			if (next > 300 && next <= 600 && !warned10) {
				warned10 = true;
				toastState.info('Waktu tinggal kurang dari 10 menit.', 8000);
			}
			if (next <= 0) {
				triggerForceSubmit(true);
			}
		}, 1000);

		resyncTimer = setInterval(() => {
			void syncRemainingTime();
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
			window.removeEventListener('online', onOnline);
			window.removeEventListener('offline', onOffline);
		};
	});

	// What needs the student or a supervisor comes before the result.
	$effect(() => { if (lateRejected || quarantinedReview || receiptDisposition || sessionSuperseded || locked) reading = false; });

	// An answer that is in, but not graded or not decided yet, is looked up again by itself.
	$effect(() => {
		if (!(showResultModal && submissionState === 'accepted') && !(quarantinedReview && !submitted)) return;
		const timer = setInterval(() => { if (!document.hidden) void checkSubmissionReceipt(); }, 10_000);
		return () => clearInterval(timer);
	});

	// In a tryout whose parts follow each other the student has nothing left to do here.
	$effect(() => {
		if (!showResultModal || !nextPart) return;
		const timer = setTimeout(() => void handleFinishAndExit(), 4000);
		return () => clearTimeout(timer);
	});

	onDestroy(() => {
		destroyed = true;
		copier.flush();
		copier.stop();
		closing?.stop();
		clearAllTimers();
		files?.close();
	});
</script>

<svelte:head>
	<title>{examLabel} | Aether CBT</title>
</svelte:head>


<div
	role="presentation"
	oncontextmenu={blockClipboardEvent}
	oncopy={blockClipboardEvent}
	oncut={blockClipboardEvent}
	onpaste={blockClipboardEvent}
	class="h-dvh overflow-hidden bg-[var(--bg-exam-stage)] text-[var(--text-primary)] select-none"
>
	{#if sheet && files && !sheetClosed}
		{#if steps}<CrafterExam bind:this={stepPage} {...exam} {sheet} {files} {steps} onfail={leaveCrafter} />{:else if crafter}<CrafterExam {...exam} {sheet} {files} {crafter} onfail={leaveCrafter} />{:else}<StudentExam {...exam} {sheet} {files} label={examLabel} />{/if}
	{:else if !sheetClosed && loadError}
		<div role="alert" class="grid h-full place-content-center overflow-y-auto px-4 py-6 text-center">
			<h1 class="t-section text-[var(--text-primary)]">Soal belum bisa ditampilkan</h1>
			<p class="t-body prose-measure mx-auto mt-2 text-[var(--text-secondary)]">{loadError}</p>
			<div class="mt-6 flex flex-wrap items-center justify-center gap-3">
				<Button variant="primary" loading={loadingSheet} onclick={() => void loadSheet()}>
					<Icon name="refresh" size={16} />
					<span>Muat ulang soal</span>
				</Button>
				<Button variant="secondary" onclick={handleFinishAndExit}>
					<span>Kembali ke daftar ujian</span>
				</Button>
			</div>
		</div>
	{:else if !sheetClosed}
		<p class="grid h-full place-items-center text-[var(--text-secondary)]" role="status">Memuat soal…</p>
	{/if}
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
		<p class="t-sm tabular [overflow-wrap:anywhere] rounded-lg bg-[var(--bg-subtle)] px-4 py-3 select-text">
			<span class="block text-[var(--text-muted)]">Kode tanda terima</span>
			<strong class="font-semibold">{submissionReceiptId}</strong>
		</p>
	{/if}
{/snippet}

<Modal open={showCheatModal && !locked && !resultVisible} title="Anda keluar dari layar ujian" icon="alert" tone="warning" size="sm" closeOnBackdrop={false}>
	<p class="t-body text-[var(--text-secondary)]">
		Tercatat <strong class="tabular text-[var(--status-warning)]">{leaveNote.count}</strong>. {leaveNote.next} Tetap di layar ujian.
	</p>
	{#snippet footer()}
		<Button size="lg" onclick={() => (showCheatModal = false)}>Lanjutkan ujian</Button>
	{/snippet}
</Modal>

<Modal open={locked && !submitted && !quarantinedReview && !receiptDisposition && !sessionSuperseded} title="Angkat tangan, panggil pengawas" icon="lock" tone="warning" size="sm" closeOnBackdrop={false}>
	<p class="t-body text-[var(--text-secondary)]">
		Ujian Anda dikunci. Minta pengawas membuka kunci. Halaman ini akan terbuka kembali sendiri.
	</p>
</Modal>

<Modal open={!!closing && !locked && !sessionSuperseded} title="Mengirim Bagian 1" icon="send" tone={answersSaved ? 'accent' : 'danger'} size="sm" closeOnBackdrop={false}>
	<p class="t-body text-[var(--text-secondary)]" role="status">
		{#if isOnline}Bagian 2 terbuka setelah jawaban Bagian 1 sampai.
		{:else if answersSaved}Sambungan terputus. Jawaban Anda aman di perangkat ini dan dikirim otomatis setelah tersambung. Jika lama, panggil pengawas.
		{:else}Sambungan terputus. Jangan tutup halaman ini dan panggil pengawas.{/if}
	</p>
</Modal>

<Modal open={submissionPending && !reading && !submitted && !lateRejected && !quarantinedReview && !locked && !sessionSuperseded} title="Sedang mengirim, jangan tutup halaman ini" icon="send" tone={localSaveFailed ? 'danger' : 'accent'} size="sm" closeOnBackdrop={false}>
	<div class="flex flex-col gap-3">
		{#if localSaveFailed}
			<p class="t-body rounded-lg bg-[var(--status-danger-soft)] px-4 py-3 font-medium text-[var(--status-danger)]" role="alert">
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
		<Button size="lg" loading={isSubmitting} onclick={() => void retrySubmission()}>Coba kirim sekarang</Button>
	{/snippet}
</Modal>

<!-- Permanent rejection: the local copy is kept and nothing claims the answer was accepted. -->
<Modal open={lateRejected && !submitted && !locked && !sessionSuperseded} title="Angkat tangan, panggil pengawas" icon="alert" tone="danger" size="sm" closeOnBackdrop={false}>
	<div class="flex flex-col gap-3">
		<p class="t-body rounded-lg bg-[var(--status-danger-soft)] px-4 py-3 font-semibold text-[var(--status-danger)]" role="alert">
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
		<Button size="lg" variant="secondary" onclick={handleFinishAndExit}>Kembali ke daftar ujian</Button>
	{/snippet}
</Modal>

<!-- Received late (202): waiting for a supervisor, not graded. -->
<Modal open={quarantinedReview && !submitted} title={laterAnswers ? 'Jawaban sudah dikumpulkan' : 'Angkat tangan, panggil pengawas'} icon={laterAnswers ? 'check' : 'alert'} tone={laterAnswers ? 'success' : 'warning'} bare size="sm" closeOnBackdrop={false}>
	<div class="flex flex-col gap-3">
		{#if laterAnswers}
			<p class="t-body text-[var(--text-secondary)]">
				Saat perangkat ini terputus, server mengumpulkan jawaban terakhir yang sudah tersimpan. Jawaban Anda yang lebih baru juga sudah sampai dan menunggu diperiksa pengawas.
			</p>
		{:else}
			<p class="t-body rounded-lg bg-[var(--status-warning-soft)] px-4 py-3 font-medium text-[var(--status-warning)]">
				Jawaban sudah sampai, tetapi belum dinilai. Pengawas harus memeriksanya lebih dulu.
			</p>
		{/if}
		{@render receiptCode()}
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
		<Button size="lg" onclick={handleFinishAndExit}>Kembali ke daftar ujian</Button>
	{/snippet}
</Modal>

{#if receiptDisposition}
	{@const kept = receiptDisposition === 'rejected' && laterAnswers}
	<Modal open={!submitted} title={kept ? 'Jawaban sudah dikumpulkan' : 'Angkat tangan, panggil pengawas'} icon={kept ? 'check' : 'alert'} tone={kept ? 'success' : 'danger'} bare={sheetClosed} size="sm" closeOnBackdrop={false}>
		<div class="flex flex-col gap-3">
			{#if kept}
				<p class="t-body text-[var(--text-secondary)]">Yang dinilai adalah jawaban yang tersimpan di server. Jawaban yang dikirim sesudahnya tidak dipakai.</p>
			{:else}
				<p class="t-body rounded-lg bg-[var(--status-danger-soft)] px-4 py-3 font-semibold text-[var(--status-danger)]">
					{receiptDisposition === 'rejected' ? 'Jawaban Anda ditolak.' : 'Jawaban sudah sampai, tetapi belum dapat dinilai.'}
				</p>
				<p class="t-body text-[var(--text-secondary)]">Tunjukkan kode ini kepada pengawas.</p>
			{/if}
			{@render receiptCode()}
			{#if pendingPayload}
				<details class="t-sm text-[var(--text-secondary)]">
					{@render staffSummary()}
					{@render backupButton()}
				</details>
			{/if}
		</div>
		{#snippet footer()}
			<Button size="lg" onclick={handleFinishAndExit}>Kembali ke daftar ujian</Button>
		{/snippet}
	</Modal>
{/if}

<Modal open={sessionSuperseded && !submitted && !quarantinedReview && !receiptDisposition} title="Angkat tangan, panggil pengawas" icon="alert" tone="warning" size="sm" closeOnBackdrop={false}>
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
		<Button size="lg" onclick={handleFinishAndExit}>Kembali ke daftar ujian</Button>
	{/snippet}
</Modal>

<Modal open={showResultModal && !reading} title={nextPart ? 'Bagian ini selesai' : 'Jawaban sudah terkirim'} icon="check" tone="success" bare size="sm" closeOnBackdrop={false}>
	<p class="t-body text-[var(--text-secondary)]">
		{#if timeUp}Waktu ujian habis, jadi jawaban dikumpulkan otomatis.{:else}Jawaban Anda sudah diterima.{/if}
		{#if nextPart}Bagian berikutnya: <strong class="font-semibold text-[var(--text-primary)]">{nextPart}</strong>.{:else}Anda boleh keluar.{/if}
	</p>
	{#if submissionReceiptId}
		<details class="t-sm mt-1 text-[var(--text-secondary)]">
			{@render staffSummary()}
			<p class="tabular [overflow-wrap:anywhere] select-text">Kode tanda terima: {submissionReceiptId}</p>
		</details>
	{/if}
	{#snippet footer()}
		<Button size="lg" onclick={handleFinishAndExit}>{nextPart ? 'Lanjut' : 'Kembali ke daftar ujian'}</Button>
	{/snippet}
</Modal>
