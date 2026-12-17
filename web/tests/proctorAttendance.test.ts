import assert from 'node:assert/strict';
import test from 'node:test';
import { attendanceChanges, attendanceURL, reportQuery, teacherDetails, type AttendanceSlot } from '../src/lib/utils/proctorAttendance.ts';

const room: AttendanceSlot = {
 session_id: 3, room_id: 7, room: '3A', role: 'room', start: '2026-12-16T08:00:00+08:00',
 end: '2026-12-16T09:30:00+08:00', wave: 'Pagi', exam: 'UAS', subject: 'Kimia',
 editable: true, revision: 'v1', rows: [
  { teacher_id: 8, name: 'A', code: 'AA', status: 'unfilled' },
  { teacher_id: 9, name: 'B', code: 'BA', status: 'present' }
 ]
};
const piket: AttendanceSlot = { ...room, role: 'piket', session_id: 6, room_id: 0, room: '' };

test('teacher URL scopes by assigned session; admin room and Piket never mix', () => {
 assert.equal(attendanceURL(3), '/supervisor/proctor-attendance?session_id=3');
 assert.equal(attendanceURL(3, room), '/admin/proctor-attendance?session_id=3&role=room&room_id=7');
 assert.equal(attendanceURL(6, piket), '/admin/proctor-attendance?session_id=6&role=piket');
});
test('only explicitly edited rows are sent; no signature or default absence', () => {
 assert.deepEqual(attendanceChanges(room, {}), []);
 assert.deepEqual(attendanceChanges(room, { 9: 'present', 77: 'absent' }), []);
 assert.deepEqual(attendanceChanges(room, { 9: 'absent' }), [{ teacher_id: 9, status: 'absent' }]);
 assert.deepEqual(attendanceChanges(room, { 8: 'present', 9: 'absent' }),
  [{ teacher_id: 8, status: 'present' }, { teacher_id: 9, status: 'absent' }]);
 assert.deepEqual(attendanceChanges({ ...room, editable: false }, { 8: 'present' }), []);
});
test('school dates and selected waves persist in report and PDF query', () => {
 assert.equal(reportQuery('', '', []), '');
 assert.equal(reportQuery('2026-12-16', '2026-12-17', [3, 6]), '?start_date=2026-12-16&end_date=2026-12-17&session_ids=3%2C6');
});
test('teacher details use the ID and role even for the same name, preserving unfilled as distinct', () => {
 const slots = [piket, room];
 assert.deepEqual(teacherDetails(slots, 'room', 8), [{ slot: room, row: room.rows[0] }]);
 assert.deepEqual(teacherDetails(slots, 'piket', 9), [{ slot: piket, row: piket.rows[1] }]);
 assert.deepEqual(teacherDetails(slots, 'room', 77), []);
});

test('transferred marks need a deliberate click; remote and former teachers remain read-only', () => {
 const transferred = { ...room, rows: room.rows.map(row => ({ ...row, recorded_room:'Ruang 02' })) };
 assert.deepEqual(attendanceChanges(transferred, { 8: 'absent' }), [{ teacher_id:8, status:'absent' }]);
 assert.deepEqual(attendanceChanges(transferred, { 9: 'present' }), [{ teacher_id:9, status:'present' }]);
 assert.deepEqual(attendanceChanges({ ...room, remote:true }, { 9: 'absent' }), []);
 assert.deepEqual(attendanceChanges({ ...room, rows:room.rows.map(row => ({ ...row, historical:true })) }, { 8: 'present' }), []);
});
