import type { PackageGradingSummary } from '#lib/types/api.js';

export interface TeachingOption {
	class_id: number; class_name: string;
	subject_id: number; subject_name: string;
}
interface Scope {
	teacher_id: number; teacher_name: string;
	subject_id: number; subject_name: string;
	academic_year: string; semester: number;
}
export interface Assignment extends TeachingOption, Scope { id: number; grade?: string }
export interface PackageClass {
	class_id: number; class_name: string; grade: string;
	teacher_id: number; teacher_name: string;
}
export interface TeacherPackage extends Scope {
	id: number; nama: string; assignment_ids: number[];
	blueprint_locked: boolean; created_at: string; original_class_names?: string[];
	check_errors?: number | null; check_warnings?: number | null;
	grading_summary?: PackageGradingSummary | null;
	classes?: PackageClass[];
	/** A colleague may look; only the maker and admin may change. */
	viewer?: boolean;
	uploaded_by_role?: string;
	entry_path?: string;
	question_count?: number; blueprint_count?: number;
	started?: boolean; transferring?: boolean; replaced?: boolean;
}
/** `shared`: made by another teacher, but used in a class of this group. */
export type GroupPackage = TeacherPackage & { classNames: string; shared?: boolean };
export interface Group {
	key: string;
	scope: Scope;
	classes: Assignment[];
	packages: GroupPackage[];
}

export function currentTerm(date = new Date()) {
	const first = date.getMonth() >= 6;
	const start = date.getFullYear() - (first ? 0 : 1);
	return { academic_year: start + '/' + (start + 1), semester: first ? 1 : 2 };
}

export function validYear(value: string) {
	return /^\d{4}\/\d{4}$/.test(value) && Number(value.slice(0,4)) >= 1900 && Number(value.slice(0,4)) + 1 === Number(value.slice(5));
}

export function termLabel(scope: Scope) {
	return (scope.semester === 1 ? 'Ganjil' : 'Genap') + ' · ' + scope.academic_year;
}

function key(s: Scope) {
	return JSON.stringify([s.teacher_id, s.subject_id, s.academic_year, s.semester]);
}

function sameCourse(a: Scope, b: Scope) {
	return a.subject_id === b.subject_id && a.academic_year === b.academic_year && a.semester === b.semester;
}

function classNames(classes: { class_name: string }[]) {
	return classes.map(c => c.class_name).join(', ');
}

export function buildGroups(assignments: Assignment[], packages: TeacherPackage[]): Group[] {
	const groups = new Map<string,Group>();
	for (const item of assignments) {
		const id = key(item);
		if (!groups.has(id)) groups.set(id, { key: id, scope: item, classes: [], packages: [] });
		groups.get(id)!.classes.push(item);
	}
	for (const group of groups.values()) {
		group.classes.sort((a,b) => a.class_name.localeCompare(b.class_name, 'id', { numeric: true }));
	}
	for (const pkg of packages) {
		const everyone = classNames(pkg.classes ?? []);
		const linked = new Set(pkg.assignment_ids);
		const group = groups.get(key(pkg));
		const classes = group?.classes.filter(c => linked.has(c.id)) ?? [];
		if (group && classes.length) group.packages.push({ ...pkg, classNames: everyone || classNames(classes) });
		const covered = new Set((pkg.classes ?? []).map(c => c.class_id));
		for (const other of groups.values()) {
			if (other === group || !sameCourse(other.scope, pkg) || other.scope.teacher_id === pkg.teacher_id) continue;
			if (other.classes.some(c => covered.has(c.class_id))) other.packages.push({ ...pkg, classNames: everyone, shared: true });
		}
	}
	return [...groups.values()].sort(({scope:a},{scope:b}) =>
		b.academic_year.localeCompare(a.academic_year) || b.semester - a.semester ||
		a.teacher_name.localeCompare(b.teacher_name, 'id') || a.subject_name.localeCompare(b.subject_name, 'id'));
}

export interface ClassChoice extends Assignment { own: boolean }

/** Classes one soal may cover: the teacher's own, then colleagues' in the same grade. */
export function classChoices(group: Group, team: Assignment[]): ClassChoice[] {
	const own = group.classes.map(c => ({ ...c, own: true }));
	const taken = new Set(own.map(c => c.class_id));
	const grades = new Set(own.map(c => c.grade).filter(Boolean));
	const others = team.filter(c => sameCourse(c, group.scope) && c.teacher_id !== group.scope.teacher_id
		&& c.grade && grades.has(c.grade) && !taken.has(c.class_id));
	// A class shared by two colleagues still gets one soal.
	const unique = [...new Map(others.map(c => [c.class_id, c])).values()];
	return [...own, ...unique.map(c => ({ ...c, own: false }))];
}

/** Where a teacher can use a copy: every semester they teach the subject, the latest first. */
export function copyTargets(groups: Group[], group: Group): Group[] {
	return groups.filter(g => g.scope.subject_id === group.scope.subject_id && g.scope.teacher_id === group.scope.teacher_id);
}

/** A name for a copy that is not taken yet. */
export function copyName(name: string, taken: string[]): string {
	const used = new Set(taken.map(n => n.toLowerCase()));
	const base = name.replace(/ \(salinan(?: \d+)?\)$/, '');
	for (let n = 1; ; n++) {
		const next = `${base} (salinan${n > 1 ? ' ' + n : ''})`;
		if (!used.has(next.toLowerCase())) return next;
	}
}

/** All classes when they share one known grade. Several grades need a choice. */
export function initialClasses(choices: ClassChoice[]): number[] {
	const [first] = choices;
	return first && (choices.length === 1 || (first.grade && choices.every(c => c.grade === first.grade))) ? choices.map(c => c.id) : [];
}

/** A colleague's class only fits with classes of its own grade. */
export function mixesGrades(chosen: ClassChoice[]): boolean {
	return chosen.some(c => !c.own) && new Set(chosen.map(c => c.grade)).size > 1;
}

/** Soal that already covers one of the chosen classes. */
export function coveringPackages(packages: TeacherPackage[], scope: Scope, chosen: ClassChoice[]) {
	const ids = new Set(chosen.map(c => c.class_id));
	return packages.filter(p => sameCourse(p, scope)).flatMap(p => {
		const classes = (p.classes ?? []).filter(c => ids.has(c.class_id));
		return classes.length ? [{ pkg: p, classNames: classNames(classes) }] : [];
	});
}

/** Reminder for unfinished kisi-kisi. Empty when complete or when questions are unreadable. */
export function blueprintReminder(count: number | undefined, total: number | undefined): string {
	if (!total || count === undefined || count >= total) return '';
	return count ? `Kisi-kisi terisi ${count} dari ${total} soal` : 'Kisi-kisi belum diisi';
}

export function questionReadiness(questionCount: number, linkedCount: number) {
	if (questionCount <= 0) return 'unavailable';
	return linkedCount > 0 ? 'mapped' : 'readable';
}

// Keep unassigned packages out of teacher groups, but not out of admin review.
export function detachedTeachingPackages(groups: Group[], packages: TeacherPackage[]) {
	const attached = new Set(groups.flatMap(g => g.packages.map(p => p.id)));
	return packages.filter(p => !attached.has(p.id));
}

export async function reconcileTeachingUpload<T>(retry: boolean, check: () => Promise<T | null>, send: () => Promise<T>, sameFile = true): Promise<T> {
	if (retry) {
		const previous = await check();
		if (previous && sameFile) return previous;
	}
	return send();
}
