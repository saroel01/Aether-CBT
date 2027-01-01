import assert from 'node:assert/strict';
import test from 'node:test';
import { createStepLine, type StepReply } from '../src/lib/exam/steps.ts';

const line = (answers: { status: number; data?: StepReply }[], log: string[]) => createStepLine({
	next: 4, wait: async ms => { log.push('wait ' + ms); },
	post: async (n, event) => { log.push(`${n} ${event.action}`); const a = answers.shift(); if (!a) throw new Error('offline'); return a; },
	failing: v => log.push('failing ' + v), refused: () => log.push('refused'), behind: () => log.push('behind')
});

test('a step that got no answer is sent again under the same number', async () => {
	const log: string[] = [], l = line([{ status: 502 }, { status: 200, data: { next: 5, reply: 1 } }, { status: 200, data: { next: 9, reply: 2 } }], log);
	assert.equal((await l.step({ action: 'next' })).reply, 1);
	assert.equal((await l.step({ action: 'continue' })).reply, 2);
	assert.deepEqual(log, ['4 next', 'failing true', 'wait 800', '4 next', 'failing false', '5 continue', 'failing false']);
});
test('a lock waits, an unreadable step fails', async () => {
	const log: string[] = [], l = line([{ status: 403 }, { status: 400 }], log);
	await assert.rejects(l.step({ action: 'next' }));
	assert.deepEqual(log, ['4 next', 'refused', 'wait 3000', '4 next']);
});
test('a page that is behind, or whose attempt moved, never goes on', async () => {
	for (const [answer, told] of [[{ status: 200, data: { next: 7, stale: true, reply: 0 } }, 'behind'], [{ status: 409 }, 'refused']] as const) {
		const log: string[] = [], l = line([answer], log);
		const done = await Promise.race([l.step({ action: 'next' }).then(() => 'went on'), new Promise(r => setTimeout(() => r('held'), 20))]);
		assert.equal(done, 'held');
		assert.equal(log.at(-1), told);
		await Promise.race([l.step({ action: 'next' }), Promise.resolve()]);
		assert.equal(log.filter(x => x === '4 next').length, 1);
	}
});
