import assert from 'node:assert/strict';
import { test } from 'node:test';
import { describeFacts, packageFacts, suggestMinutes } from '../src/lib/utils/packageFacts.ts';

const summary = { total_questions: 80, server_gradable_count: 80, client_fallback_count: 0, essay_count: 0 };

test('a random draw is told apart from questions everyone gets', () => {
	assert.equal(describeFacts(packageFacts({ ...summary, questions_per_student: 45, minutes: 90 })), 'Setiap siswa mendapat 45 dari 80 soal, dipilih acak. Waktu dari pembuat soal 90 menit.');
	assert.equal(describeFacts(packageFacts({ ...summary, questions_per_student: 80 })), 'Berisi 80 soal.');
	assert.equal(describeFacts(packageFacts(summary)), 'Berisi 80 soal.');
	assert.equal(describeFacts(packageFacts(null)), '');
});

test('the time limit of iSpring fills the form only when it fits', () => {
	const facts = (minutes: number) => ({ questions: 1, perStudent: 1, minutes });
	assert.deepEqual([90, 0, 2, 999].map((m) => suggestMinutes(facts(m), '40', 5, 300)), ['90', '40', '40', '40']);
	assert.equal(suggestMinutes(undefined, '40', 5, 300), '40');
});
