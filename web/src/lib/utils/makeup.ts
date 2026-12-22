import type { ExamSession } from '#lib/types/api.js';
import { MAKEUP_NAME } from './subject.js';

export interface MakeupStudent {
	id: number;
	number: string;
	name: string;
	class_name: string;
	reason: 'belum_ikut' | 'nilai_belum_masuk';
}

export interface MakeupExam {
	exam_id: number;
	exam_name: string;
	subject: string;
	minutes: number;
	held_at: string;
	waiting: number;
	students: MakeupStudent[];
}

export interface MakeupSeat {
	number: string;
	name: string;
	class_name: string;
	subject: string;
	room_name: string;
	done: boolean;
}

export interface MakeupSitting {
	id: number;
	name: string;
	start: string;
	end: string;
	token: string;
	rooms: number;
	staffed: number;
	cancelable: boolean;
	students: MakeupSeat[];
}

export interface MakeupData {
	missing: MakeupExam[];
	sittings: MakeupSitting[];
}

export interface MakeupRound {
	start: string;
	end: string;
	exams: Array<{ exam_id: number; exam_name: string; subject: string; minutes: number; count: number }>;
	rooms: Array<{ id: number; name: string; count: number }>;
}

export interface MakeupPlan {
	digest: string;
	rounds: MakeupRound[];
}

/** Subjects of a sitting with how many students sit each, in alphabetical order. */
export function subjectCounts(students: ReadonlyArray<Pick<MakeupSeat, 'subject'>>): Array<{ subject: string; count: number }> {
	const tally = new Map<string, number>();
	for (const student of students) tally.set(student.subject, (tally.get(student.subject) ?? 0) + 1);
	return [...tally].map(([subject, count]) => ({ subject, count })).sort((a, b) => a.subject.localeCompare(b.subject, 'id'));
}

/** Shows a makeup sitting once, although each of its subjects is stored as its own session. */
export function foldSittings(sessions: ReadonlyArray<ExamSession>): ExamSession[] {
	return sessions
		.filter((s) => !s.susulan_id || s.susulan_id === s.id)
		.map((s) => s.susulan_id
			? {
				...s,
				exam_nama: MAKEUP_NAME,
				mapel_nama: MAKEUP_NAME,
				peserta_ids: [...new Set(sessions.filter((other) => other.susulan_id === s.id).flatMap((other) => other.peserta_ids ?? []))]
			}
			: s);
}
