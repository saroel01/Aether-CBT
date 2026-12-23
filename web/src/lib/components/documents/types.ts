import { formatDateTime, schoolZoneLabel, type SchoolTimezone } from '../../utils/format.ts';

export const labels = { attendance: 'Daftar hadir', report: 'Berita acara' };
export type Kind = keyof typeof labels;
export type Stroke = [number, number][];
export interface TypedSignature { text: string; style: number }
export interface Wave {
 upcoming?: boolean;
 submitter_id?: number;
 staffing_hash?: string;
 supervisors?: {id:number; name:string; signed:boolean}[];
 session_id: number;
 room_id: number;
 school: string;
 title: string;
 room: string;
 exam: string;
 subject: string;
 wave: string;
 start: string;
 end: string;
}
export interface Receipt {
 id: number;
 kind: Kind;
 version: number;
 attendance_version: number;
 signer: string;
 signed_at: string;
 submitted_by?: string;
}
export interface Group extends Wave {
 archived: boolean;
 empty: boolean;
 ended: boolean;
 unassigned: number;
 report_stale: boolean;
 history: Receipt[];
 /** State of the berita acara; absent for upcoming and archived exams. */
 report?: {
  open: boolean;
  opens_at?: string;
  present: number;
  registered: number;
  notes?: string;
  no_incident?: boolean;
  unsigned?: string[];
  can_cosign?: boolean;
 };
}
export interface Student {
 id: number;
 number: string;
 name: string;
 class_name: string;
 present: boolean | null;
}
export interface Preview {
 preview_hash: string;
 document: Wave & {
  kind: Kind;
  version: number;
  attendance_version: number;
  signer: string;
  students: Student[];
  schedule: string;
  present: number;
  notes: string;
  address?: string;
 };
}
export function latest(g: Group, kind: Kind): Receipt | undefined {
 return g.history.find((item) => item.kind === kind);
}

export const dateTime = (date: string, zone: SchoolTimezone) => formatDateTime(date, zone) + ' ' + schoolZoneLabel(zone);

// Local HTTP exam networks don't expose crypto.randomUUID.
export function requestId() {
 const bytes = crypto.getRandomValues(new Uint8Array(16));
 bytes[6] = ((bytes[6] ?? 0) & 0x0f) | 0x40;
 bytes[8] = ((bytes[8] ?? 0) & 0x3f) | 0x80;
 return Array.from(bytes, (n,i) => ([4,6,8,10].includes(i) ? '-' : '') + n.toString(16).padStart(2,'0')).join('');
}
