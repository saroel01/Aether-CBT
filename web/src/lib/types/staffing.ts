import type { SchoolTimezone } from '#lib/utils/format.js';

export interface Teacher {
 id: number;
 username: string;
 name: string;
 code: string;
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
 teacher1_code: string;
 teacher2_code: string;
 state: 'draft' | 'published' | '';
 stale: boolean;
 inactive: boolean;
 reason?: string;
 scope?: string;
 published_before?: boolean;
}

export interface Timetable { rooms: Duty[]; now: string }

export interface SuggestConflict {
 room_id: number;
 room_name: string;
 slot?: number;
 teacher_id?: number;
 teacher_name?: string;
 message: string;
}

export interface SuggestedRoom {
 room_id: number;
 room_name: string;
 locked: boolean;
 locked1?: boolean;
 locked2?: boolean;
 teacher1_id: number;
 teacher1_name: string;
 teacher1_code: string;
 teacher2_id: number;
 teacher2_name: string;
 teacher2_code: string;
 proposed: boolean;
 reason?: string;
 conflicts?: string[];
}

export interface SuggestSummary {
 rooms_total: number;
 rooms_locked: number;
 rooms_proposed: number;
 rooms_unfilled: number;
 rooms_with_conflict: number;
 slots_needed: number;
 slots_filled: number;
 teachers_active: number;
 teachers_available: number;
 teachers_locked_wave: number;
 teachers_busy_overlap: number;
 teachers_busy_piket: number;
 teachers_unavailable: number;
}

export interface SuggestResponse {
 session_id: number;
 feasible: boolean;
 summary: SuggestSummary;
 rooms: SuggestedRoom[];
 conflicts?: SuggestConflict[];
 limitations: string[];
}

const day = (timeZone: SchoolTimezone) => new Intl.DateTimeFormat('id-ID', { timeZone, weekday: 'long', day: 'numeric', month: 'long', year: 'numeric' });
const hour = (timeZone: SchoolTimezone) => new Intl.DateTimeFormat('id-ID', { timeZone, hour: '2-digit', minute: '2-digit', hourCycle: 'h23' });

export function dutyDate(row: Duty, zone: SchoolTimezone = 'Asia/Jakarta') {
 return day(zone).format(new Date(row.start_at));
}
export function dutyTime(row: Duty, zone: SchoolTimezone = 'Asia/Jakarta') {
 const start = new Date(row.start_at);
 const end = new Date(row.end_at);
 const date = day(zone), clock = hour(zone);
 return clock.format(start) + ' – ' + (date.format(start) !== date.format(end) ? date.format(end) + ', ' : '') + clock.format(end);
}
export function dutyTitle(row: Duty) {
 return [...new Set([row.subject, row.exam_name, row.wave].filter(Boolean))].join(' · ');
}
export function isOver(row: Duty, now: number) {
 return row.status === 'selesai' || Date.parse(row.end_at) <= now;
}
