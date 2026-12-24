import type { UserRole } from '#lib/types/api.js';

export const portalPaths = {
	student: '/student/login',
	teacher: '/teacher/login',
	admin: '/admin',
	results: '/student/results'
} as const;

export type LoginPortalRole = keyof typeof portalPaths;

export function isValidRole(value: unknown): value is UserRole {
	return value === 'superadmin' || value === 'admin' || value === 'teacher' || value === 'student';
}

// The server verifies the assignment. A missing selection must return to the
// teacher's own schedule, never open a generic room.
export function supervisionRedirect(authenticated: boolean, role: UserRole | null, staffingId: number) {
	if (!authenticated || role !== 'teacher') return portalPaths.teacher;
	if (!Number.isSafeInteger(staffingId) || staffingId <= 0) return '/teacher';
	return null;
}

export function teacherReturn(value: string | null) {
	if (!value?.startsWith('/teacher?') || value.length > 512 || value.includes('#')) return null;
	const params = new URLSearchParams(value.slice('/teacher?'.length));
	const tab = params.get('tab');
	if (tab !== 'mengajar' && tab !== 'analisis') return null;
	const allowed = tab === 'analisis' ? ['tab', 'view', 'package_id', 'session_id', 'class_id'] : ['tab'];
	for (const key of params.keys()) {
		if (!allowed.includes(key) || params.getAll(key).length !== 1) return null;
	}
	const clean = new URLSearchParams({ tab });
	if (params.has('view')) {
		if (params.get('view') !== 'koreksi') return null;
		clean.set('view', 'koreksi');
	}
	for (const key of ['package_id', 'session_id', 'class_id']) {
		const id = params.get(key);
		if (id === null) continue;
		if (!/^[1-9][0-9]*$/.test(id) || !Number.isSafeInteger(Number(id))) return null;
		clean.set(key, id);
	}
	return { href: '/teacher?' + clean, packageId: Number(clean.get('package_id') ?? 0) };
}

export function teacherLoginFor(value: string) {
	const destination = teacherReturn(value);
	return destination ? portalPaths.teacher + '?' + new URLSearchParams({ kembali: destination.href }) : portalPaths.teacher;
}

export interface TeacherAnalysisFilters {
	packages: { id: number }[];
	sessions: { id: number }[];
	classes: { id: number }[];
}

export function teacherResumeWithFilters(href: string, options: TeacherAnalysisFilters, ownsUntestedPackage: boolean) {
	const target = teacherReturn(href);
	if (!target) return '/teacher?tab=mengajar';
	const p = new URLSearchParams(target.href.split('?')[1]);
	const inResults = !target.packageId || options.packages.some(o => o.id === target.packageId);
	if (!inResults && !ownsUntestedPackage) return '/teacher?tab=mengajar';
	for (const [key, choices] of [['session_id', options.sessions], ['class_id', options.classes]] as const) {
		if (!p.has(key)) continue;
		if (!inResults || !choices.some(c => c.id === Number(p.get(key)))) {
			if (p.get('view') === 'koreksi') return '/teacher?tab=mengajar';
			p.delete(key);
		}
	}
	return '/teacher?' + p;
}
