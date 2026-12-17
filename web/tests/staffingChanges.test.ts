import assert from 'node:assert/strict';
import test from 'node:test';
import { canRequestChange, permittedDecisions, exchangeOptions, changePayload } from '../src/lib/utils/staffingChanges.ts';

const now = Date.parse('2027-01-04T07:00:00+07:00');
const room = {
 id: 31, state: 'published', status: 'terjadwal', start_at: '2027-01-04T09:00:00+08:00',
 teacher1_id: 12, teacher2_id: 14, inactive: false, stale: false, can_request_change: true
} as const;

test('only the two assigned teachers can ask for a replacement before the start', () => {
 for (const id of [12, 14]) assert.equal(canRequestChange(room, id, now), true);
 assert.equal(canRequestChange(room, 17, now), false);
 assert.equal(canRequestChange(room, 12, now + 3600000), false);
 for (const changed of [{ stale: true }, { inactive: true }, { state: 'draft' }, { status: 'selesai' },
  { can_request_change: false }, { can_request_change: undefined }] as const) {
  assert.equal(canRequestChange({ ...room, ...changed }, 12, now), false);
 }
});

const request = {
 requester_teacher_id: 12, replacement_teacher_id: 17, status: 'pending_teacher',
 available_actions: ['approve', 'reject', 'accept', 'decline', 'cancel']
} as const;

test('each person only sees their own decisions at the appropriate stage', () => {
 assert.deepEqual(permittedDecisions(request, 12), ['cancel']);
 assert.deepEqual(permittedDecisions(request, 17), ['decline', 'accept']);
 assert.deepEqual(permittedDecisions(request, 14), []);
 assert.deepEqual(permittedDecisions(request, 'admin'), []);
 const accepted = { ...request, status: 'pending_admin' } as const;
 assert.deepEqual(permittedDecisions(accepted, 17), []);
 assert.deepEqual(permittedDecisions(accepted, 'admin'), ['reject', 'approve']);
 for (const status of ['rejected', 'declined', 'cancelled', 'approved'] as const) {
  for (const role of [12, 17, 'admin'] as const) assert.deepEqual(permittedDecisions({ ...request, status }, role), []);
 }
});

test('never offer decisions omitted by the server even on pending requests', () => {
 assert.deepEqual(permittedDecisions({ ...request, available_actions: ['decline'] }, 17), ['decline']);
 assert.deepEqual(permittedDecisions({ ...request, status: 'pending_admin', available_actions: ['reject'] }, 'admin'), ['reject']);
 assert.deepEqual(permittedDecisions({ ...request, available_actions: null }, 12), []);
});

const source = { id: 31, start_at: '2027-01-04T02:00:00Z', end_at: '2027-01-04T04:00:00Z' };
const slot = (id: number, start: string, end: string) => ({
 assignment_id: id, session_id: id, room_name: 'Ruang 1', exam_name: 'Ujian', subject: 'Kimia',
 session_name: 'Sesi 1', start_time: start, end_time: end
});

test('sorts eligible exchange options by actual time, rejects ambiguous or overlapping slots', () => {
 const later = slot(32, '2027-01-04T13:00:00+07:00', '2027-01-04T15:00:00+07:00');
 const earlier = slot(33, '2027-01-04T11:00:00+07:00', '2027-01-04T12:00:00+07:00');
 const overlaps = slot(34, '2027-01-04T11:30:00+08:00', '2027-01-04T12:30:00+08:00');
 const same = slot(31, '2027-01-04T13:00:00+07:00', '2027-01-04T15:00:00+07:00');
 const invalid = slot(35, '2027-01-04T11:00:00+07:00', '2027-01-04T10:00:00+07:00');
 assert.deepEqual(exchangeOptions(source, [later, earlier, overlaps, same, invalid]), [earlier, later]);
 assert.deepEqual(exchangeOptions(source, undefined), []);
});

test('exchange payload refers to exactly the selected destination, one-way payload stays unchanged', () => {
 assert.deepEqual(changePayload(31, 17, ' Alasan singkat  '), {
  assignment_id: 31, replacement_teacher_id: 17, reason: 'Alasan singkat'
 });
 assert.deepEqual(changePayload(31, 17, '', 33), {
  assignment_id: 31, replacement_teacher_id: 17, reason: '', exchange_assignment_id: 33
 });
});
