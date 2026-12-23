export type StudentReceiptState = 'accepted' | 'graded' | 'pending_review' | 'rejected' | 'failed';

export interface StudentReceipt {
	id: string;
	hash: string;
	currentAttempt: boolean;
	state: StudentReceiptState;
}

export function readStudentReceipt(value: unknown, expectedReceiptId = ''): StudentReceipt | null {
	if (!value || typeof value !== 'object') return null;
	const { receipt_id: id, payload_sha256: hash, submission_status: status, current_attempt: isCurrent } = value as Record<string, unknown>;
	if (typeof id !== 'string' || !id.trim() || (expectedReceiptId && id !== expectedReceiptId) ||
		typeof hash !== 'string' || !/^[a-f0-9]{64}$/i.test(hash)) return null;
	switch (status) {
		case 'accepted':
		case 'grading':
			return { id, hash, currentAttempt: isCurrent === true, state: 'accepted' };
		case 'approved':
		case 'graded':
			return { id, hash, currentAttempt: isCurrent === true, state: 'graded' };
		case 'pending_review':
		case 'rejected':
		case 'failed':
			return { id, hash, currentAttempt: isCurrent === true, state: status };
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
