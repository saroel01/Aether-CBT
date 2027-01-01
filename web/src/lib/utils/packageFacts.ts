import type { PackageGradingSummary } from '#lib/types/api.js';

/** What iSpring says about a set of questions. A student may get only some of them. */
export interface PackageFacts {
	questions: number;
	perStudent: number;
	/** Time limit typed in iSpring, 0 without one. */
	minutes: number;
}

export function packageFacts(summary?: PackageGradingSummary | null): PackageFacts | undefined {
	if (!summary?.total_questions) return undefined;
	return { questions: summary.total_questions, perStudent: summary.questions_per_student ?? 0, minutes: summary.minutes ?? 0 };
}

/** For whoever plans the exam: how many questions each student works on, and for how long. */
export function describeFacts(facts?: PackageFacts): string {
	if (!facts?.questions) return '';
	const { questions, perStudent, minutes } = facts;
	const count = perStudent > 0 && perStudent < questions
		? `Setiap siswa mendapat ${perStudent} dari ${questions} soal, dipilih acak.`
		: `Berisi ${questions} soal.`;
	return minutes ? `${count} Waktu dari pembuat soal ${minutes} menit.` : count;
}

/** The time limit from iSpring when the form accepts it, else what the form already has. */
export function suggestMinutes(facts: PackageFacts | undefined, current: string, min: number, max: number): string {
	return facts && facts.minutes >= min && facts.minutes <= max ? String(facts.minutes) : current;
}
