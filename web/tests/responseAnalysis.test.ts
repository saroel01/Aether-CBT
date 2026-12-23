import { describe, it } from 'node:test';
import assert from 'node:assert/strict';
import {
	breakdown, classify, coverageFor, evidenceFor, groupLabel, rateLabel, rowsFor, typeLabel, legacyAnalysis,
	type ResponseItem
} from '../src/lib/utils/responseAnalysis.ts';

const sample: ResponseItem = {
	soal_package_id: 3, package_nama: 'Kuis A', mapel_id: 0,
	question_id: 'q1', question_type: 'multipleChoiceQuestion', question_text: 'Soal satu',
	group_index: 1, group_name: 'Grup A', correct_count: 3, partial_count: 1,
	incorrect_count: 2, empty_count: 1, unknown_count: 1, total_attempts: 8,
	not_drawn_count: 5, success_rate: 37.5
};
const neverDrawn = {
	...sample, question_id: 'q2', correct_count: 0, partial_count: 0, incorrect_count: 0,
	empty_count: 0, unknown_count: 0, total_attempts: 0, not_drawn_count: 13, success_rate: null
};

describe('Analisis jawaban', () => {
	it('separates groups with equal names and different packages, indices or legacy subjects', () => {
		const list = [sample, neverDrawn, { ...sample, soal_package_id: 7 },
			{ ...sample, group_index: 2 }, { ...sample, soal_package_id: 0, mapel_id: 5, group_index: 0 },
			{ ...sample, soal_package_id: 0, mapel_id: 6, group_index: 0 }];
		const grouped = rowsFor(list, 'group');
		assert.deepEqual(grouped.map(r => r.items.length), [2, 1, 1, 1, 1]);
		assert.equal(groupLabel(list[4]!), 'Tanpa kelompok');
		assert.equal(rowsFor(list, 'type').length, 1);
		assert.equal(rowsFor(list, 'item').length, 6);
	});
	it('disambiguates repeated prompts only with a verified bank number', () => {
		const repeated = [
			{ ...sample, bank_position: 18 }, { ...sample, question_id: 'q5', bank_position: 22 },
			{ ...sample, question_id: 'q6' }, { ...sample, question_text: 'Unik', bank_position: 30 }
		];
		const rows = rowsFor(repeated, 'item');
		assert.match(rows[0]!.subtitle, /Butir 18 di paket/);
		assert.match(rows[1]!.subtitle, /Butir 22 di paket/);
		assert.doesNotMatch(rows[2]!.subtitle, /Butir/);
		assert.doesNotMatch(rows[3]!.subtitle, /Butir/);
	});
	it('keeps unverified groups apart and identifies their sessions', () => {
		const history = [1, 2].map(session_id => ({ ...sample, session_id, group_index: 0, group_name: '' }));
		const sessions = new Map([[1, 'Gelombang pertama'], [2, 'Gelombang kedua']]);
		assert.deepEqual(rowsFor(history, 'group', sessions).map(row => row.subtitle),
			['Kuis A · Gelombang pertama', 'Kuis A · Gelombang kedua']);
	});
	it('uses actual presentations as the denominator, not the bank size or mean of rates', () => {
		const rows = [sample, neverDrawn, { ...neverDrawn, total_attempts: 2, correct_count: 2, success_rate: 100 }];
		assert.deepEqual(breakdown(rows), {
			correct_count: 5, partial_count: 1, incorrect_count: 2, empty_count: 1, unknown_count: 1,
			total_attempts: 10, success_rate: 50
		});
		assert.equal(rowsFor(rows, 'type')[0]?.stats.success_rate, 50);
	});
	it('qualifies known correct percentages when some evidence is missing', () => {
		assert.equal(rateLabel(sample), 'benar terkonfirmasi');
		const mixed = rowsFor([sample, neverDrawn], 'group')[0]!.stats;
		assert.equal(rateLabel(mixed), 'benar terkonfirmasi');
		assert.equal(mixed.success_rate, 37.5);
		assert.equal(rateLabel({ ...sample, unknown_count: 0, incorrect_count: 3 }), 'benar');
		assert.equal(rateLabel(neverDrawn), 'Belum tampil');
		assert.equal(rateLabel({ ...neverDrawn, total_attempts: 3, unknown_count: 3 }), 'Tidak pasti');
	});
	it('distinguishes zero, unknown and not presented', () => {
		assert.equal(breakdown([neverDrawn]).success_rate, null);
		assert.equal(breakdown([{ ...neverDrawn, total_attempts: 3, unknown_count: 3 }]).success_rate, null);
		assert.equal(breakdown([{ ...neverDrawn, total_attempts: 3, empty_count: 3, success_rate: 0 }]).success_rate, 0);
		assert.equal(classify(null), '');
		assert.deepEqual([0, 30, 50, 70, 85, 85.1].map(classify), ['Sangat sukar', 'Sukar', 'Sedang', 'Mudah', 'Mudah', 'Sangat mudah']);
	});
	it('keeps historical counts without inferring wrong or skipped answers', () => {
		const result = legacyAnalysis([{ ...sample, success_rate: 37.5, difficulty_classification: 'Sukar' }]);
		assert.equal(result.items[0]?.incorrect_count, 0);
		const uncertain = legacyAnalysis([{ ...sample, correct_count: 0, success_rate: 0, difficulty_classification: 'Sangat sukar' }]);
		assert.equal(uncertain.items[0]?.success_rate, null);
		assert.equal(result.items[0]?.unknown_count, 5);
		assert.equal(result.items[0]?.not_drawn_count, null);
		assert.equal(result.items[0]?.group_index, 0);
		assert.equal(typeLabel('wordBankQuestion'), 'Seret kata');
		assert.equal(typeLabel('sequenceQuestion'), 'Mengurutkan');
		assert.equal(typeLabel('toString'), 'Jenis lain');
		assert.equal(rowsFor([{...sample, question_type: 'unknown1'}, {...sample, question_type: 'unknown2'}], 'type').length, 2);
	});
});

