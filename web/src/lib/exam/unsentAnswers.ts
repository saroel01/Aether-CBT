// Answers that have not been handed in: what the supervisor is told about the copy on the
// server, and how a device finds the ones it still has to send.
import type { LiveStudentStatus } from '#lib/types/api.js';
import type { SchoolTimezone } from '#lib/utils/format.js';
import type { PendingSubmissionRecord } from './pendingSubmission.js';
import type { SavedAnswers } from './savedAnswers.js';
import type { Answer } from './sheet.js';

type Saved = Pick<LiveStudentStatus, 'answered_count' | 'total_questions' | 'answers_saved_at'>;

export const hasSavedAnswers = (s: Saved): boolean => Boolean(s.answers_saved_at) && s.answered_count > 0;

export function savedAnswersText(s: Saved, timeZone?: SchoolTimezone): string {
	if (!s.answers_saved_at || !hasSavedAnswers(s)) return 'Belum ada jawaban siswa ini di server.';
	const time = new Intl.DateTimeFormat('id-ID', { hour: '2-digit', minute: '2-digit', hour12: false, timeZone }).format(new Date(s.answers_saved_at));
	return `${s.answered_count} dari ${s.total_questions} soal sudah terjawab dan tersimpan di server, terakhir pukul ${time}.`;
}

/** Marks a student whose device never handed in. */
export const autoCollectedText = (s: Saved): string => `Dikumpulkan otomatis, ${s.answered_count} dari ${s.total_questions} terjawab`;

const REASONS: Record<string, string> = {
	'answers saved on the server': 'Ujian siswa ini diakhiri sebelum jawabannya terkirim. Ini jawaban terakhir yang tersimpan di server.',
	'sent after the saved answers were handed in': 'Perangkat baru tersambung setelah jawaban yang tersimpan di server dikumpulkan, dan isinya berbeda. Yang dinilai sekarang jawaban dari server. Jika disetujui, jawaban ini menggantikannya.',
	'grace period exceeded': 'Dikirim lebih dari 5 menit setelah waktu habis.',
	'submitted after force-close': 'Dikirim setelah ujian siswa ini diakhiri.',
	'submitted after session closed': 'Dikirim setelah ujian siswa ini ditutup.'
};

export const reviewReason = (code: string | null | undefined): string => (code && REASONS[code]) || code || '-';

/** Whether answers on this device still have to be sent: never tried, or cut off while sending. */
export const stillToSend = (pending: Pick<PendingSubmissionRecord, 'state'> | null, kept: SavedAnswers | null): boolean =>
	pending ? pending.state === 'local_only' : kept !== null;

/** Whether there is anything in these answers at all. */
export const hasAnswers = (answers: readonly Answer[] | null | undefined): boolean => answers?.some(a => Object.keys(a).length > 0) ?? false;
