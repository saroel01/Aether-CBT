import type { Duty } from '../types/staffing.js';

export type ChangeDecision = 'cancel' | 'accept' | 'decline' | 'approve' | 'reject';
export type ChangeStatus = 'pending_teacher' | 'pending_admin' | 'approved' | 'rejected' | 'declined' | 'cancelled';
export interface ChangeCandidate {
 id: number;
 full_name: string;
 code: string;
 exchange_options?: ChangeSlot[];
}
export interface ChangeSlot {
 assignment_id: number;
 session_id: number;
 exam_name: string;
 subject: string;
 session_name: string;
 room_name: string;
 start_time: string;
 end_time: string;
}
export interface StaffingChange extends ChangeSlot {
 id: number;
 exchange?: ChangeSlot;
 requester_teacher_id: number;
 requester_name: string;
 requester_code: string;
 replacement_teacher_id: number;
 replacement_name: string;
 replacement_code: string;
 reason?: string;
 status: ChangeStatus;
 available_actions: readonly ChangeDecision[] | null;
 unavailable_reason?: string;
}

export function exchangeOptions(source: Pick<Duty, 'id' | 'start_at' | 'end_at'>, slots?: ChangeSlot[]) {
 const start = Date.parse(source.start_at), end = Date.parse(source.end_at);
 return (slots ?? []).filter(slot => {
  const otherStart = Date.parse(slot.start_time), otherEnd = Date.parse(slot.end_time);
  return slot.assignment_id > 0 && slot.assignment_id !== source.id && otherStart < otherEnd &&
   (otherEnd <= start || otherStart >= end);
 }).sort((a, b) => Date.parse(a.start_time) - Date.parse(b.start_time) || a.assignment_id - b.assignment_id);
}

export function changePayload(assignment: number, teacher: number, reason: string, exchange?: number) {
 return { assignment_id: assignment, replacement_teacher_id: teacher, reason: reason.trim(),
  ...(exchange ? { exchange_assignment_id: exchange } : {}) };
}

type Room = Pick<Duty, 'id' | 'state' | 'status' | 'start_at' | 'teacher1_id' | 'teacher2_id' | 'inactive' | 'stale' | 'can_request_change'>;
export function canRequestChange(room: Room, teacher: number, now: number) {
 return room.can_request_change === true && room.id > 0 && teacher > 0 &&
  (teacher === room.teacher1_id || teacher === room.teacher2_id) &&
  room.state === 'published' && !room.inactive && !room.stale &&
  room.status !== 'selesai' && Date.parse(room.start_at) > now;
}

// Recheck stage as well as the current viewer. The server can narrow the
// actions further, e.g. if a conflict arose since the request was submitted.
type RequestState = Pick<StaffingChange, 'requester_teacher_id' | 'replacement_teacher_id' | 'status' | 'available_actions'>;
export function permittedDecisions(row: RequestState, viewer: number | 'admin'): ChangeDecision[] {
 const choices: ChangeDecision[] = [];
 if (row.status === 'pending_teacher' || row.status === 'pending_admin') {
  if (viewer === 'admin' && row.status === 'pending_admin') choices.push('reject', 'approve');
  else if (viewer === row.requester_teacher_id) choices.push('cancel');
  else if (viewer === row.replacement_teacher_id && row.status === 'pending_teacher') choices.push('decline', 'accept');
 }
 return choices.filter(choice => row.available_actions?.includes(choice));
}
