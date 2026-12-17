import { test } from 'node:test';
import assert from 'node:assert/strict';
import * as teaching from '../src/lib/utils/teaching.ts';

test('losing the response at 100 percent reconciles before sending another ZIP', async () => {
	const reconcile = Reflect.get(teaching, 'reconcileTeachingUpload');
	assert.equal(typeof reconcile, 'function');
	const tracked = {id: 48, nama: 'Ujian A'};
	let committed: typeof tracked | null = null;
	let requests = 0;
	async function send() {
		requests++;
		committed = tracked; // all bytes reached the server; response did not reach browser
		throw new Error('lost response');
	}
	await assert.rejects(reconcile(false, async () => committed, send), /lost response/);
	const result = await reconcile(true, async () => committed, send);
	assert.deepEqual(result, tracked);
	assert.equal(requests, 1);
});

test('a failed status check does not cause a second submission', async () => {
	const reconcile = Reflect.get(teaching, 'reconcileTeachingUpload');
	assert.equal(typeof reconcile, 'function');
	await assert.rejects(reconcile(true, async () => { throw new Error('offline'); }, async () => assert.fail('resent before status check')), /offline/);
});

test('retry reuses a prepared result only when the selected ZIP is the same File object', async () => {
	const reconcile = Reflect.get(teaching, 'reconcileTeachingUpload');
	const checked = {id: 48, nama: 'Existing'};
	const verified = {id: 49, nama: 'Verified by server'};
	assert.deepEqual(await reconcile(true, async () => checked, async () => verified, false), verified);
	assert.deepEqual(await reconcile(true, async () => null, async () => verified, true), verified);
});
