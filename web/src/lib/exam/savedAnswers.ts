// Answers of a running exam, kept on the student's own device. They survive a power cut, a
// reload and logging in again, and can be submitted even when the questions cannot be
// loaded any more.
import type { StorageLike } from './pendingSubmission.js';
import type { Answer } from './sheet.js';

const PREFIX = 'aether_answers_v1';
const KEEP_MS = 14 * 24 * 60 * 60 * 1000;

export interface AnswerScope { tenantId: number; pesertaId: number; sessionId: number; attemptToken: string }

export interface SavedAnswers {
	version: 1;
	/** The attempt these answers belong to; moving to another device keeps it. */
	attemptKey: string;
	attemptToken: string;
	savedAt: number;
	answers: Answer[];
	unsure: boolean[];
	index: number;
	/** How new these answers are, compared with the copy on the server; 0 from before there was one. */
	epoch: number;
	rev: number;
	/** The part of a test in two parts these answers were given in. */
	part?: number;
}

const key = (s: AnswerScope): string => `${PREFIX}:${s.tenantId}:${s.pesertaId}:${s.sessionId}`;

function read(raw: string | null): SavedAnswers | null {
	if (!raw) return null;
	try {
		const v = JSON.parse(raw) as Partial<SavedAnswers> | null;
		if (!v || v.version !== 1 || typeof v.attemptKey !== 'string' || typeof v.attemptToken !== 'string' || !Array.isArray(v.answers)
			|| !v.answers.every(a => typeof a === 'object' && a !== null)) return null;
		return {
			version: 1, attemptKey: v.attemptKey, attemptToken: v.attemptToken, answers: v.answers,
			savedAt: typeof v.savedAt === 'number' ? v.savedAt : 0,
			unsure: Array.isArray(v.unsure) ? v.unsure.map(Boolean) : [],
			index: Number.isInteger(v.index) ? v.index! : 0,
			epoch: Number.isInteger(v.epoch) ? v.epoch! : 0,
			rev: Number.isInteger(v.rev) ? v.rev! : 0,
			...(v.part === 1 || v.part === 2 ? { part: v.part } : {})
		};
	} catch {
		return null;
	}
}

function load(storage: StorageLike | null, scope: AnswerScope): SavedAnswers | null {
	try {
		return read(storage?.getItem(key(scope)) ?? null);
	} catch {
		return null;
	}
}

/** Answers of exactly this attempt, for a sheet with this many questions. */
export function loadAnswers(storage: StorageLike | null, scope: AnswerScope, attemptKey: string, questions: number): SavedAnswers | null {
	const saved = load(storage, scope);
	return saved && saved.attemptKey === attemptKey && saved.answers.length === questions ? saved : null;
}

/** Answers saved under the current token, without knowing the questions. */
export function loadByToken(storage: StorageLike | null, scope: AnswerScope): SavedAnswers | null {
	const saved = load(storage, scope);
	return saved && saved.attemptToken === scope.attemptToken ? saved : null;
}

export function saveAnswers(storage: StorageLike | null, scope: AnswerScope, data: Pick<SavedAnswers, 'attemptKey' | 'answers' | 'unsure' | 'index' | 'epoch' | 'rev' | 'part'>, now = Date.now()): boolean {
	if (!storage) return false;
	try {
		const record: SavedAnswers = { version: 1, attemptToken: scope.attemptToken, savedAt: now, ...data };
		storage.setItem(key(scope), JSON.stringify(record));
		return true;
	} catch {
		return false;
	}
}

export function clearAnswers(storage: StorageLike | null, scope: AnswerScope): void {
	try {
		storage?.removeItem(key(scope));
	} catch {
		// Nothing to clear.
	}
}

/** Drops what other exams left behind on a shared device long ago. */
export function dropOldAnswers(storage: Storage | null, now = Date.now()): void {
	try {
		for (const name of Object.keys(storage ?? {})) {
			if (!name.startsWith(PREFIX + ':')) continue;
			const saved = read(storage!.getItem(name));
			if (!saved || now - saved.savedAt > KEEP_MS) storage!.removeItem(name);
		}
	} catch {
		// Storage is blocked; saving reports that.
	}
}

interface HandIn {
	/** The last answer of practice that the server does not have yet. */
	held?: unknown;
	/** The part of a test in two parts the answers were given in. */
	part?: number;
	/** The clock hands in, not the student. */
	timeOver?: boolean;
}

/** The body of a submission. */
export const answersBody = (scope: AnswerScope, noId: string, answers: Answer[], { held, part, timeOver }: HandIn = {}): string =>
	JSON.stringify({ attempt_token: scope.attemptToken, no_id: noId, answers, ...(held ? { held } : {}), ...(part ? { part } : {}), ...(timeOver ? { time_over: true } : {}) });
