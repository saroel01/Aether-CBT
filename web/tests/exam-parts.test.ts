import assert from 'node:assert/strict';
import test from 'node:test';
import { closePart, isFresh, partOutcome, readPart } from '../src/lib/exam/parts.ts';

const settle = () => new Promise(done => setImmediate(done));

test('only whole facts about the parts count', () => {
	assert.deepEqual(readPart({ part: 2, from: 9, total: 15 }), { part: 2, from: 9, total: 15 });
	for (const v of [undefined, null, {}, { part: 0, from: 0, total: 3 }, { part: 1, total: 3 }]) assert.equal(readPart(v), undefined);
});

test('Part 2 is announced until something is done in it', () => {
	const part = { part: 2, from: 1, total: 3 } as const;
	assert.equal(isFresh(part, 1, [{ picks: [0] }, {}, { picks: [], text: '' }], [true]), true);
	assert.equal(isFresh(part, 2, [{}, {}, {}], []), false);
	assert.equal(isFresh(part, 1, [{}, { picks: [1] }, {}], []), false);
	assert.equal(isFresh(part, 1, [{}, {}, {}], [false, false, true]), false);
	assert.equal(isFresh({ ...part, part: 1 }, 1, [{}, {}], []), false);
	assert.equal(isFresh(undefined, 0, [], []), false);
});

test('Part 1 is sent until the server answers', async () => {
	assert.deepEqual([200, 412, 503, 429, 403, 409, 400].map(partOutcome), ['done', 'done', 'later', 'later', 'refused', 'refused', 'refused']);
	const waits: number[] = [], ends: string[] = [];
	let run: (() => void) | undefined;
	const replies = [() => Promise.reject(new Error('offline')), () => Promise.resolve(502), () => Promise.resolve(200)];
	const closing = closePart({
		send: () => replies.shift()!(), settled: o => ends.push(o),
		later: (next, ms) => { waits.push(ms); run = next; return 1; }, cancel: () => { run = undefined; }
	});
	await settle();
	run!();
	await settle();
	closing.again(); // connected again
	await settle();
	closing.again();
	await settle();
	assert.deepEqual(waits, [2000, 3000]);
	assert.deepEqual(ends, ['done']);
	assert.equal(run, undefined);
});

test('what arrives after the time is over changes nothing', async () => {
	const ends: string[] = [];
	let answer: (status: number) => void = () => {};
	const closing = closePart({ send: () => new Promise<number>(done => { answer = done; }), settled: o => ends.push(o), later: () => 1, cancel: () => {} });
	closing.stop();
	answer(200);
	await settle();
	assert.deepEqual(ends, []);
});
