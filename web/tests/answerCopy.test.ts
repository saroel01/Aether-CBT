import { test } from 'node:test';
import assert from 'node:assert/strict';
import { createAnswerCopy, copyOutcome, newestAnswers, readServerCopy, type CopyResult } from '../src/lib/exam/answerCopy.ts';

/** A clock that only moves when a test says so. */
function clock() {
	let now = 0, next = 1;
	const jobs = new Map<number, { at: number; run: () => void }>();
	return {
		later: (run: () => void, ms: number): number => { jobs.set(next, { at: now + ms, run }); return next++; },
		cancel: (id: number): void => { jobs.delete(id); },
		pending: () => jobs.size,
		async pass(ms: number): Promise<void> {
			const end = now + ms;
			for (;;) {
				const due = [...jobs].filter(([, j]) => j.at <= end).sort((a, b) => a[1].at - b[1].at)[0];
				if (!due) break;
				now = due[1].at;
				jobs.delete(due[0]);
				due[1].run();
				await settle();
			}
			now = end;
		}
	};
}
const settle = (): Promise<void> => new Promise(r => setImmediate(r));

function setup(results: CopyResult[] = []) {
	const time = clock();
	const sent: { rev: number; leaving: boolean }[] = [];
	const page = { rev: 0, failing: false, stopped: 0 };
	const copy = createAnswerCopy({
		current: () => page.rev,
		send: async (rev, leaving) => { sent.push({ rev, leaving }); return results.shift() ?? { outcome: 'saved', rev }; },
		behind: held => { page.rev = held + 1; },
		failing: v => { page.failing = v; },
		later: time.later, cancel: time.cancel, random: () => 0.5
	});
	return { time, sent, page, copy, change() { page.rev++; copy.changed(); } };
}

test('answers are sent about ten seconds after a change, all changes together', async () => {
	const s = setup();
	await s.time.pass(60_000);
	assert.deepEqual(s.sent, [], 'nothing changed, nothing sent');
	s.change(); s.change(); s.change();
	await s.time.pass(7_900);
	assert.equal(s.sent.length, 0);
	await s.time.pass(4_200);
	assert.deepEqual(s.sent, [{ rev: 3, leaving: false }]);
	await s.time.pass(60_000);
	assert.equal(s.sent.length, 1);
});

test('a change during a slow request is sent afterwards, never two at once', async () => {
	const s = setup();
	let finish: (r: CopyResult) => void = () => {};
	const sent: number[] = [];
	const slow = createAnswerCopy({
		current: () => s.page.rev, behind: () => {}, failing: () => {}, later: s.time.later, cancel: s.time.cancel, random: () => 0.5,
		send: rev => { sent.push(rev); return new Promise(r => { finish = r; }); }
	});
	s.page.rev = 1; slow.changed();
	await s.time.pass(12_000);
	s.page.rev = 2; slow.changed(); slow.flush();
	await s.time.pass(60_000);
	assert.deepEqual(sent, [1]);
	finish({ outcome: 'saved', rev: 1 });
	await settle();
	await s.time.pass(12_000);
	assert.deepEqual(sent, [1, 2]);
});

test('without a connection it keeps trying at a slower pace and says so', async () => {
	const s = setup([{ outcome: 'retry' }, { outcome: 'retry' }]);
	s.change();
	await s.time.pass(12_000);
	assert.equal(s.page.failing, true);
	await s.time.pass(200_000);
	assert.deepEqual(s.sent.map(x => x.rev), [1, 1, 1]);
	assert.equal(s.page.failing, false);
});

test('the connection is back: only a device with unsent answers sends, within a few seconds', async () => {
	const s = setup([{ outcome: 'retry' }]);
	s.copy.connected();
	await s.time.pass(5_000);
	assert.equal(s.sent.length, 0);
	s.change();
	await s.time.pass(12_000);
	s.copy.connected();
	await s.time.pass(3_000);
	assert.equal(s.sent.length, 2);
});

test('leaving the page sends at once', async () => {
	const s = setup();
	s.copy.flush();
	assert.equal(s.sent.length, 0);
	s.change();
	s.copy.flush();
	assert.deepEqual(s.sent, [{ rev: 1, leaving: true }]);
	await s.time.pass(60_000);
	assert.equal(s.sent.length, 1);
});

test('another device took over: this one never sends again', async () => {
	const s = setup([{ outcome: 'stop' }]);
	s.change();
	await s.time.pass(12_000);
	s.change(); s.copy.flush(); s.copy.connected();
	await s.time.pass(600_000);
	assert.equal(s.sent.length, 1);
	assert.equal(s.time.pending(), 0);
});

test('after the time is over it waits for the next change, for example with extra time', async () => {
	const s = setup([{ outcome: 'pause' }]);
	s.change();
	await s.time.pass(600_000);
	assert.equal(s.sent.length, 1);
	assert.equal(s.page.failing, false);
	s.change();
	await s.time.pass(12_000);
	assert.equal(s.sent.length, 2);
});

test('answers given on this page win over a second page of the same device', async () => {
	const s = setup([{ outcome: 'saved', rev: 30 }]);
	s.change();
	await s.time.pass(12_000);
	assert.equal(s.page.rev, 31);
	await s.time.pass(12_000);
	assert.deepEqual(s.sent.map(x => x.rev), [1, 31]);
	await s.time.pass(60_000);
	assert.equal(s.sent.length, 2);
});

test('what an answer of the server means', () => {
	assert.deepEqual([200, 409, 403, 400, 413, 429, 500, 502].map(copyOutcome),
		['saved', 'stop', 'pause', 'pause', 'pause', 'retry', 'retry', 'retry']);
});

test('the newest answers win, wherever they are', () => {
	const at = (epoch: number, rev: number) => ({ epoch, rev, answers: [], unsure: [], index: 0 });
	const pick = (local: ReturnType<typeof at> | null, server: ReturnType<typeof at> | null) => newestAnswers(local, server);
	assert.equal(pick(null, null), null);
	assert.deepEqual(pick(null, at(1, 4)), { from: 'server', ...at(1, 4) });
	assert.deepEqual(pick(at(1, 9), at(1, 4)), { from: 'device', ...at(1, 9) });
	assert.deepEqual(pick(at(1, 4), at(1, 4)), { from: 'device', ...at(1, 4) });
	assert.deepEqual(pick(at(1, 90), at(2, 1)), { from: 'server', ...at(2, 1) }, 'the student went on elsewhere');
	assert.deepEqual(pick(at(0, 0), null), { from: 'device', ...at(0, 0) }, 'answers from before the update');
	assert.deepEqual(pick(at(0, 0), at(1, 1)), { from: 'server', ...at(1, 1) });
});

test('a copy that does not fit the questions is not used', () => {
	const good = { epoch: 1, rev: 2, answers: [{ picks: [1] }, {}], unsure: [true], index: 1 };
	assert.deepEqual(readServerCopy(good, 2), good);
	assert.equal(readServerCopy(good, 3), null);
	assert.equal(readServerCopy(null, 2), null);
	assert.equal(readServerCopy({ ...good, answers: [null, {}] }, 2), null);
	assert.deepEqual(readServerCopy({ ...good, unsure: null, index: -4 }, 2), { ...good, unsure: [], index: 0 });
});
