import { test } from 'node:test';
import assert from 'node:assert/strict';
import * as portal from '../src/lib/utils/portal.ts';

test('teacher sign-in restores only the relevant internal page and validated selectors', () => {
	const destination = Reflect.get(portal, 'teacherReturn');
	assert.equal(typeof destination, 'function');
	assert.deepEqual(destination('/teacher?tab=mengajar'), { href: '/teacher?tab=mengajar', packageId: 0 });
	assert.deepEqual(destination('/teacher?tab=analisis&package_id=12&view=koreksi&session_id=4&class_id=8'), {
		href: '/teacher?tab=analisis&view=koreksi&package_id=12&session_id=4&class_id=8', packageId: 12
	});
	for (const invalid of [
		'//other.example/teacher?tab=mengajar',
		'https://other.example/teacher?tab=mengajar',
		'/admin?tab=analisis',
		'/teacher?tab=mengajar&tab=analisis',
		'/teacher?tab=analisis&package_id=99999999999999999999',
		'/teacher?tab=mengajar#section',
		'/teacher?tab=analisis&redirect=%2Fadmin',
	]) assert.equal(destination(invalid), null);
});

test('analysis can return for a newly assigned teacher while stale selectors are cleared', () => {
	const resolve = Reflect.get(portal, 'teacherResumeWithFilters');
	assert.equal(typeof resolve, 'function');
	const target = '/teacher?tab=analisis&package_id=12&session_id=4&class_id=8';
	const access = { packages: [{id: 12}], sessions:[{id: 9}], classes:[{id: 8}] };
	assert.equal(resolve(target, access, false), '/teacher?tab=analisis&package_id=12&class_id=8');
	assert.equal(resolve(target, { ...access, packages: [] }, false), '/teacher?tab=mengajar');
	assert.equal(resolve(target, { ...access, packages: [] }, true), '/teacher?tab=analisis&package_id=12');
});

test('editing cannot silently widen to a larger class or session after sign-in', () => {
	const resolve = Reflect.get(portal, 'teacherResumeWithFilters');
	assert.equal(resolve('/teacher?tab=analisis&view=koreksi&package_id=12&class_id=8',
		{ packages: [{id: 12}], sessions: [], classes: [] }, false), '/teacher?tab=mengajar');
});
