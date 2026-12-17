import type { SchoolTimezone } from './format.js';

export type AttendanceRole = 'room' | 'piket';
export type Mark = 'present' | 'absent';
export const labels = { present: 'Hadir', absent: 'Tidak hadir', unfilled: 'Belum diisi' };

interface Person {
 teacher_id: number;
 name: string;
 code: string;
}

interface AttendanceRow extends Person {
 status: Mark | 'unfilled';
 historical?: boolean;
 recorded_room?: string;
}

export interface AttendanceSummary extends Person {
 total: number;
 present: number;
 absent: number;
 unfilled: number;
}

export interface AttendanceSlot {
 session_id: number;
 role: AttendanceRole;
 room_id: number;
 room: string;
 wave: string;
 subject: string;
 exam: string;
 start: string;
 end: string;
 revision: string;
 editable: boolean;
 remote?: boolean;
 rows: AttendanceRow[];
}

export interface AttendanceReport {
 start_date: string;
 end_date: string;
 timezone: SchoolTimezone;
 room: AttendanceSummary[];
 piket: AttendanceSummary[];
 slots: AttendanceSlot[];
}

export function attendanceURL(session: number, adminSlot?: AttendanceSlot) {
 const query = new URLSearchParams({ session_id: String(session) });
 if (!adminSlot) return '/supervisor/proctor-attendance?' + query;
 query.set('role', adminSlot.role);
 if (adminSlot.role === 'room') query.set('room_id', String(adminSlot.room_id));
 return '/admin/proctor-attendance?' + query;
}

export function attendanceChanges(slot: AttendanceSlot, draft: Partial<Record<number, Mark>>) {
 if (!slot.editable || slot.remote) return [];
 return slot.rows.flatMap(row => {
  const status = draft[row.teacher_id];
  if (row.historical || !status || (status === row.status && !row.recorded_room)) return [];
  return [{ teacher_id: row.teacher_id, status }];
 });
}

export function reportQuery(from: string, to: string, sessions: number[]) {
 const query = new URLSearchParams();
 if (from) query.set('start_date', from);
 if (to) query.set('end_date', to);
 if (sessions.length) query.set('session_ids', sessions.join(','));
 return query.size ? '?' + query : '';
}

export function teacherDetails(slots: AttendanceSlot[], role: AttendanceRole, teacher: number) {
 return slots.filter(slot => slot.role === role)
  .flatMap(slot => slot.rows.filter(row => row.teacher_id === teacher).map(row => ({ slot, row })));
}
