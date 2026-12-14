export interface Teacher {
 id: number;
 username: string;
 name: string;
 active: boolean;
 version: number;
}

export interface Duty {
 id: number;
 session_id: number;
 room_id: number;
 room_name: string;
 exam_name: string;
 subject: string;
 wave: string;
 start_at: string;
 end_at: string;
 status: 'draft' | 'aktif' | 'terjadwal' | 'selesai';
 teacher1_id: number;
 teacher2_id: number;
 teacher1_name: string;
 teacher2_name: string;
 state: 'draft' | 'published' | '';
 stale: boolean;
 inactive: boolean;
 reason?: string;
 scope?: string;
 published_before?: boolean;
}
export interface Timetable { rooms: Duty[]; now: string }

const day = new Intl.DateTimeFormat('id-ID', { weekday: 'long', day: 'numeric', month: 'long', year: 'numeric' });
const hour = new Intl.DateTimeFormat('id-ID', { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' });

export function dutyDate(row: Duty) {
 return day.format(new Date(row.start_at));
}
export function dutyTime(row: Duty) {
 const start = new Date(row.start_at);
 const end = new Date(row.end_at);
 return hour.format(start) + ' – ' + (day.format(start) !== day.format(end) ? day.format(end) + ', ' : '') + hour.format(end);
}
export function dutyTitle(row: Duty) {
 return [...new Set([row.subject, row.exam_name, row.wave].filter(Boolean))].join(' · ');
}
export function isOver(row: Duty, now: number) {
 return row.status === 'selesai' || Date.parse(row.end_at) <= now;
}
