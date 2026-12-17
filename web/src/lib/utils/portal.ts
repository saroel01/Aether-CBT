import type { UserRole } from '#lib/types/api.js';

export const portalPaths = {
	student: '/student/login',
	teacher: '/teacher/login',
	admin: '/admin'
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
