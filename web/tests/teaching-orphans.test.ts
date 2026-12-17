import { test } from 'node:test';
import assert from 'node:assert/strict';
import * as teaching from '../src/lib/utils/teaching.ts';

test('review list retains package origin after all original assignments are revoked or recreated', () => {
	const orphans = Reflect.get(teaching, 'detachedTeachingPackages');
	assert.equal(typeof orphans, 'function', 'An admin requires a list separate from active teaching groups');
	const original = { id: 11, teacher_id: 7, teacher_name: 'Guru A', class_id: 5, class_name: 'XI-1', subject_id: 1, subject_name: 'Kimia', academic_year: '2026/2027', semester: 1 };
	const pkg = { ...original, id: 20, assignment_ids: [11], original_class_names: ['XI-1'], nama: 'Paket A', created_at: '', blueprint_locked: false };
	assert.deepEqual(orphans(teaching.buildGroups([original], [pkg]), [pkg]), []);
	assert.deepEqual(orphans(teaching.buildGroups([], [pkg]), [pkg]), [pkg]);
	assert.deepEqual(orphans(teaching.buildGroups([{ ...original, id: 12 }], [pkg]), [pkg]), [pkg]);
});
