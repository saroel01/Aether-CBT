import { describe, it } from 'node:test';
import assert from 'node:assert/strict';
import type { EssayAnswer } from '../src/lib/types/api.ts';
import { essayGradeLabel, needsGradeReason, draftEssayPoints, essayDraftKey, isPendingEssayCount } from '../src/lib/utils/essay-grading.ts';

describe('Koreksi esai', () => {
 it('leaves pending and proven blanks empty; never treats a graded zero as pending', () => {
  assert.equal(draftEssayPoints('pending', 0), '');
  assert.equal(draftEssayPoints('blank', 0), '');
  assert.equal(draftEssayPoints('graded', 0), '0');
  assert.equal(draftEssayPoints('legacy', 2), '2');
  assert.equal(draftEssayPoints(undefined, 0), '0');
  assert.equal(essayGradeLabel('pending'), 'Perlu dikoreksi');
  assert.equal(essayGradeLabel('graded'), 'Sudah dikoreksi');
  assert.equal(essayGradeLabel('blank'), 'Tidak dijawab');
  assert.equal(essayGradeLabel('legacy'), 'Riwayat koreksi tidak tersedia');
 });
 it('requires a reason to change a saved grade or score a proven blank', () => {
  assert.equal(needsGradeReason('pending', 0), false);
  assert.equal(needsGradeReason('blank', 0), true);
  assert.equal(needsGradeReason('graded', 1), true);
  assert.equal(needsGradeReason('graded', 0), true);
  assert.equal(needsGradeReason('legacy', 0), true);
  assert.equal(needsGradeReason(undefined, undefined), false);
 });
 it('does not infer the pending count from any score', () => {
  assert.equal(isPendingEssayCount(1), true);
  for (const v of [undefined, null, 0, -1, '1', 1.5, NaN]) assert.equal(isPendingEssayCount(v), false);
 });
});


it('reuses an essay draft only for the original answer and grade version across pages', () => {
 const item: EssayAnswer = {
  detail_id: 101, hasil_tes_id: 123, question_id: 'q', question_text: 'Uji',
  awarded_points: 0, max_points: 2, user_answer: 'Jawaban uji', correct_answer: '',
  grading_state: 'pending', grade_version: 0, can_grade: true, peserta_id: 1,
  no_id: 'SYN001', nama_peserta: 'Siswa uji', nama_kelas: 'XI', nama_mapel: 'Kimia'
 };
 assert.equal(essayDraftKey(item), essayDraftKey({ ...item, nama_peserta: 'Nama koreksi' }));
 for (const update of [{ grade_version: 1 }, { max_points: 1 }, { detail_id: 102 }, { hasil_tes_id: 124 },
  { user_answer: '' }, { grading_state: 'graded' as const }]) {
  assert.notEqual(essayDraftKey(item), essayDraftKey({ ...item, ...update }));
 }
});
