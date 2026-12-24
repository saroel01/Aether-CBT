export type StudentReceiptState = 'accepted' | 'graded' | 'pending_review' | 'rejected' | 'failed';

export interface StudentReceipt {
	id: string;
	hash: string;
	currentAttempt: boolean;
	state: StudentReceiptState;
	/** Made from the answers saved on the server; this device may hold newer ones. */
	savedCopy: boolean;
	/** Why it waits for a decision. */
	reason: string;
}

/** Sent after the saved answers were handed in: waits for a decision, while those already count. */
export const LATER_ANSWERS = 'sent after the saved answers were handed in';

export function readStudentReceipt(value: unknown, expectedReceiptId = ''): StudentReceipt | null {
	if (!value || typeof value !== 'object') return null;
	const { receipt_id: id, payload_sha256: hash, submission_status: status, current_attempt: isCurrent, saved_copy: copy, quarantine_reason: why } = value as Record<string, unknown>;
	if (typeof id !== 'string' || !id.trim() || (expectedReceiptId && id !== expectedReceiptId) ||
		typeof hash !== 'string' || !/^[a-f0-9]{64}$/i.test(hash)) return null;
	const rest = { id, hash, currentAttempt: isCurrent === true, savedCopy: copy === true, reason: typeof why === 'string' ? why : '' };
	switch (status) {
		case 'accepted':
		case 'grading':
			return { ...rest, state: 'accepted' };
		case 'approved':
		case 'graded':
			return { ...rest, state: 'graded' };
		case 'pending_review':
		case 'rejected':
		case 'failed':
			return { ...rest, state: status };
		default:
			return null;
	}
}

export function receiptLabel(state: StudentReceiptState): string {
	return {
		accepted: 'Jawaban sudah diterima',
		// An essay may still wait for its teacher, so this never says that everything is graded.
		graded: 'Jawaban sudah diterima',
		pending_review: 'Menunggu pemeriksaan pengawas',
		rejected: 'Kiriman ditolak',
		failed: 'Jawaban diterima, belum dapat dinilai'
	}[state];
}

export function receiptBlocksStart(receipt: StudentReceipt | null | undefined): boolean {
	return Boolean(receipt && (receipt.currentAttempt || receipt.state === 'accepted' || receipt.state === 'graded'));
}
