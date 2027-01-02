export const LEGACY_PENDING_SUBMISSION_KEY = 'aether_pending_submission_v2';
export const PENDING_SUBMISSION_PREFIX = 'aether_pending_submission_v3';

export type ClientSubmissionState =
	| 'local_only'
	| 'accepted'
	| 'pending_review'
	| 'rejected_permanent'
	| 'graded';

export interface SubmissionScope {
	tenantId: number;
	pesertaId: number;
	pesertaNoId: string;
	sessionId: number;
	attemptToken: string;
}

export interface PendingSubmissionRecord {
	version: 3;
	tenantId: number;
	pesertaId: number;
	pesertaNoId: string;
	sessionId: number;
	attemptToken: string;
	body: string;
	savedAt: number;
	state: ClientSubmissionState;
	receiptId?: string;
	payloadHash?: string;
	/** Why the server keeps it for a decision. */
	reason?: string;
	lastHttpStatus?: number;
	lastError?: string;
}

export interface StorageLike {
	getItem(key: string): string | null;
	setItem(key: string, value: string): void;
	removeItem(key: string): void;
}

export interface SavePendingResult {
	ok: boolean;
	record: PendingSubmissionRecord;
	error?: string;
}

function isRecord(value: unknown): value is Record<string, unknown> {
	return typeof value === 'object' && value !== null;
}

function isValidSubmissionState(value: unknown): value is ClientSubmissionState {
	return (
		value === 'local_only' ||
		value === 'accepted' ||
		value === 'pending_review' ||
		value === 'rejected_permanent' ||
		value === 'graded'
	);
}

export function isValidScope(scope: SubmissionScope): boolean {
	return (
		Number.isInteger(scope.tenantId) &&
		scope.tenantId > 0 &&
		Number.isInteger(scope.pesertaId) &&
		scope.pesertaId > 0 &&
		Number.isInteger(scope.sessionId) &&
		scope.sessionId > 0 &&
		scope.attemptToken.trim().length > 0
	);
}

export function scopedPendingKey(scope: SubmissionScope): string {
	return `${PENDING_SUBMISSION_PREFIX}:${scope.tenantId}:${scope.pesertaId}:${scope.sessionId}:${scope.attemptToken.trim()}`;
}

const isAnswersBody = (body: string): boolean => body.startsWith('{');

/** Reports of the former iSpring player, still waiting on a device during an update, go to their own address. */
export function submissionTarget(body: string): { path: string; contentType: string } {
	return isAnswersBody(body)
		? { path: '/exam/submit', contentType: 'application/json' }
		: { path: '/ispring/webhook', contentType: 'application/x-www-form-urlencoded' };
}

export function normalizeSubmissionPayload(rawPayload: string, scope: SubmissionScope): string {
	if (isAnswersBody(rawPayload)) return rawPayload;
	const params = new URLSearchParams(rawPayload);
	if (scope.attemptToken.trim() && !params.get('attempt_token')) {
		params.set('attempt_token', scope.attemptToken.trim());
	}
	if (scope.pesertaNoId.trim() && !params.get('sid')) {
		params.set('sid', scope.pesertaNoId.trim());
	}
	return params.toString();
}

export function shouldAutoRetry(state: ClientSubmissionState): boolean {
	return state === 'local_only';
}

export function shouldClearPendingOnExit(state: ClientSubmissionState): boolean {
	return state === 'accepted' || state === 'graded';
}

