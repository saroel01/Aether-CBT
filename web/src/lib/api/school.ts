import { apiRequest, apiUrl } from '#lib/api/client.js';
import { authState } from '#lib/stores/auth.svelte.js';
import { ApiError } from '#lib/utils/errors.js';

export type SchoolImage = 'logo' | 'stamp' | 'principal' | 'deputy';
import type { SchoolTimezone } from '#lib/utils/format.js';
export type { SchoolTimezone } from '#lib/utils/format.js';

export const SCHOOL_TIMEZONES: { value: SchoolTimezone; label: string; short: string }[] = [
 { value: 'Asia/Jakarta', label: 'WIB (Waktu Indonesia Barat · Asia/Jakarta)', short: 'WIB' },
 { value: 'Asia/Makassar', label: 'WITA (Waktu Indonesia Tengah · Asia/Makassar)', short: 'WITA' },
 { value: 'Asia/Jayapura', label: 'WIT (Waktu Indonesia Timur · Asia/Jayapura)', short: 'WIT' }
];

export function normalizeSchoolTimezone(tz?: string): SchoolTimezone {
 if (tz === 'Asia/Makassar' || tz === 'Asia/Jayapura') return tz;
 return 'Asia/Jakarta';
}

export async function loadSchoolTimezone(): Promise<SchoolTimezone> {
 const { data } = await apiRequest<{timezone: string}>('/school-timezone');
 return normalizeSchoolTimezone(data.timezone);
}

export interface SchoolIdentity {
 version: number;
 name: string;
 address: string;
 timezone: SchoolTimezone;
 principal_id: number;
 principal_name: string;
 deputy_id: number;
 deputy_name: string;
}
export interface SchoolProfile extends SchoolIdentity {
 assets: Record<SchoolImage, boolean>;
 teachers?: { id: number; name: string }[];
 outdated: boolean;
}
export interface SchoolPiketTeacher {
 id: number;
 name: string;
 code: string;
}
export interface SchoolDuty {
 assignment: number;
 needs_replacement: boolean;
 session: number;
 start: string;
 end: string;
 wave: string;
 exam: string;
 subject: string;
 room_id: number;
 room: string;
 first_id?: number;
 first: string;
 first_code: string;
 second_id?: number;
 second: string;
 second_code: string;
}
export interface SchoolPiket {
 session: number;
 teacher1_id?: number;
 teacher2_id?: number;
 first: string;
 first_code: string;
 first_display?: string;
 second: string;
 second_code: string;
 second_display?: string;
 needs_replacement?: boolean;
}
export interface MatrixRoomCol {
 room_id: number;
 name: string;
}
export interface MatrixCell {
 first_id?: number;
 first: string;
 first_code: string;
 first_display?: string;
 second_id?: number;
 second: string;
 second_code: string;
 second_display?: string;
 needs_replacement?: boolean;
 missing_code?: boolean;
}
export interface MatrixRow {
 day_no: number;
 date: string;
 session: number;
 start: string;
 end: string;
 wave: string;
 exam: string;
 subject: string;
 cells: (MatrixCell | null)[];
 piket?: SchoolPiket | null;
}
export interface MatrixPanel {
 panel: number;
 panels: number;
 room_range: string;
 rooms: MatrixRoomCol[];
 rows: MatrixRow[];
}
export interface LegendEntry {
 code: string;
 raw_code?: string;
 name: string;
 disambiguated?: boolean;
}
export interface MissingEntry {
 marker: string;
 name: string;
}
export interface SchoolScheduleMatrix {
 panels: MatrixPanel[];
 legend: LegendEntry[];
 missing_codes: string[];
 missing_entries: MissingEntry[];
 room_count: number;
 day_count: number;
 common_exam?: string;
}
export interface SchoolSchedule {
 school: SchoolProfile;
 teachers: SchoolPiketTeacher[];
 revision: string;
 can_sign: boolean;
 duties: SchoolDuty[];
 piket: Record<string, SchoolPiket>;
 matrix: SchoolScheduleMatrix;
 missing_codes: string[];
}

export async function saveSchedulePiket(session_id: number, teacher1_id: number, teacher2_id: number): Promise<void> {
 await apiRequest('/admin/supervisor-schedule/piket', {
  method: 'PUT',
  body: { session_id, teacher1_id, teacher2_id }
 });
}

export async function schedulePDF(query: string, revision: string, signed: boolean): Promise<Blob> {
 const parameters = new URLSearchParams(query);
 if (!signed) parameters.set('revision', revision);
 const response = await fetch(apiUrl('/admin/supervisor-schedule/pdf?' + parameters.toString()), {
  method: signed ? 'POST' : 'GET',
  headers: { Authorization: 'Bearer ' + authState.token, 'X-Tenant-ID': String(authState.tenantId), 'Content-Type': 'application/json' },
  body: signed ? JSON.stringify({ approval: 'sign', revision }) : undefined,
  signal: AbortSignal.timeout(30000)
 });
 if (!response.ok || response.headers.get('content-type') !== 'application/pdf') {
  const result = await response.json().catch(() => null);
  if (response.status === 401) authState.logout();
  throw new ApiError(result?.error || 'Tidak dapat membuat PDF jadwal.', response.status);
 }
 return response.blob();
}
