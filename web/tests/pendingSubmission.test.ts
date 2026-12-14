import { describe, it } from 'node:test';
import assert from 'node:assert/strict';
import {
	LEGACY_PENDING_SUBMISSION_KEY,
	clearPendingSubmission,
	loadPendingSubmission,
	parseWebhookResponseMeta,
	isSupersededExamLease,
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

	it('only confirms protocol v2 receipts with matching response status and payload hash', () => {
		const hash = 'a'.repeat(64);
		const h = (map: Record<string, string> = {}) => ({
			get: (k: string) => map[k] ?? null
		});
		const response = (state: string) => JSON.stringify({
			status: 'success',
			data: { receipt_id: 'rcpt-test', submission_status: state, payload_sha256: hash }
		});
		for (const [status, state, normalized] of [
			[200, 'accepted', 'accepted'],
			[200, 'grading', 'accepted'],
			[200, 'graded', 'graded'],
			[200, 'approved', 'graded'],
			[202, 'pending_review', 'pending_review']
		] as const) {
			const meta = parseWebhookResponseMeta(status, h(), response(state));
			assert.equal(meta.submissionStatus, normalized);
			assert.equal(meta.receiptId, 'rcpt-test');
			assert.equal(meta.payloadHash, hash);
		}
		for (const [status, headers, body] of [
			[200, h(), '<html>Service maintenance</html>'],
			[200, h(), '{'],
			[200, h({ 'X-Aether-Receipt-Id': 'rcpt-test', 'X-Aether-Submission-Status': 'accepted', 'X-Aether-Payload-Hash': hash }), '{'],
			[200, h(), JSON.stringify({status:'success', data:{receipt_id:'rcpt-test', submission_status:'accepted'}})],
			[200, h({ 'X-Aether-Receipt-Id': 'different' }), response('accepted')],
			[503, h(), response('accepted')],
			[202, h(), response('accepted')],
			[200, h(), response('pending_review')],
			[202, h(), 'accepted for processing']
		] as const) {
			assert.equal(parseWebhookResponseMeta(status, headers, body).submissionStatus, undefined);
		}
		assert.equal(parseWebhookResponseMeta(
			409, h({'Content-Type':'text/plain; charset=utf-8'}), 'final submission already recorded; overwrite rejected'
		).decline, 'rejected_permanent');
		assert.equal(shouldClearPendingOnExit('accepted'), true);
		assert.equal(shouldClearPendingOnExit('graded'), true);
		assert.equal(shouldClearPendingOnExit('pending_review'), false);
		assert.equal(shouldClearPendingOnExit('local_only'), false);
		assert.equal(shouldClearPendingOnExit('rejected_permanent'), false);
	});
	it('does not mistake proxy error pages or malformed JSON for a real lock or rejection', () => {
		const read = (status: number, contentType: string, body: string) =>
			parseWebhookResponseMeta(status, {get: (key) => key === 'Content-Type' ? contentType : null}, body);
		for (const row of [
			[403, 'text/html', '<title>Access locked</title>'],
			[409, 'text/html', '<p>grace period exceeded</p>'],
			[400, 'text/html', '<h1>Invalid or missing score (sp)</h1>'],
			[409, 'application/json', '{"message":"grace period exceeded"'],
			[403, 'application/json', '{"message":"session is locked"}'],
			[403, 'text/plain', 'Upstream is locked during maintenance'],
			[403, 'text/html', 'session is locked'],
			[503, 'text/plain', 'grace period exceeded']
		] as const) {
			const meta = read(...row);
			assert.equal(meta.decline, undefined);
			assert.equal(meta.submissionStatus, undefined);
		}
		assert.equal(read(403, 'text/plain', 'session is locked').decline, 'locked');
		assert.equal(read(409, 'text/plain', 'grace period exceeded').decline, 'rejected_permanent');
		assert.equal(read(403, 'text/plain', 'attempt token superseded or reset').decline, 'rejected_permanent');
		assert.equal(read(400, 'text/plain', 'Invalid iSpring detailed results XML').decline, 'rejected_permanent');
	});

	it('closes the exam view only for an explicit superseded lease response', () => {
		const reason = 'Sesi perangkat ini telah dipindahkan ke perangkat lain atau ditutup';
		const apiError = (message: string, status: number) => Object.assign(new Error(message), { status });
		assert.equal(isSupersededExamLease(apiError(reason,409)), true);
		assert.equal(isSupersededExamLease(apiError(reason+' oleh pengawas',409)), true);
		assert.equal(isSupersededExamLease(apiError('<html>'+reason+'</html>',409)), false);
		assert.equal(isSupersededExamLease(apiError('Data bertabrakan dengan catatan yang sudah ada.',409)), false);
		assert.equal(isSupersededExamLease(apiError(reason,503)), false);
	});

});
