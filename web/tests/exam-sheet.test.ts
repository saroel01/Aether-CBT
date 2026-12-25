import { test } from 'node:test';
import assert from 'node:assert/strict';
import { contents, isUsed, layout, mark, optionHtml, optionMark, pick, pickedText, progress, put, readable, takeOut, takesSeveral, withFiles, type Question } from '../src/lib/exam/sheet.ts';
import { answersBody, clearAnswers, dropOldAnswers, loadAnswers, loadByToken, saveAnswers } from '../src/lib/exam/savedAnswers.ts';
import { normalizeSubmissionPayload, submissionTarget } from '../src/lib/exam/pendingSubmission.ts';

const two = [{ html: 'a' }, { html: 'b' }, { html: 'c' }];
const match: Question = { type: 'match', html: '', options: two, targets: two };
const place: Question = { type: 'place', html: '', options: two, targets: [{ html: 'x' }, { html: 'y' }] };
const words: Question = { type: 'words', html: '', options: two, text: [[{ html: 'Ibu kota ' }, { gap: 0 }, { html: ' dan ' }, { gap: 1 }]] };

test('a single choice is replaced, several choices are switched and stop at the limit', () => {
	const one: Question = { type: 'single', html: '', options: two };
	assert.deepEqual(pick(one, { picks: [0] }, 2), { picks: [2] });
	const many: Question = { type: 'multiple', html: '', options: two, limit: 2 };
	assert.deepEqual(pick(many, { picks: [0] }, 2), { picks: [0, 2] });
	assert.deepEqual(pick(many, { picks: [0, 2] }, 1), { picks: [0, 2] });
	assert.deepEqual(pick(many, { picks: [0, 2] }, 0), { picks: [2] });
});

test('several choices say how many are ticked, never how many are right', () => {
	const many: Question = { type: 'multiple', html: '', options: two };
	assert.equal(pickedText(many, undefined), '0 dipilih');
	assert.equal(pickedText(many, { picks: [0, 2] }), '2 dipilih');
	const spots: Question = { type: 'hotspot', html: '' };
	assert.equal(pickedText(spots, { points: [[0.1, 0.2]] }), '1 ditandai');
	assert.deepEqual([many, spots, { ...spots, limit: 1 }, { ...many, type: 'single' as const }].map(takesSeveral), [true, true, false, false]);
});

test('an option lies in one place at a time and can be taken out again', () => {
	let a = put(match, undefined, 0, 1);
	assert.deepEqual(a.slots, [1, -1, -1]);
	a = put(match, a, 2, 1);
	assert.deepEqual(a.slots, [-1, -1, 1]);
	assert.deepEqual([isUsed(match, a, 1), isUsed(match, a, 0)], [true, false]);
	assert.deepEqual(contents(match, a, 2), [1]);
	assert.deepEqual(takeOut(match, a, 2, 1).slots, [-1, -1, -1]);
});

test('a target takes several options when they are placed', () => {
	const a = put(place, put(place, undefined, 1, 0), 1, 2);
	assert.deepEqual(a.slots, [1, -1, 1]);
	assert.deepEqual(contents(place, a, 1), [0, 2]);
	assert.equal(progress(place, a), 'part');
	assert.equal(progress(place, put(place, a, 0, 1)), 'done');
	assert.deepEqual(takeOut(place, a, 1, 0).slots, [-1, -1, 1]);
});

test('the same word may be chosen in two lists but dragged only once', () => {
	const select: Question = { type: 'select', html: '', lists: [['a', 'b'], ['a', 'b']], text: words.text };
	assert.deepEqual(put(select, { slots: [1, -1] }, 1, 1).slots, [1, 1]);
	assert.deepEqual(put(words, { slots: [1, -1] }, 1, 1).slots, [-1, 1]);
});

test('progress never calls an unfinished answer done', () => {
	assert.equal(progress(words, undefined), 'empty');
	assert.equal(progress(words, { slots: [0, -1] }), 'part');
	assert.equal(progress(words, { slots: [0, 2] }), 'done');
	assert.equal(progress({ ...words, type: 'blanks' }, { texts: ['  ', 'x'] }), 'part');
	assert.equal(progress({ type: 'text', html: '' }, { text: '  ' }), 'empty');
	assert.equal(progress({ type: 'order', html: '', options: two }, undefined), 'empty');
	assert.equal(progress({ type: 'info', html: '' }, undefined), 'done');
});

test('marks on a picture stay inside it, can be removed, and respect the limit', () => {
	const q: Question = { type: 'hotspot', html: '', limit: 2 };
	const a = mark(q, undefined, [.5, .5], 300, 200);
	assert.deepEqual(a.points, [[.5, .5]]);
	assert.deepEqual(mark(q, a, [.51, .5], 300, 200).points, []);
	assert.deepEqual(mark(q, a, [1.2, .5], 300, 200).points, [[.5, .5]]);
	assert.deepEqual(mark(q, { points: [[.1, .1], [.5, .5]] }, [.9, .9], 300, 200).points, [[.5, .5], [.9, .9]]);
});

