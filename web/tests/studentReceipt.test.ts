import test from 'node:test';
import assert from 'node:assert/strict';
import { readStudentReceipt, receiptBlocksStart } from '../src/lib/exam/studentReceipt.ts';

const sample = {receipt_id: 'receipt-1', payload_sha256: 'a'.repeat(64)};

test('status recovery distinguishes acceptance, completed grading, pending review, rejection and processing failure', () => {
	for (const [status, expected] of [
		['accepted', 'accepted'], ['grading', 'accepted'], ['approved', 'graded'],
		['graded', 'graded'], ['pending_review', 'pending_review'], ['rejected', 'rejected'],
		['failed', 'failed']
	]) {
		assert.equal(readStudentReceipt({...sample, submission_status: status})?.state, expected);
	}
});

test('an absent or unrelated receipt is never presented as confirmed', () => {
	assert.equal(readStudentReceipt({submission_status: 'not_found'}), null);
	assert.equal(readStudentReceipt({receipt_id: 'receipt-1', submission_status: 'graded'}), null);
	assert.equal(readStudentReceipt({...sample, submission_status: 'graded'}, 'receipt-other'), null);
	assert.equal(readStudentReceipt({...sample, submission_status: 'unknown'}), null);
});

test('a review decision blocks reopening the same attempt but not a new attempt granted by staff', () => {
	const receipt = (state: string, currentAttempt: boolean) => readStudentReceipt({
		...sample, submission_status: state, current_attempt: currentAttempt
	});
	for (const state of ['pending_review', 'rejected', 'failed']) {
		assert.equal(receiptBlocksStart(receipt(state, true)), true);
		assert.equal(receiptBlocksStart(receipt(state, false)), false);
	}
	assert.equal(receiptBlocksStart(receipt('accepted', false)), true);
});
