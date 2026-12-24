import assert from 'node:assert/strict';
import { test } from 'node:test';
import { asShown, irtNote, reviewNote, scoreReasons, verdict, type ReviewQuestion, type StudentPart } from '../src/lib/utils/studentResults.ts';

const part = (more: Partial<StudentPart> = {}): StudentPart => ({
	session_id: 1, subject: 'Kimia', start_at: '', taken: true, score: 80, irt: 560, irt_state: 'ready', questions: 45,
	right: 30, partial: 0, wrong: 15, empty: 0, essays: 0, varied: false, review: 'open', ...more
});
const tryout = (...parts: StudentPart[]) => ({ id: 1, name: 'Tryout', start_at: '', end_at: '', parts });
const question = (more: Partial<ReviewQuestion>): ReviewQuestion => ({ type: 'text', html: '', outcome: 'wrong', awarded: 0, max: 5, answer: {}, ...more });

test('only reasons that hold for the student are given', () => {
	assert.equal(scoreReasons(tryout(part({ irt: undefined }))).length, 0);
	assert.equal(scoreReasons(tryout(part())).length, 2);
	const all = scoreReasons(tryout(part({ partial: 2, varied: true }), part({ essays: 1 })));
	assert.equal(all.length, 5);
	assert.match(all.join(' '), /tidak Anda dapat tidak dihitung salah/);
});

test('a missing IRT score is explained', () => {
	assert.equal(irtNote(part()), '');
	assert.equal(irtNote(part({ irt: undefined, taken: false })), '');
	assert.match(irtNote(part({ irt: undefined, irt_state: 'few_participants' })), /kurang dari 30/);
});

test('a closed review says why', () => {
	assert.equal(reviewNote(part()), '');
	assert.match(reviewNote(part({ review: 'busy' })), /ujian lain/);
});

test('own answers read like a key', () => {
	assert.deepEqual(asShown(question({}), {}).accepted, [['–']]);
	assert.deepEqual(asShown(question({ type: 'blanks' }), { texts: ['air', ''] }).accepted, [['air'], ['–']]);
	assert.equal(asShown(question({ type: 'number' }), { text: '12' }).rule, '12');
	assert.deepEqual(asShown(question({ type: 'match' }), { slots: [1, 0] }), { slots: [1, 0] });
});

test('the verdict of a withdrawn question or a waiting essay', () => {
	assert.equal(verdict(question({ bonus: true, outcome: 'right' })), 'Nilai penuh untuk semua');
	assert.equal(verdict(question({ type: 'essay', outcome: 'essay', pending: true })), 'Menunggu koreksi guru');
	assert.equal(verdict(question({})), 'Salah');
});