describe('Materi dan tujuan pembelajaran', () => {
	const weak = { ...sample, bank_position: 1, material: 'Ion', tp: 'Mengelompokkan', total_attempts: 10,
		incorrect_count: 7, empty_count: 0, partial_count: 0, unknown_count: 0, success_rate: 30 };
	const second = { ...weak, question_id: 'q2', bank_position: 2 };
	it('keeps package boundaries and the unmapped subset; counts mapped vs actually shown', () => {
		const items = [weak, { ...second, material: ' Ion ' }, { ...weak, soal_package_id: 8 },
			{ ...neverDrawn, bank_position: 3, material: 'Ion' }, { ...sample, question_id: 'q4' }];
		assert.deepEqual(rowsFor(items, 'material').map(r => r.items.length), [3, 1, 1]);
		assert.deepEqual(coverageFor(items, 'material'), { linked: 4, shown: 3 });
		assert.deepEqual(coverageFor(items, 'tp'), { linked: 3, shown: 3 });
		assert.equal(rowsFor(items, 'tp').reduce((n, r) => n + r.stats.total_attempts, 0), breakdown(items).total_attempts);
	});
	it('reserves review hints for enough clear, independent, consistent evidence', () => {
		assert.equal(evidenceFor([weak], 'item')?.label, 'Periksa soal');
		assert.equal(evidenceFor([weak, second], 'material')?.label, 'Bahas ulang materi');
		assert.equal(evidenceFor([weak, second], 'tp')?.label, 'Bahas ulang tujuan pembelajaran');
		assert.equal(evidenceFor([weak, weak], 'material')?.label, 'Periksa soal');
		assert.equal(evidenceFor([weak, second, { ...weak, question_id: 'q3', incorrect_count: 0 }], 'material')?.label, 'Periksa soal');
		assert.equal(evidenceFor([sample, neverDrawn], 'material')?.label, 'Data belum cukup');
		assert.equal(evidenceFor([{ ...weak, unknown_count: 1 }], 'item')?.label, 'Data belum cukup');
		assert.equal(evidenceFor([{ ...weak, total_attempts: 9 }], 'item')?.label, 'Data belum cukup');
		assert.equal(evidenceFor([{ ...weak, incorrect_count: 0, empty_count: 7 }], 'item'), null);
		assert.equal(evidenceFor([{ ...weak, incorrect_count: 0, partial_count: 7 }], 'item'), null);
	});
});
