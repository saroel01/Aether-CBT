import type { StoredAttempt } from '#lib/stores/auth.svelte.js';
import { loadPendingSubmission } from './pendingSubmission.js';
import { loadByToken } from './savedAnswers.js';
import { stillToSend } from './unsentAnswers.js';

/** True when this device holds answers of the attempt that the server has not received yet. */
export function unsentExam(tenantId: number, attempt: StoredAttempt | null): boolean {
	if (!attempt) return false;
	const { pesertaId, pesertaNoId, sessionId, attemptToken } = attempt;
	try {
		return stillToSend(loadPendingSubmission(localStorage, { tenantId, pesertaId, pesertaNoId, sessionId, attemptToken }).record,
			loadByToken(localStorage, { tenantId, pesertaId, sessionId, attemptToken }));
	} catch {
		return false; // Storage is blocked.
	}
}
