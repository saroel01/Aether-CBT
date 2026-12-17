import { describe, it } from 'node:test';
import assert from 'node:assert/strict';
import { essayGradeLabel, needsGradeReason, draftEssayPoints, isPendingEssayCount } from '../src/lib/utils/essay-grading.ts';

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
