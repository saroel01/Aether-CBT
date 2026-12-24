import { test } from 'node:test';
import assert from 'node:assert/strict';
import { hasSavedAnswers, reviewReason, savedAnswersText, stillToSend } from '../src/lib/exam/unsentAnswers.ts';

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
	assert.match(reviewReason('answers saved on the server'), /Perangkat tidak mengirim/);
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