export function savePendingSubmission(
	storage: StorageLike | null,
	scope: SubmissionScope,
	rawPayload: string,
	options?: {
		state?: ClientSubmissionState;
		receiptId?: string;
		payloadHash?: string;
		reason?: string;
		lastHttpStatus?: number;
		lastError?: string;
		now?: number;
	}
): SavePendingResult {
	const normalizedBody = normalizeSubmissionPayload(rawPayload, scope);
	const record: PendingSubmissionRecord = {
		version: 3,
		tenantId: scope.tenantId,
		pesertaId: scope.pesertaId,
		pesertaNoId: scope.pesertaNoId,
		sessionId: scope.sessionId,
		attemptToken: scope.attemptToken.trim(),
		body: normalizedBody,
		savedAt: options?.now ?? Date.now(),
		state: options?.state ?? 'local_only'
	};
	if (options?.receiptId) record.receiptId = options.receiptId;
	if (options?.payloadHash) record.payloadHash = options.payloadHash;
	if (options?.reason) record.reason = options.reason;
	if (typeof options?.lastHttpStatus === 'number') record.lastHttpStatus = options.lastHttpStatus;
	if (options?.lastError) record.lastError = options.lastError;

	if (!isValidScope(scope)) {
		return {
			ok: false,
			record,
			error: 'Identitas sesi atau attempt tidak lengkap untuk menyimpan jawaban secara lokal.'
		};
	}
	if (!storage) {
		return {
			ok: false,
			record,
			error: 'Penyimpanan lokal peramban tidak tersedia.'
		};
	}

	try {
		storage.setItem(scopedPendingKey(scope), JSON.stringify(record));
		return { ok: true, record };
	} catch (err: unknown) {
		const message = err instanceof Error && err.message ? err.message : 'Kuota penyimpanan penuh atau diblokir.';
		return { ok: false, record, error: message };
	}
}

export function updatePendingSubmissionState(
	storage: StorageLike | null,
	scope: SubmissionScope,
	existingBody: string,
	patch: {
		state: ClientSubmissionState;
		receiptId?: string;
		payloadHash?: string;
		lastHttpStatus?: number;
		lastError?: string;
		now?: number;
	}
): SavePendingResult {
	return savePendingSubmission(storage, scope, existingBody, patch);
}

export function loadPendingSubmission(
	storage: StorageLike | null,
	scope: SubmissionScope
): { record: PendingSubmissionRecord | null; migratedFromLegacy: boolean; error?: string } {
	if (!isValidScope(scope) || !storage) {
		return { record: null, migratedFromLegacy: false };
	}

	try {
		const raw = storage.getItem(scopedPendingKey(scope));
		if (raw) {
			const parsed: unknown = JSON.parse(raw);
			if (
				isRecord(parsed) &&
				parsed.version === 3 &&
				parsed.tenantId === scope.tenantId &&
				parsed.pesertaId === scope.pesertaId &&
				parsed.sessionId === scope.sessionId &&
				parsed.attemptToken === scope.attemptToken.trim() &&
				typeof parsed.body === 'string' &&
				parsed.body.length > 0 &&
				isValidSubmissionState(parsed.state)
			) {
				return {
					record: parsed as unknown as PendingSubmissionRecord,
					migratedFromLegacy: false
				};
			}
			return { record: null, migratedFromLegacy: false };
		}
	} catch (err: unknown) {
		const message = err instanceof Error ? err.message : 'Gagal membaca cadangan lokal.';
		return { record: null, migratedFromLegacy: false, error: message };
	}

	// Safe legacy v2 migration: only accept if BOTH attempt_token and sid strictly match the active scope.
	try {
		const legacyRaw = storage.getItem(LEGACY_PENDING_SUBMISSION_KEY);
		if (!legacyRaw) return { record: null, migratedFromLegacy: false };
		const parsed: unknown = JSON.parse(legacyRaw);
		if (
			!isRecord(parsed) ||
			typeof parsed.body !== 'string' ||
			parsed.body.length === 0 ||
			typeof parsed.attempt_token !== 'string' ||
			parsed.attempt_token.trim() !== scope.attemptToken.trim()
		) {
			return { record: null, migratedFromLegacy: false };
		}
		const params = new URLSearchParams(parsed.body);
		const bodySid = (params.get('sid') ?? params.get('USER_NAME') ?? '').trim();
		if (scope.pesertaNoId.trim() && bodySid && bodySid !== scope.pesertaNoId.trim()) {
			return { record: null, migratedFromLegacy: false };
		}
		const saved = savePendingSubmission(storage, scope, parsed.body, {
			state: 'local_only',
			now: typeof parsed.saved_at === 'number' ? parsed.saved_at : Date.now()
		});
		if (saved.ok) {
			try {
				storage.removeItem(LEGACY_PENDING_SUBMISSION_KEY);
			} catch {
				// Best-effort cleanup of legacy key after scoped save succeeded.
			}
		}
		return {
			record: saved.record,
			migratedFromLegacy: saved.ok,
			...(saved.ok ? {} : { error: saved.error })
		};
	} catch {
		return { record: null, migratedFromLegacy: false };
	}
}

