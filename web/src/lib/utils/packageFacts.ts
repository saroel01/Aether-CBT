import type { PackageGradingSummary } from '#lib/types/api.js';

/** What iSpring says about a set of questions. A student may get only some of them. */
export interface PackageFacts {
	questions: number;
	perStudent: number;
	/** Time limit typed in iSpring, 0 without one. */
	minutes: number;
	/** Questions that ask for an opinion and have no points. */
	opinions?: number;
}

export function packageFacts(summary?: PackageGradingSummary | null): PackageFacts | undefined {
	if (!summary?.total_questions) return undefined;
	return { questions: summary.total_questions, perStudent: summary.questions_per_student ?? 0, minutes: summary.minutes ?? 0, ...(summary.opinions ? { opinions: summary.opinions } : {}) };
}

/** For whoever plans the exam: how many questions each student works on, and for how long. */
export function describeFacts(facts?: PackageFacts): string {
	if (!facts?.questions) return '';
	const { questions, perStudent, minutes } = facts;
	const count = perStudent > 0 && perStudent < questions
		? `Setiap siswa mendapat ${perStudent} dari ${questions} soal, dipilih acak.`
		: `Berisi ${questions} soal.`;
	const all = facts.opinions ? `${count} Ditambah ${facts.opinions} pertanyaan yang tidak dinilai.` : count;
	return minutes ? `${all} Waktu dari pembuat soal ${minutes} menit.` : all;
}

/** The time limit from iSpring when the form accepts it, else what the form already has. */
export function suggestMinutes(facts: PackageFacts | undefined, current: string, min: number, max: number): string {
	return facts && facts.minutes >= min && facts.minutes <= max ? String(facts.minutes) : current;
}
