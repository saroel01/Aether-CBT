import type { ExamScreen } from '#lib/types/api.js';
import type { AttemptState, QuizState } from '#lib/utils/quiz.js';

export interface Named {
	id: number;
	name: string;
}

export interface TryoutPart {
	session_id: number;
	subject_id: number;
	subject: string;
	package_id: number;
	package_name: string;
	start_at: string;
	end_at: string;
	minutes: number;
	/** Only the students who chose the subject take it. */
	elective: boolean;
	state: QuizState;
	/** Running, over, or already opened by a student. */
	begun: boolean;
	submitted: number;
	expected: number;
	/** The committee can give it more time now. */
	extendable?: boolean;
	/** The committee can decide when it starts. */
	startable?: boolean;
	screen?: ExamScreen;
	animate?: boolean;
}

export interface Tryout {
	id: number;
	name: string;
	/** Absent for teachers. */
	token?: string;
	/** The parts follow each other on one clock, as in the UTBK. */
	sequential: boolean;
	gap_minutes: number;
	state: QuizState;
	classes: Named[];
	parts: TryoutPart[];
}

export interface TryoutScore {
	session_id: number;
	state: AttemptState;
	score?: number;
	/** Score without the essays, only while one waits for correction. */
	provisional?: number;
	/** Practice IRT score, once calculated. */
	irt?: number;
}

export interface TryoutStudent {
	id: number;
	number: string;
	name: string;
	class_id: number;
	class: string;
	scores: TryoutScore[];
	/** Parts with a final score. */
	taken: number;
	/** Set, with the ranks, once every part of the student has a final score. */
	average?: number;
	class_rank?: number;
	rank?: number;
	/** Average IRT score, once every part has one. */
	irt?: number;
}

export type IrtState = 'ready' | 'few_participants' | 'few_questions';

export interface TryoutResults {
	calculations: { session_id: number; state: IrtState; participants: number; questions: number; calculated_at: string; stale: boolean }[];
	shown_at?: string;
	/** Students may read the questions and the keys as well. */
	review: boolean;
	visible: boolean;
	/** Students who still work or whose answers are being graded. */
	waiting: number;
}

export interface TryoutBook {
	now: string;
	tryout: Tryout;
	students: TryoutStudent[];
	mixed_electives: boolean;
	ranked: number;
	results: TryoutResults;
}

export interface TryoutPackage extends Named {
	subject_id?: number;
	teacher?: string;
	class_ids?: number[];
	/** A copy the server made for one section of a tryout. */
	copy_of?: number;
	scored: boolean;
	questions?: number;
	questions_per_student?: number;
	/** Time limit typed in iSpring. */
	minutes?: number;
	/** Can use the student page of Aether Quiz Crafter. */
	crafter?: boolean;
	/** Practice cannot be part of a tryout. */
	practice?: boolean;
	/** Neither can a test of ability, which has no score. */
	ability?: boolean;
}

export interface TryoutOptions {
	classes: Named[];
	subjects: Named[];
	packages: TryoutPackage[];
}

export interface ElectiveStudent extends Named {
	number: string;
	class_id: number;
	class: string;
	subject_ids: number[];
}

/** One subject in the form. Times are wall-clock times of the school, as in a date field. */
export interface PartRow {
	key: number;
	session_id: number;
	subject_id: number;
	package_id: number;
	start: string;
	minutes: string;
	elective: boolean;
	begun: boolean;
	/** Only for questions of Aether Quiz Crafter. */
	screen: ExamScreen;
	animate: boolean;
	/** Only for a part that has begun and may have been given extra time. */
	end?: string;
}

const MINUTE = 60_000;
/** The start of the next exam is rounded up to this, so the timetable stays readable. */
const STEP = 5 * MINUTE;

const wall = (value: string): number => Date.parse(`${value.slice(0, 16)}:00Z`);
const toWall = (time: number): string => new Date(time).toISOString().slice(0, 16);

/** When a part closes, or NaN while the row is incomplete. */
export function partEnd(row: PartRow, slack: number): number {
	if (row.end) return wall(row.end);
	return /^\d{1,3}$/.test(row.minutes.trim()) ? wall(row.start) + (Number(row.minutes) + slack) * MINUTE : NaN;
}

/** When a part may start after the others. Electives in a row share an hour, because a class splits up between them. */
export function nextStart(rows: PartRow[], elective: boolean, slack: number): string | null {
	const last = rows.at(-1);
	if (!last) return null;
	if (elective && last.elective && !Number.isNaN(wall(last.start))) return last.start;
	const ends = rows.map((row) => partEnd(row, slack)).filter((end) => !Number.isNaN(end));
	return ends.length ? toWall(Math.ceil(Math.max(...ends) / STEP) * STEP) : null;
}

/** Lines the parts up one after another from the first. Parts that have begun stay. */
export function arrange(rows: PartRow[], slack: number): PartRow[] {
	const done: PartRow[] = [];
	for (const row of rows) {
		const start = row.begun ? null : nextStart(done, row.elective, slack);
		done.push(start ? { ...row, start } : row);
	}
	return done;
}

/** For each row that overlaps an earlier one: the row it runs into. */
export function overlaps(rows: PartRow[], slack: number): Map<number, PartRow> {
	const found = new Map<number, PartRow>();
	rows.forEach((row, i) => {
		const other = rows.slice(0, i).find((o) => !(o.elective && row.elective) &&
			wall(row.start) < partEnd(o, slack) && wall(o.start) < partEnd(row, slack));
		if (other) found.set(row.key, other);
	});
	return found;
}

