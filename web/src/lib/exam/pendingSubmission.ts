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

export function normalizeSubmissionPayload(rawPayload: string, scope: SubmissionScope): string {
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

export function parseWebhookResponseMeta(
	status: number,
	headers: { get(name: string): string | null },
	bodyText: string
): {
	submissionStatus?: ClientSubmissionState;
	receiptId?: string;
	payloadHash?: string;
	message?: string;
} {
	const out: {
		submissionStatus?: ClientSubmissionState;
		receiptId?: string;
		payloadHash?: string;
		message?: string;
	} = {};

	const hReceipt = headers.get('X-Aether-Receipt-Id')?.trim();
	const hStatus = headers.get('X-Aether-Submission-Status')?.trim();
	const hHash = headers.get('X-Aether-Payload-Hash')?.trim();
	if (hReceipt) out.receiptId = hReceipt;
	if (hHash) out.payloadHash = hHash;
	if (isValidSubmissionState(hStatus)) out.submissionStatus = hStatus;

	const trimmed = bodyText.trim();
	if (trimmed.startsWith('{')) {
		try {
			const parsed: unknown = JSON.parse(trimmed);
			if (isRecord(parsed)) {
				const data = isRecord(parsed.data) ? parsed.data : parsed;
				if (typeof data.receipt_id === 'string' && data.receipt_id.trim()) {
					out.receiptId = data.receipt_id.trim();
				}
				if (typeof data.payload_sha256 === 'string' && data.payload_sha256.trim()) {
					out.payloadHash = data.payload_sha256.trim();
				}
				const rawStatus = data.submission_status ?? data.status;
				if (isValidSubmissionState(rawStatus)) {
					out.submissionStatus = rawStatus;
				}
				if (typeof parsed.message === 'string' && parsed.message.trim()) {
					out.message = parsed.message.trim();
				}
			}
		} catch {
			// Plain-text legacy body.
		}
	} else if (trimmed) {
		out.message = trimmed;
	}

	if (!out.submissionStatus) {
		if (status === 202) out.submissionStatus = 'pending_review';
		else if (status >= 200 && status < 300) out.submissionStatus = 'accepted';
		else if (status === 409) out.submissionStatus = 'rejected_permanent';
	}
	return out;
}
