export interface TeachingOption {
	class_id: number; class_name: string;
	subject_id: number; subject_name: string;
}
interface Scope {
	teacher_id: number; teacher_name: string;
	subject_id: number; subject_name: string;
	academic_year: string; semester: number;
}
export interface Assignment extends TeachingOption, Scope { id: number }
export interface TeacherPackage extends Scope {
	id: number; nama: string; assignment_ids: number[];
	blueprint_locked: boolean; created_at: string; original_class_names?: string[];
	check_errors?: number | null; check_warnings?: number | null;
}
export interface Group {
	key: string;
	scope: Scope;
	classes: Assignment[];
	packages: (TeacherPackage & { classNames: string })[];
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
		const group = groups.get(key(pkg));
		if (!group) continue;
		const linked = new Set(pkg.assignment_ids);
		const classes = group.classes.filter(c => linked.has(c.id));
		if (classes.length) group.packages.push({ ...pkg, classNames: classes.map(c => c.class_name).join(', ') });
	}
	return [...groups.values()].sort(({scope:a},{scope:b}) =>
		b.academic_year.localeCompare(a.academic_year) || b.semester - a.semester ||
		a.teacher_name.localeCompare(b.teacher_name, 'id') || a.subject_name.localeCompare(b.subject_name, 'id'));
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
