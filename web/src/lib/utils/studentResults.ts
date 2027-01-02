import type { Answer, Passage, Question } from '#lib/exam/sheet.js';
import type { IrtState } from '#lib/utils/tryout.js';

export interface Share { right: number; of: number }

/** What one student achieved in one subject of a tryout. */
export interface StudentPart {
	session_id: number;
	subject: string;
	start_at: string;
	taken: boolean;
	score?: number;
	provisional?: number;
	irt?: number;
	irt_state?: IrtState;
	questions: number;
	right: number;
	partial: number;
	wrong: number;
	empty: number;
	essays: number;
	/** Participants did not all receive the same questions. */
	varied: boolean;
	easy?: Share;
	medium?: Share;
	hard?: Share;
	/** Questions left out of these three, because guessing gets too many of them right. */
	guessable?: number;
	review: 'open' | 'off' | 'busy' | 'missing';
}

export interface StudentTryout {
	id: number;
	name: string;
	/** The parts were held one after another, as in the UTBK. */
	sequential: boolean;
	start_at: string;
	end_at: string;
	parts: StudentPart[];
	average?: number;
	irt?: number;
}

export type Outcome = 'right' | 'partial' | 'wrong' | 'empty' | 'essay' | 'info' | 'unscored';

/** The key, or the student's own answer in the same form. */
export interface ShownAnswer extends Answer {
	accepted?: string[][];
	rule?: string;
}

export interface ReviewQuestion extends Question {
	outcome: Outcome;
	awarded: number;
	max: number;
	answer: Answer;
	key?: ShownAnswer;
	/** What the teacher wrote about the right answer. */
	explanation?: Passage;
	/** Everybody got full points, because the question was wrong. */
	bonus?: boolean;
	/** An essay that waits for the teacher. */
	pending?: boolean;
	/** Percentage of the participants who were fully right. */
	right_share?: number;
}

export const OUTCOME_LABEL: Readonly<Record<Outcome, string>> = {
	right: 'Benar', partial: 'Benar sebagian', wrong: 'Salah', empty: 'Tidak dijawab', essay: 'Esai', info: 'Bacaan', unscored: 'Tidak dinilai'
};

export function verdict(q: ReviewQuestion): string {
	return q.bonus ? 'Nilai penuh untuk semua' : q.pending ? 'Menunggu koreksi guru' : OUTCOME_LABEL[q.outcome];
}

/** Questions that show own answer and key together; the others show one at a time. */
export const showsBoth = (q: Question): boolean =>
	q.type === 'single' || q.type === 'trueFalse' || q.type === 'multiple' || q.type === 'hotspot';

/** Lets the question sheet show the student's answer the way it shows a key. */
export function asShown(q: Question, a: Answer): ShownAnswer {
	switch (q.type) {
		case 'blanks': return { ...a, accepted: (a.texts ?? []).map((t) => [t || '–']) };
		case 'text': return { ...a, accepted: [[a.text || '–']] };
		case 'number': return { ...a, rule: [a.text, a.unit].filter(Boolean).join(' ') || '–' };
		default: return a;
	}
}

/** Why a part has no IRT score, or an empty text. */
export function irtNote(part: StudentPart): string {
	if (part.irt !== undefined || !part.taken) return '';
	if (part.irt_state === 'few_participants') return 'Skor IRT latihan tidak dihitung karena pesertanya kurang dari 30.';
	if (part.irt_state === 'few_questions') return 'Skor IRT latihan tidak dihitung karena soalnya terlalu sedikit.';
	return '';
}

export function reviewNote(part: StudentPart): string {
	if (part.review === 'busy') return 'Pembahasan dibuka setelah ujian lain yang memakai soal ini selesai.';
	if (part.review === 'off') return 'Panitia tidak membuka pembahasan tryout ini.';
	return '';
}

/** Short reasons why the two scores differ, only those that hold for this student. */
export function scoreReasons(t: StudentTryout): string[] {
	const parts = t.parts.filter((p) => p.irt !== undefined);
	if (!parts.length) return [];
	return [
		'Nilai menghitung poin dari jawaban Anda. Skor IRT latihan melihat soal mana yang Anda jawab benar, lalu membandingkannya dengan jawaban semua peserta. Karena itu, dua siswa dengan nilai yang sama bisa mendapat skor IRT yang berbeda.',
		...(parts.some((p) => p.partial > 0) ? ['Soal yang benar sebagian menambah nilai, tetapi belum dihitung benar pada skor IRT latihan.'] : []),
		...(parts.some((p) => p.essays > 0) ? ['Esai ikut dalam nilai, tetapi tidak ikut dalam skor IRT latihan.'] : []),
		...(parts.some((p) => p.varied) ? ['Soal setiap siswa tidak sama persis. Soal yang tidak Anda dapat tidak dihitung salah.'] : []),
		'Skornya berada di antara 200 dan 800, dan 500 adalah rata-rata peserta tryout ini. Skor ini untuk mengenal cara penilaian IRT, bukan perkiraan nilai TKA atau UTBK.'
	];
}
