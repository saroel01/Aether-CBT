import { describe, it } from 'node:test';
import assert from 'node:assert/strict';
import {
	LEGACY_PENDING_SUBMISSION_KEY,
	clearPendingSubmission,
	loadPendingSubmission,
	parseWebhookResponseMeta,
	savePendingSubmission,
	shouldAutoRetry,
	shouldClearPendingOnExit,
	updatePendingSubmissionState,
	type StorageLike,
	type SubmissionScope
} from '../src/lib/exam/pendingSubmission.ts';

class MemoryStorage implements StorageLike {
	data = new Map<string, string>();
	throwOnSet = false;

	getItem(key: string): string | null {
		return this.data.get(key) ?? null;
	}
	setItem(key: string, value: string): void {
		if (this.throwOnSet) {
			throw new Error('QuotaExceededError');
		}
		this.data.set(key, value);
	}
	removeItem(key: string): void {
		this.data.delete(key);
	}
}

const scopeA: SubmissionScope = {
	tenantId: 1,
	pesertaId: 101,
	pesertaNoId: '2026001',
	sessionId: 10,
	attemptToken: 'tok-student-a-1'
};

const scopeB: SubmissionScope = {
	tenantId: 1,
	pesertaId: 102,
	pesertaNoId: '2026002',
	sessionId: 10,
	attemptToken: 'tok-student-b-1'
};

describe('P0-A pending submission local durability and isolation', () => {
	it('retains local payload after 409 grace rejection and recovers it on reload without auto-retrying', () => {
		const storage = new MemoryStorage();
		const payload = 'sp=80&tp=100&dr=%3CquizReport%2F%3E';

		const saved = savePendingSubmission(storage, scopeA, payload, { state: 'local_only', now: 1000 });
		assert.equal(saved.ok, true);
		assert.equal(shouldAutoRetry(saved.record.state), true);

		// Simulate 409 grace period exceeded: stop retry, keep payload intact on device.
		const rejected = updatePendingSubmissionState(storage, scopeA, saved.record.body, {
			state: 'rejected_permanent',
			lastHttpStatus: 409,
			lastError: 'grace period exceeded',
			now: 2000
		});
		assert.equal(rejected.ok, true);
		assert.equal(shouldAutoRetry(rejected.record.state), false);
		assert.equal(shouldClearPendingOnExit(rejected.record.state), false);

		// Simulate page reload: payload must still be recoverable and NOT treated as accepted/graded.
		const restored = loadPendingSubmission(storage, scopeA);
		assert.ok(restored.record);
		assert.equal(restored.record.state, 'rejected_permanent');
		assert.equal(restored.record.lastHttpStatus, 409);
		assert.match(restored.record.body, /attempt_token=tok-student-a-1/);
		assert.match(restored.record.body, /dr=%3CquizReport%2F%3E/);
	});

	it('surfaces storage write failure instead of falsely claiming answers are safely stored', () => {
		const storage = new MemoryStorage();
		storage.throwOnSet = true;

		const res = savePendingSubmission(storage, scopeA, 'sp=10&tp=10&dr=%3CquizReport%2F%3E');
		assert.equal(res.ok, false);
		assert.match(res.error ?? '', /QuotaExceededError/);
	});

	it('isolates pending payloads across students, sessions, tenants, and attempts', () => {
		const storage = new MemoryStorage();
		savePendingSubmission(storage, scopeA, 'sp=70&tp=100&dr=A');

		// Different student on same device
		assert.equal(loadPendingSubmission(storage, scopeB).record, null);
		// Same student, different session
		assert.equal(loadPendingSubmission(storage, { ...scopeA, sessionId: 11 }).record, null);
		// Same student & session, different attemptToken
		assert.equal(loadPendingSubmission(storage, { ...scopeA, attemptToken: 'tok-other' }).record, null);
		// Different tenant
		assert.equal(loadPendingSubmission(storage, { ...scopeA, tenantId: 2 }).record, null);

		// Legacy v2 key belonging to student B must NOT be loaded by student A
		storage.setItem(
			LEGACY_PENDING_SUBMISSION_KEY,
			JSON.stringify({
				body: 'sid=2026002&attempt_token=tok-student-b-1&sp=50&tp=100&dr=B',
				attempt_token: 'tok-student-b-1',
				saved_at: 1234
			})
		);
		const loadedA = loadPendingSubmission(storage, scopeA);
		assert.ok(loadedA.record);
		assert.match(loadedA.record.body, /dr=A/);

		// Clearing A does not wipe B's legacy key; B migrates safely only for B
		clearPendingSubmission(storage, scopeA);
		const loadedB = loadPendingSubmission(storage, scopeB);
		assert.ok(loadedB.record);
		assert.equal(loadedB.migratedFromLegacy, true);
		assert.match(loadedB.record.body, /dr=B/);
	});

	it('distinguishes 200 accepted, 202 pending_review, graded, and 409 rejected_permanent', () => {
		const h = (map: Record<string, string>) => ({
			get: (k: string) => map[k] ?? null
		});

		const m202 = parseWebhookResponseMeta(
			202,
			h({ 'X-Aether-Receipt-Id': 'rcpt-202', 'X-Aether-Submission-Status': 'pending_review' }),
			JSON.stringify({ status: 'success', data: { receipt_id: 'rcpt-202', submission_status: 'pending_review' } })
		);
		assert.equal(m202.submissionStatus, 'pending_review');
		assert.equal(m202.receiptId, 'rcpt-202');
		assert.equal(shouldClearPendingOnExit(m202.submissionStatus ?? 'local_only'), false);

		const m200 = parseWebhookResponseMeta(
			200,
			h({ 'X-Aether-Receipt-Id': 'rcpt-200', 'X-Aether-Submission-Status': 'accepted' }),
			'Result received successfully'
		);
		assert.equal(m200.submissionStatus, 'accepted');
		assert.equal(m200.receiptId, 'rcpt-200');
		assert.equal(shouldClearPendingOnExit(m200.submissionStatus ?? 'local_only'), true);

		assert.equal(shouldClearPendingOnExit('graded'), true);
		assert.equal(shouldClearPendingOnExit('local_only'), false);
		assert.equal(shouldClearPendingOnExit('rejected_permanent'), false);
	});
});
