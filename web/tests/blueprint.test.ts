import { describe, it } from 'node:test';
import assert from 'node:assert/strict';
import { editsFor, preparePreview, suggestedChanges, tagLabel, type BankQuestion, type PreviewRow } from '../src/lib/utils/blueprint.ts';

const original = {
	question_id: 'q1', bank_position: 12, question_text: 'Pertanyaan', question_type: 'essayQuestion',
	group_name: '', material: 'Ikatan', tp: 'Mengenali ion', indicator: 'Atom'
};
const empty: BankQuestion = { ...original, question_id: 'q2', bank_position: 2, material: '', tp: '', indicator: '' };
const rows: PreviewRow[] = [
	{ ...empty, material: 'Atom', row: 3, status: 'matched', reason: '' },
	{ ...original, material: 'Struktur', row: 4, status: 'review', reason: 'Periksa' },
	{ ...empty, question_id: '', bank_position: 88, row: 5, status: 'unmatched', reason: 'Nomor' }
];

describe('Kisi-kisi', () => {
	it('offers only exact matches by default; checks identifier and number together', () => {
		const preview = preparePreview([original, empty], rows);
		assert.deepEqual(preview.map(r => r.selected), [true, false, false]);
		assert.deepEqual(preview.map(r => r.question?.question_id), ['q2', 'q1', undefined]);
		assert.equal(preparePreview([original], [{ ...rows[0]!, question_id: 'q1' }])[0]?.question, undefined);
	});
	it('blocks duplicate suggestions for a question, and never silently clears an existing tag', () => {
		const doubled = preparePreview([empty], [rows[0]!, { ...rows[0]!, material: 'Beda' }]);
		assert.ok(doubled.every(r => !r.question && !r.selected));
		const [suggestion] = preparePreview([original], [{ ...rows[1]!, tp: '' }]);
		assert.equal(suggestion?.change.tp, original.tp);
	});
	it('only changes requested fields on bulk edits; single edit can explicitly clear fields', () => {
		const input = { material: ' Zat ', tp: '', indicator: ' ' };
		assert.deepEqual(editsFor([original, empty], input), [
			{ question_id: 'q1', material: 'Zat', tp: original.tp, level: '', indicator: original.indicator },
			{ question_id: 'q2', material: 'Zat', tp: '', level: '', indicator: '' }
		]);
		assert.deepEqual(editsFor([original], { ...input, material: '' }), [
			{ question_id: 'q1', material: '', tp: '', level: '', indicator: '' }
		]);
		assert.deepEqual(editsFor([original], original), []);
		assert.deepEqual(editsFor([empty, original], { ...input, material: '' }), []);
	});
	it('offers labels of an edited question without replacing what was filled since', () => {
		const suggestion = { material: 'Lama', tp: 'Tujuan lama', level: 'L2', indicator: '' };
		assert.deepEqual(suggestedChanges([{ ...empty, material: 'Baru', suggestion }, original]), [
			{ question_id: 'q2', material: 'Baru', tp: 'Tujuan lama', level: 'L2', indicator: '' }
		]);
		assert.deepEqual(suggestedChanges([{ ...empty, ...suggestion, suggestion }]), []);
		assert.equal(tagLabel('level', 'L2'), 'L2 Menerapkan');
	});
});
