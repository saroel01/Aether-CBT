import assert from 'node:assert/strict';
import { test } from 'node:test';
import { buildGroups, type Assignment, type TeacherPackage } from '../src/lib/utils/teaching.ts';
import { quizChoices, quizEnd, readKkm, readMinutes, scoreNote, type QuizScore } from '../src/lib/utils/quiz.ts';

const term = { subject_id: 3, subject_name: 'Kimia', academic_year: '2026/2027', semester: 1 };
const job = (id: number, class_id: number, class_name: string): Assignment =>
	({ ...term, id, class_id, class_name, grade: 'XII', teacher_id: 1, teacher_name: 'Bu A' });
const pkg = (id: number, classes: number[], more: Partial<TeacherPackage> = {}): TeacherPackage => ({
	...term, id, nama: 'Soal ' + id, teacher_id: 1, teacher_name: 'Bu A', assignment_ids: classes, blueprint_locked: false, created_at: '',
	classes: classes.map((c) => ({ class_id: c, class_name: 'XII ' + c, grade: 'XII', teacher_id: c < 3 ? 1 : 2, teacher_name: '' })), ...more
});

test('a teacher holds a quiz only for own classes with usable questions', () => {
	const groups = buildGroups([job(1, 1, 'XII 1'), job(2, 2, 'XII 2')], [
		pkg(10, [1, 3]),
		pkg(11, [1, 2], { replaced: true }),
		pkg(12, [2, 3], { teacher_id: 2 })
	]);
	assert.deepEqual(quizChoices(groups).map((c) => [c.id, c.classes.map((x) => x.id), c.shared]), [
		[10, [1], ['XII 3']],
		[12, [2], ['XII 3']]
	]);
});

test('minutes and the passing grade are read the way teachers write them', () => {
	assert.deepEqual(['40', '4', '301', '', '4o'].map(readMinutes), [40, null, null, null, null]);
	assert.deepEqual(['75', '72,5', '101', ''].map(readKkm), [75, 72.5, null, null]);
});

test('the quiz closes ten minutes after the working time', () => {
	const now = Date.parse('2026-12-24T01:00:00Z');
	assert.equal(quizEnd(now, 40)?.toISOString(), '2026-12-24T01:50:00.000Z');
	assert.equal(quizEnd(now, null), null);
	assert.equal(quizEnd(NaN, 40), null);
});

test('the note of a student tells what is still open', () => {
	const row: QuizScore = { id: 1, number: '001', name: 'A', class_id: 1, class: 'XII 1', state: 'scored', original: 60, final: 75, passed: true, remedial: 90 };
	assert.equal(scoreNote(row), 'Tuntas, sudah remedial');
	assert.equal(scoreNote({ ...row, remedial: undefined, passed: false, remedial_state: 'scheduled' }), 'Belum tuntas, menunggu remedial');
	assert.equal(scoreNote({ ...row, state: 'essay' }), 'Esai belum dikoreksi');
});