/** The sections of the UTBK 2027 as announced in December 2026. The minutes are those of 2026, with 42.5 rounded up. */
export const UTBK_SECTIONS = [
	{ name: 'Penalaran Umum', questions: 30, minutes: 30 },
	{ name: 'Pengetahuan dan Pemahaman Umum', questions: 20, minutes: 15 },
	{ name: 'Pemahaman Bacaan dan Menulis', questions: 20, minutes: 25 },
	{ name: 'Pengetahuan Kuantitatif', questions: 20, minutes: 20 },
	{ name: 'Literasi Ilmu Pengetahuan', questions: 30, minutes: 43 },
	{ name: 'Literasi Bahasa Inggris', questions: 20, minutes: 20 },
	{ name: 'Penalaran Matematika', questions: 20, minutes: 43 }
] as const;

/** Adds the sections the school does not have as a subject yet. Those get an id below zero until the tryout is saved. */
export function withSections(subjects: Named[]): Named[] {
	const known = new Set(subjects.map((s) => s.name.toLowerCase()));
	return [...subjects, ...UTBK_SECTIONS.map((s, i) => ({ id: -1 - i, name: s.name as string })).filter((s) => !known.has(s.name.toLowerCase()))];
}

/** The seven sections as rows of the form. */
export function utbkRows(subjects: Named[], key: () => number): PartRow[] {
	return UTBK_SECTIONS.map(({ name, minutes }) => ({
		key: key(), session_id: 0, subject_id: subjects.find((s) => s.name.toLowerCase() === name.toLowerCase())?.id ?? 0, package_id: 0,
		start: '', minutes: String(minutes), elective: false, begun: false, screen: 'cbt' as const, animate: false
	}));
}

/** Start and end of parts that follow each other. An incomplete row leaves the ones after it open. */
export function chain(rows: PartRow[], start: string, gap: number): ({ start: string; end: string } | null)[] {
	let next = wall(start);
	return rows.map((row) => {
		if (row.begun && row.end) {
			next = wall(row.end) + gap * MINUTE;
			return { start: row.start, end: row.end };
		}
		const end = next + (/^\d{1,3}$/.test(row.minutes.trim()) ? Number(row.minutes) : NaN) * MINUTE;
		const times = Number.isNaN(end) ? null : { start: toWall(next), end: toWall(end) };
		next = end + gap * MINUTE;
		return times;
	});
}

/** What the parts of a tryout are called. */
export const partWord = (sequential?: boolean): string => (sequential ? 'bagian' : 'mapel');

export interface PackageOption {
	value: number;
	label: string;
	disabled: boolean;
}

/** Whether the server will use a copy, because the questions belong to another subject or miss a class. */
export function needsCopy(pkg: TryoutPackage | undefined, subject: number, classes: number[]): boolean {
	return Boolean(pkg?.subject_id && (pkg.subject_id !== subject || classes.some((id) => !pkg.class_ids?.includes(id))));
}

/**
 * Questions that fit a subject. The ones that cannot be used say why. A section of a sequential
 * tryout takes the questions of any subject. A copy made for a section shows only where it is used.
 */
export function packageOptions(options: TryoutOptions, subject: number, classes: number[], sequential = false, current = 0): PackageOption[] {
	const names = new Map(options.classes.map((c) => [c.id, c.name]));
	return options.packages
		.filter((p) => (sequential || !p.subject_id || p.subject_id === subject) && (!p.copy_of || p.id === current))
		.map((p) => {
			const missing = p.subject_id && !sequential ? classes.filter((id) => !p.class_ids?.includes(id)).map((id) => names.get(id) ?? '') : [];
			const reason = p.practice ? 'kuis latihan' : p.ability ? 'tes kemampuan' : !p.scored ? 'nilai esai belum diisi' : missing.length ? `belum untuk ${missing.join(', ')}` : '';
			return { value: p.id, label: [p.name, p.teacher, reason].filter(Boolean).join(', '), disabled: Boolean(reason), own: p.subject_id === subject };
		})
		.sort((a, b) => Number(a.disabled) - Number(b.disabled) || Number(b.own) - Number(a.own))
		.map(({ value, label, disabled }) => ({ value, label, disabled }));
}

const SCORE_NOTE: Readonly<Record<AttemptState, string>> = {
	absent: 'Tidak ikut', scheduled: 'Belum mulai', working: 'Mengerjakan', grading: 'Dinilai', essay: 'Esai belum dikoreksi', scored: ''
};

export function tryoutScoreNote(score: TryoutScore): string {
	return SCORE_NOTE[score.state];
}

/** The part a student should see first: the one to do now, else the next one, else the last one held. */
export function duePart<T extends { waktu_mulai: string; waktu_selesai: string }>(parts: T[], open: (part: T) => boolean, now: number): T | undefined {
	const ordered = [...parts].sort((a, b) => Date.parse(a.waktu_mulai) - Date.parse(b.waktu_mulai));
	return ordered.find(open) ?? ordered.find((part) => Date.parse(part.waktu_mulai) > now) ??
		ordered.filter((part) => Date.parse(part.waktu_selesai) > now).at(-1) ?? ordered.at(-1);
}
