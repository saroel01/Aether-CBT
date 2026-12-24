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
}

export interface Tryout {
	id: number;
	name: string;
	/** Absent for teachers. */
	token?: string;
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
	scored: boolean;
	questions?: number;
	questions_per_student?: number;
	/** Time limit typed in iSpring. */
	minutes?: number;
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

export interface PackageOption {
	value: number;
	label: string;
	disabled: boolean;
}

/** Questions that fit a subject. The ones that cannot be used say why. */
export function packageOptions(options: TryoutOptions, subject: number, classes: number[]): PackageOption[] {
	const names = new Map(options.classes.map((c) => [c.id, c.name]));
	return options.packages
		.filter((p) => !p.subject_id || p.subject_id === subject)
		.map((p) => {
			const missing = p.subject_id ? classes.filter((id) => !p.class_ids?.includes(id)).map((id) => names.get(id) ?? '') : [];
			const reason = !p.scored ? 'nilai esai belum diisi' : missing.length ? `belum untuk ${missing.join(', ')}` : '';
			return { value: p.id, label: [p.name, p.teacher, reason].filter(Boolean).join(', '), disabled: Boolean(reason), own: Boolean(p.subject_id) };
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