export function clearPendingSubmission(
	storage: StorageLike | null,
	scope: SubmissionScope
): boolean {
	if (!isValidScope(scope) || !storage) return false;
	try {
		storage.removeItem(scopedPendingKey(scope));
		return true;
	} catch {
		return false;
	}
}

export function confirmedSubmissionState(
	status: number,
	serverState: unknown,
	receiptId: unknown,
	payloadHash: unknown
): 'accepted' | 'graded' | 'pending_review' | undefined {
	if (typeof receiptId !== 'string' || !receiptId.trim() ||
		typeof payloadHash !== 'string' || !/^[a-f0-9]{64}$/i.test(payloadHash)) {
		return undefined;
	}
	if (status === 202 && serverState === 'pending_review') return 'pending_review';
	if (status !== 200) return undefined;
	if (serverState === 'accepted' || serverState === 'grading') return 'accepted';
	if (serverState === 'graded' || serverState === 'approved') return 'graded';
	return undefined;
}

/** other_part: the test went on without this page, which has to ask for its questions again. */
type WebhookDecline = 'locked' | 'rejected_permanent' | 'other_part';

const permanentWebhookResponses: Record<number, readonly string[]> = {
	400: [
		'Invalid answers',
		'Missing student identifier (sid / USER_NAME)',
		'Invalid or missing score (sp)',
		'Invalid or missing max score (tp)',
		'Missing iSpring detailed results XML (dr is required)',
		'Invalid iSpring detailed results XML'
	],
	403: ['invalid attempt token', 'active session not found', 'attempt token superseded or reset'],
	409: ['final submission already recorded; overwrite rejected', 'grace period exceeded']
};

// These are the webhook's exact plaintext replies, not arbitrary proxy
// status codes, substrings, or error messages embedded in JSON/HTML.
export function classifyWebhookDecline(
	status: number,
	text: unknown,
	contentType: string | null | undefined
): WebhookDecline | undefined {
	if (contentType?.split(';')[0]?.trim().toLowerCase() !== 'text/plain' || typeof text !== 'string') {
		return undefined;
	}
	const body = text.trim();
	if (status === 403 && body === 'session is locked') return 'locked';
	if (status === 412 && body === 'another part of the test is open') return 'other_part';
	return permanentWebhookResponses[status]?.includes(body) ? 'rejected_permanent' : undefined;
}

export function parseWebhookResponseMeta(
	status: number,
	headers: { get(name: string): string | null },
	bodyText: string
): {
	submissionStatus?: ClientSubmissionState;
	decline?: WebhookDecline;
	receiptId?: string;
	payloadHash?: string;
	reason?: string;
	message?: string;
} {
	const text = bodyText.trim();
	const decline = classifyWebhookDecline(status, text, headers.get('Content-Type'));
	if (decline) return { decline, message: text };
	let parsed: unknown;
	try {
		parsed = JSON.parse(text);
	} catch {
		return {};
	}
	if (!isRecord(parsed)) return {};
	const message = typeof parsed.message === 'string' ? parsed.message : undefined;
	if (parsed.status !== 'success' || !isRecord(parsed.data)) {
		return { message };
	}
	const { receipt_id: receiptId, payload_sha256: payloadHash, submission_status: serverState, quarantine_reason: why } = parsed.data;
	for (const [name, value] of [
		['X-Aether-Receipt-Id', receiptId],
		['X-Aether-Payload-Hash', payloadHash],
		['X-Aether-Submission-Status', serverState]
	] as const) {
		const header = headers.get(name)?.trim();
		if (header && header !== value) return { message };
	}
	const submissionStatus = confirmedSubmissionState(status, serverState, receiptId, payloadHash);
	if (!submissionStatus) return { message };
	return { submissionStatus, receiptId: receiptId as string, payloadHash: payloadHash as string, reason: typeof why === 'string' ? why : undefined, message };
}

// Only actual lease removal/transfer responses should stop the exam timers.
export function isSupersededExamLease(err: unknown): boolean {
	if (!(err instanceof Error) || !('status' in err) || err.status !== 409) return false;
	const reason = 'Sesi perangkat ini telah dipindahkan ke perangkat lain atau ditutup';
	return err.message === reason || err.message === reason + ' oleh pengawas';
}
