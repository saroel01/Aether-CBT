import type { ExamScreen, LiveStudentStatus, PackageGradingSummary, RoomSessionSummary } from '#lib/types/api.js';
import type { AbilityResult } from '#lib/utils/ability.js';
import type { Group, GroupPackage } from '#lib/utils/teaching.js';

export type QuizKind = 'susulan' | 'remedial';
export type QuizState = 'upcoming' | 'running' | 'over';

/** An exam a teacher holds without an admin. */
export interface Quiz {
	id: number;
	/** The quiz itself, or the quiz a makeup or remedial follows. */
	root_id: number;
	kind?: QuizKind;
	name: string;
	label: string;
	subject: string;
	subject_id: number;
	package_id: number;
	package_name: string;
	kkm: number;
	classes: string[];
	start_at: string;
	end_at: string;
	minutes: number;
	token: string;
	state: QuizState;
	submitted: number;
	expected: number;
	screen?: ExamScreen;
	animate?: boolean;
	/** The questions can use the student page of Aether Quiz Crafter. */
	crafter?: boolean;
	screen_locked?: boolean;
	/** Practice, given question by question. Its results are scores only when counted. */
	practice?: boolean;
	counted?: boolean;
	/** It tells how far a student can go: no score, no KKM, no remedial. */
	ability?: boolean;
}

export type AttemptState = 'absent' | 'scheduled' | 'working' | 'grading' | 'essay' | 'scored';

export interface QuizScore {
	id: number;
	number: string;
	name: string;
	class_id: number;
	class: string;
	state: AttemptState;
	makeup?: boolean;
	original?: number;
	provisional?: number;
	remedial?: number;
	remedial_state?: AttemptState;
	final?: number;
	passed?: boolean;
	/** In the place of every score. */
	ability?: AbilityResult;
}

export interface QuizDetail {
	now: string;
	quiz: Quiz;
	family: Quiz[];
	session: RoomSessionSummary | null;
	students: LiveStudentStatus[];
	scores: QuizScore[];
	/** Students a makeup or a remedial would be for now. */
	makeup: number;
	remedial: number;
	/** Students whose essays still wait for correction. */
	waiting: number;
}

export interface QuizClash {
	name: string;
	classes: string[];
	start_at: string;
	end_at: string;
}

/** Questions a teacher can hold a quiz with, and the classes of theirs that use them. */
export interface QuizChoice {
	id: number;
	name: string;
	subject: string;
	subject_id: number;
	classes: { id: number; name: string }[];
	/** Classes of colleagues that use the same questions. */
	shared: string[];
	/** How many questions there are, and the time limit typed in iSpring. */
	summary?: PackageGradingSummary | null;
	/** See Quiz. */
	crafter?: boolean;
	practice?: boolean;
	ability?: boolean;
}

/** The server admits students this many minutes longer than the working time. */
export const ENTRY_SLACK = 10;
export const MIN_MINUTES = 5;
export const MAX_MINUTES = 300;

export const QUIZ_STATE: Readonly<Record<QuizState, { label: string; tone: 'accent' | 'success' | 'neutral' }>> = {
	upcoming: { label: 'Terjadwal', tone: 'accent' },
	running: { label: 'Berlangsung', tone: 'success' },
	over: { label: 'Selesai', tone: 'neutral' }
};

export function quizChoice(group: Group, pkg: GroupPackage): QuizChoice | null {
	if (pkg.replaced || pkg.transferring) return null;
	const covered = new Set((pkg.classes ?? []).map((c) => c.class_id));
	const own = new Map(group.classes.filter((c) => covered.has(c.class_id)).map((c) => [c.class_id, c.class_name]));
	if (!own.size) return null;
	return {
		id: pkg.id, name: pkg.nama, subject: pkg.subject_name, subject_id: pkg.subject_id,
		classes: [...own].map(([id, name]) => ({ id, name })),
		shared: (pkg.classes ?? []).filter((c) => !own.has(c.class_id)).map((c) => c.class_name),
		summary: pkg.grading_summary,
		...(pkg.entry_path === 'quiz.json' && { crafter: true }),
		...(pkg.grading_summary?.steps && { practice: true }),
		...(pkg.grading_summary?.ability && { ability: true })
	};
}

/** Every package once, also when it appears in more than one teaching group. */
export function quizChoices(groups: Group[]): QuizChoice[] {
	const found = new Map<number, QuizChoice>();
	for (const group of groups) {
		for (const pkg of group.packages) {
			const choice = quizChoice(group, pkg);
			if (!choice) continue;
			const known = found.get(choice.id);
			if (!known) { found.set(choice.id, choice); continue; }
			const own = new Map([...known.classes, ...choice.classes].map((c) => [c.id, c]));
			const names = new Set([...own.values()].map((c) => c.name));
			found.set(choice.id, { ...known, classes: [...own.values()], shared: known.shared.filter((n) => !names.has(n)) });
		}
	}
	return [...found.values()];
}

/** Whole minutes inside the allowed range, or null. */
export function readMinutes(value: string): number | null {
	if (!/^\d{1,3}$/.test(value.trim())) return null;
	const minutes = Number(value);
	return minutes >= MIN_MINUTES && minutes <= MAX_MINUTES ? minutes : null;
}

export function readKkm(value: string): number | null {
	const text = value.trim().replace(',', '.');
	if (!/^\d{1,3}(\.\d+)?$/.test(text)) return null;
	const kkm = Number(text);
	return kkm <= 100 ? kkm : null;
}

/** When the quiz closes and unfinished work is handed in, or null while the form is incomplete. */
export function quizEnd(start: number, minutes: number | null): Date | null {
	return minutes === null || Number.isNaN(start) ? null : new Date(start + (minutes + ENTRY_SLACK) * 60_000);
}

export function scoreNote(s: QuizScore): string {
	switch (s.state) {
		case 'absent': return 'Belum ikut';
		case 'scheduled': return 'Belum mulai';
		case 'working': return 'Sedang mengerjakan';
		case 'grading': return 'Sedang dinilai';
		case 'essay': return 'Esai belum dikoreksi';
	}
	const result = s.passed === undefined ? '' : s.passed ? 'Tuntas' : 'Belum tuntas';
	const extra = s.remedial !== undefined ? 'sudah remedial'
		: s.remedial_state === 'essay' ? 'esai remedial belum dikoreksi'
		: s.remedial_state ? 'menunggu remedial'
		: s.makeup ? 'ikut susulan' : '';
	return [result, extra].filter(Boolean).join(', ');
}
