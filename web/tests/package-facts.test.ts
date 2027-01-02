import assert from 'node:assert/strict';
import { test } from 'node:test';
import { abilitySpread } from '../src/lib/utils/ability.ts';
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

test('a test of ability is announced as such', () => {
	const ability = { staged: true, levels: ['Dasar', 'Lanjut'] };
	assert.equal(describeFacts(packageFacts({ ...summary, questions_per_student: 14, ability })),
		'Tes kemampuan. Hasilnya tingkat yang dicapai siswa (Dasar, Lanjut), bukan nilai. Setiap siswa mengerjakan 14 dari 80 soal. Soal Bagian 2 mengikuti jawaban di Bagian 1.');
});

test('the class is counted by the level each student reached', () => {
	const result = (known: boolean, here?: string) => ({ title: '', known, lines: [], levels: ['Dasar', 'Lanjut'].map((name) => ({ name, right: 1, of: 2, here: name === here })) });
	assert.deepEqual(abilitySpread([result(true, 'Lanjut'), result(true, 'Lanjut'), result(true), result(false)]), [
		{ label: 'Masih berlatih', count: 1 }, { label: 'Sampai Dasar', count: 0 }, { label: 'Sampai Lanjut', count: 2 }, { label: 'Belum bisa ditentukan', count: 1 }
	]);
	assert.deepEqual(abilitySpread([]), []);
});
