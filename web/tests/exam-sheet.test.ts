import { test } from 'node:test';
import assert from 'node:assert/strict';
import { contents, cropped, filesOf, isNumber, isTaken, isUsed, layout, mark, optionHtml, optionMark, pick, pickedText, plain, numbering, progress, put, readable, takeOut, takesSeveral, withFiles, wordCount, type Question } from '../src/lib/exam/sheet.ts';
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

test('statements, smallest numbers of picks and units decide when an answer is complete', () => {
	const table: Question = { type: 'table', html: '', options: [{ html: 'Benar' }, { html: 'Salah' }], targets: two };
	const a = put(table, put(table, undefined, 0, 1), 1, 1);
	assert.deepEqual(a.slots, [1, 1, -1]);
	assert.deepEqual([progress(table, a), progress(table, put(table, a, 2, 0))], ['part', 'done']);
	const many: Question = { type: 'multiple', html: '', options: two, min: 2 };
	assert.deepEqual([progress(many, { picks: [0] }), progress(many, { picks: [0, 1] })], ['part', 'done']);
	const number: Question = { type: 'number', html: '', unit: true };
	assert.deepEqual([progress(number, { text: '3' }), progress(number, { text: '3', unit: 'km' })], ['part', 'done']);
});

test('an option that may be reused stays available, a full target keeps what it has', () => {
	const again = { ...match, reuse: true };
	const a = put(again, put(again, undefined, 0, 1), 1, 1);
	assert.deepEqual([a.slots, isUsed(again, a, 1)], [[1, 1, -1], false]);
	const pair: Question = { ...place, targets: [{ limit: 2 }, { limit: 1 }] };
	let b = put(pair, put(pair, undefined, 0, 0), 0, 1);
	assert.equal(isTaken(pair, b, 0), true);
	assert.deepEqual(put(pair, b, 0, 2).slots, [0, 0, -1]);
	b = put(pair, put(pair, b, 1, 2), 1, 0);
	assert.deepEqual(b.slots, [1, 0, -1]);
});

test('gaps inside a table count, and every file of a question is known beforehand', () => {
	const q: Question = { type: 'blanks', html: '<p><img data-file="4" alt="Peta"></p>', media: [{ kind: 'image', file: 1 }],
		text: [[{ gap: 0 }, { table: [[{ parts: [{ gap: 1 }] }, { parts: [{ html: '<img data-file="7">' }] }]] }]] };
	assert.equal(progress(q, { texts: ['a', ''] }), 'part');
	assert.deepEqual(filesOf(q, { html: '', media: [{ kind: 'audio', file: 9 }] }).sort(), [1, 4, 7, 9]);
});

test('a turned and cropped picture takes the room of what is seen', () => {
	assert.equal(cropped({ kind: 'image', file: 0, width: 100, height: 50 }), undefined);
	assert.deepEqual(cropped({ kind: 'image', file: 0, width: 100, height: 50, crop: [0.1, 0, 0.5, 1], turn: 90 }),
		{ width: 50, height: 50, move: 'translate(50 0) rotate(90)', x: -10, y: -0 });
});

test('formulas and pictures have words in lists, essays say how long they should be', () => {
	assert.equal(plain('Hitung <math aria-label="x kuadrat"><mi>x</mi></math> dari <img data-file="1" alt="grafik">'), 'Hitung x kuadrat dari grafik');
	assert.equal(wordCount('satu dua', { type: 'essay', html: '', min_words: 5 }), '2 kata, diminta paling sedikit 5 kata');
});

test('an answer that the server cannot count is not complete', () => {
	assert.deepEqual(['12,5', '-3', '1.000,5', '1,000.5', '−2'].map(isNumber), [true, true, true, true, true]);
	assert.deepEqual(['-', '12,', 'lima', '1e5', '1.2.3'].map(isNumber), [false, false, false, false, false]);
	assert.equal(progress({ type: 'number', html: '' }, { text: '-' }), 'part');
	const all: Question = { ...place, every: true };
	assert.deepEqual([progress(all, { slots: [0, 1, -1] }), progress(all, { slots: [1, 1, 1] })], ['part', 'done']);
	const three: Question = { type: 'hotspot', html: '', min: 3, limit: 3 };
	assert.deepEqual([progress(three, { points: [[0, 0]] }), progress(three, { points: [[0, 0], [1, 1], [0, 1]] })], ['part', 'done']);
});

test('pages to read have no number', () => {
	assert.deepEqual(numbering([{ type: 'info', html: '' }, match, { type: 'info', html: '' }, place]).map(x => x.mark), ['i', '1', 'i', '2']);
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
	// Practice brings along what the server does not have yet, also through a stored copy.
	const last = answersBody(scope, '001', [], { held: { action: 'save', id: 'q1' } });
	assert.deepEqual(JSON.parse(last).held, { action: 'save', id: 'q1' });
	assert.equal(normalizeSubmissionPayload(last, { tenantId: 1, pesertaId: 2, pesertaNoId: '001', sessionId: 3, attemptToken: 'token-a' }), last);
});