test('wording and pictures', () => {
	assert.equal(optionHtml({ type: 'trueFalse', html: '' }, { html: '<b>True</b>' }), 'Benar');
	assert.equal(optionHtml({ type: 'single', html: '' }, { html: 'True' }), 'True');
	assert.equal(withFiles('<img data-file="3" alt="">', n => 'blob:' + n), '<img data-file="3" src="blob:3" alt="">');
	assert.equal(withFiles('<img data-file="3">', () => ''), '<img data-file="3">');
	assert.deepEqual([{ html: 'True' }, { html: 'False' }].map((_, i, all) => optionMark({ type: 'trueFalse', html: '', options: all }, i)), ['B', 'S']);
	assert.equal(optionMark({ type: 'single', html: '', options: two }, 1), 'B');
	assert.equal(readable('<p>Lihat</p><table><tr><td>1</td></tr></table>', () => ''), '<p dir="auto">Lihat</p><div class="gulir"><table><tr><td>1</td></tr></table></div>');
	assert.equal(readable('<b title="قال">قال الله</b> x', () => ''), '<b title="قال"><span class="arab" lang="ar" dir="rtl">قال الله</span></b> x');
	assert.equal(layout({ type: 'single', html: 'x', media: [{ kind: 'image', file: 0 }] }), 'split foto');
	assert.equal(layout({ type: 'single', html: 'x' }), '');
});

class Memory {
	data = new Map<string, string>();
	getItem(k: string) { return this.data.get(k) ?? null; }
	setItem(k: string, v: string) { this.data.set(k, v); }
	removeItem(k: string) { this.data.delete(k); }
}
const scope = { tenantId: 1, pesertaId: 2, sessionId: 3, attemptToken: 'token-a' };
const saved = { attemptKey: 'k', answers: [{ picks: [1] }, {}], unsure: [true, false], index: 1, epoch: 2, rev: 7 };

test('answers from before the server kept a copy are the oldest', () => {
	const storage = new Memory();
	const { epoch: _epoch, rev: _rev, ...old } = saved;
	storage.setItem('aether_answers_v1:1:2:3', JSON.stringify({ version: 1, attemptToken: 'token-a', savedAt: 1, ...old }));
	const { epoch, rev, answers } = loadAnswers(storage, scope, 'k', 2)!;
	assert.deepEqual({ epoch, rev, answers }, { epoch: 0, rev: 0, answers: saved.answers });
	saveAnswers(storage, scope, saved);
	assert.equal(loadAnswers(storage, scope, 'k', 2)?.rev, 7);
});

test('answers come back only for the same attempt and the same questions', () => {
	const storage = new Memory();
	assert.equal(saveAnswers(storage, scope, saved), true);
	assert.deepEqual(loadAnswers(storage, scope, 'k', 2)?.answers, saved.answers);
	assert.equal(loadAnswers(storage, scope, 'other', 2), null);
	assert.equal(loadAnswers(storage, scope, 'k', 3), null);
	assert.equal(loadAnswers(storage, { ...scope, pesertaId: 9 }, 'k', 2), null);
	assert.equal(loadByToken(storage, scope)?.index, 1);
	assert.equal(loadByToken(storage, { ...scope, attemptToken: 'token-b' }), null);
	assert.ok(loadAnswers(storage, { ...scope, attemptToken: 'token-b' }, 'k', 2), 'a new login keeps the answers');
	clearAnswers(storage, scope);
	assert.equal(loadAnswers(storage, scope, 'k', 2), null);
});

test('damaged or blocked storage never stops the exam', () => {
	const storage = new Memory();
	storage.setItem('aether_answers_v1:1:2:3', '{"version":1,"answers":[null]');
	assert.equal(loadAnswers(storage, scope, 'k', 2), null);
	const full = { getItem: () => { throw new Error('blocked'); }, setItem: () => { throw new Error('full'); }, removeItem: () => { throw new Error('blocked'); } };
	assert.equal(saveAnswers(full, scope, saved), false);
	assert.equal(loadAnswers(full, scope, 'k', 2), null);
	assert.doesNotThrow(() => { clearAnswers(full, scope); dropOldAnswers(null); });
});

test('answers go to the submit endpoint unchanged, older reports to the old one', () => {
	const body = answersBody(scope, '001', saved.answers);
	assert.deepEqual(JSON.parse(body), { attempt_token: 'token-a', no_id: '001', answers: [{ picks: [1] }, {}] });
	assert.notDeepEqual(submissionTarget(body), submissionTarget('sid=1&dr=x'));
	const kept = normalizeSubmissionPayload(body, { tenantId: 1, pesertaId: 2, pesertaNoId: '001', sessionId: 3, attemptToken: 'token-a' });
	assert.equal(kept, body);
});
