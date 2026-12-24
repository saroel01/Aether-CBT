import { it } from 'node:test';
import assert from 'node:assert/strict';
import { portalPaths, isValidRole, supervisionRedirect } from '../src/lib/utils/portal.ts';

it('offers three login portals, one of them for all teacher duties, and a door to tryout results', () => {
	assert.deepEqual(portalPaths, { student: '/student/login', teacher: '/teacher/login', admin: '/admin', results: '/student/results' });
	for (const role of ['teacher', 'admin', 'superadmin', 'student']) assert.ok(isValidRole(role));
	for (const role of ['supervisor', 'results', '', null, undefined, 'unknown']) assert.equal(isValidRole(role), false);
});

it('requires both the teacher account and an assigned room for monitoring and documents', () => {
	for (const role of [null, 'student', 'admin', 'superadmin'] as const) {
		assert.equal(supervisionRedirect(true, role, 1), '/teacher/login');
	}
	assert.equal(supervisionRedirect(false, 'teacher', 1), '/teacher/login');
	for (const id of [0, -1, 1.5, NaN, Infinity]) {
		assert.equal(supervisionRedirect(true, 'teacher', id), '/teacher');
	}
	assert.equal(supervisionRedirect(true, 'teacher', 22), null);
});
