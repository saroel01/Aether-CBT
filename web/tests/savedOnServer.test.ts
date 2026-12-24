import { test } from 'node:test';
import assert from 'node:assert/strict';
import { LATER_ANSWERS, readStudentReceipt } from '../src/lib/exam/studentReceipt.ts';
import { autoCollectedText, hasAnswers, hasSavedAnswers, reviewReason, savedAnswersText, stillToSend } from '../src/lib/exam/unsentAnswers.ts';

test('a supervisor reads how much of the work is safe on the server', () => {
	const none = { answered_count: 0, total_questions: 0, answers_saved_at: null };
	const some = { answered_count: 28, total_questions: 40, answers_saved_at: '2026-12-24T02:42:10Z' };
	assert.equal(hasSavedAnswers(none), false);
	assert.equal(hasSavedAnswers({ ...some, answered_count: 0 }), false);
	assert.equal(hasSavedAnswers(some), true);
	assert.equal(savedAnswersText(some, 'Asia/Jakarta'), '28 dari 40 soal sudah terjawab dan tersimpan di server, terakhir pukul 09.42.');
	assert.equal(savedAnswersText(none), 'Belum ada jawaban siswa ini di server.');
});

test('the reason of a review is told in words a supervisor knows', () => {
	assert.match(reviewReason('answers saved on the server'), /diakhiri sebelum jawabannya terkirim/);
	assert.match(reviewReason(LATER_ANSWERS), /menggantikannya/);
	assert.match(reviewReason('grace period exceeded'), /lebih dari 5 menit/);
	assert.match(reviewReason('submitted after force-close'), /diakhiri/);
	assert.match(reviewReason('submitted after session closed'), /ditutup/);
	assert.equal(reviewReason('Alasan lain'), 'Alasan lain');
	assert.equal(reviewReason(''), '-');
});

test('answers that never left this device are found again', () => {
	const kept = { version: 1 as const, attemptKey: 'k', attemptToken: 'a', savedAt: 1, answers: [], unsure: [], index: 0, epoch: 1, rev: 1 };
	assert.equal(stillToSend(null, null), false);
	assert.equal(stillToSend(null, kept), true);
	assert.equal(stillToSend({ state: 'local_only' }, null), true, 'was being sent when the device went off');
	assert.equal(stillToSend({ state: 'pending_review' }, kept), false, 'already with the supervisor');
	assert.equal(stillToSend({ state: 'rejected_permanent' }, kept), false);
});

test('a receipt tells when the server handed in its own copy', () => {
	const raw = { receipt_id: 'r', payload_sha256: 'a'.repeat(64), submission_status: 'graded' };
	assert.equal(readStudentReceipt(raw)?.savedCopy, false);
	assert.equal(readStudentReceipt({ ...raw, saved_copy: true })?.savedCopy, true);
	assert.equal(readStudentReceipt({ ...raw, submission_status: 'pending_review', quarantine_reason: LATER_ANSWERS })?.reason, LATER_ANSWERS);
});

test('an empty sheet is not worth sending after the exam', () => {
	assert.equal(hasAnswers(null), false);
	assert.equal(hasAnswers([{}, {}]), false);
	assert.equal(hasAnswers([{}, { choice: 1 }]), true);
});

test('the supervisor sees which exams were collected by themselves', () => {
	assert.equal(autoCollectedText({ answered_count: 28, total_questions: 40 }), 'Dikumpulkan otomatis, 28 dari 40 terjawab');
});
