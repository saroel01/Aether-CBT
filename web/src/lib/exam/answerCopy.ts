// Sends the answers of a running exam to the server every few seconds, so that another
// device can go on and a dead one costs nothing. The device keeps working without it.
import type { Answer } from './sheet.js';

/** The state of the answer sheet. epoch counts the devices of an attempt, rev the changes on one of them. */
export interface AnswerState {
	epoch: number;
	rev: number;
	answers: Answer[];
	unsure: boolean[];
	index: number;
}

/** saved: kept. retry: not now. pause: not before the next change. stop: another device took over. */
export type CopyOutcome = 'saved' | 'retry' | 'pause' | 'stop';
export type CopyResult = { outcome: 'saved'; rev: number } | { outcome: Exclude<CopyOutcome, 'saved'> };

export function copyOutcome(status: number): CopyOutcome {
	if (status >= 200 && status < 300) return 'saved';
	if (status === 409) return 'stop';
	return status === 408 || status === 429 || status >= 500 ? 'retry' : 'pause';
}

/** The newest answers, from this device or from the server. */
export function newestAnswers(device: AnswerState | null, server: AnswerState | null): (AnswerState & { from: 'device' | 'server' }) | null {
	if (server && (!device || server.epoch > device.epoch || (server.epoch === device.epoch && server.rev > device.rev))) return { from: 'server', ...server };
	return device ? { from: 'device', ...device } : null;
}

/** How often recordings were played, as the server holds it. */
export function readPlays(value: unknown): Record<string, { times: number; at: number }> {
	const plays = (value as { plays?: unknown } | null | undefined)?.plays;
	if (typeof plays !== 'object' || plays === null) return {};
	return Object.fromEntries(Object.entries(plays as Record<string, { times?: unknown; at?: unknown }>)
		.flatMap(([k, v]) => (typeof v?.times === 'number' && typeof v.at === 'number' ? [[k, { times: v.times, at: v.at }]] : [])));
}

const count = (v: unknown): number => (typeof v === 'number' && Number.isInteger(v) && v > 0 ? v : 0);

/** The copy that came with the questions, or null when it does not fit them. */
export function readServerCopy(value: unknown, questions: number): AnswerState | null {
	if (typeof value !== 'object' || value === null) return null;
	const v = value as Record<string, unknown>;
	if (!Array.isArray(v.answers) || v.answers.length !== questions || !v.answers.every(a => typeof a === 'object' && a !== null)) return null;
	return {
		epoch: count(v.epoch), rev: count(v.rev), answers: v.answers as Answer[],
		unsure: Array.isArray(v.unsure) ? v.unsure.map(Boolean) : [], index: count(v.index)
	};
}

interface Options<T> {
	/** The number of the last change on this page. */
	current: () => number;
	/** Sends the answers as they are now; leaving is true when the page may be closing. */
	send: (rev: number, leaving: boolean) => Promise<CopyResult>;
	/** A second page of this device got ahead. What is on this page counts, so it moves past it. */
	behind: (held: number) => void;
	failing: (failing: boolean) => void;
	later: (run: () => void, ms: number) => T;
	cancel: (timer: T) => void;
	random?: () => number;
}

export interface AnswerCopier {
	changed: () => void;
	connected: () => void;
	flush: () => void;
	stop: () => void;
}

export function createAnswerCopy<T>({ current, send, behind, failing, later, cancel, random = Math.random }: Options<T>): AnswerCopier {
	let timer: { id: T } | null = null;
	let sentRev = 0, fails = 0;
	let dirty = false, busy = false, stopped = false;

	function clear(): void {
		if (timer) cancel(timer.id);
		timer = null;
	}
	function plan(ms: number): void {
		clear();
		if (!stopped) timer = { id: later(() => { timer = null; void go(false); }, ms) };
	}
	/** Not every device of a room at the same moment. */
	const soon = (): number => 8_000 + random() * 4_000;

	async function go(leaving: boolean): Promise<void> {
		if (stopped || busy || !dirty) return;
		clear();
		busy = true;
		const rev = current();
		const result = await send(rev, leaving).catch((): CopyResult => ({ outcome: 'retry' }));
		busy = false;
		if (stopped) return;
		switch (result.outcome) {
			case 'stop':
				stop();
				break;
			case 'pause':
				fails = 0;
				sentRev = rev;
				dirty = current() > rev;
				failing(false);
				if (dirty) plan(soon());
				break;
			case 'saved':
				fails = 0;
				failing(false);
				if (result.rev > rev) behind(result.rev);
				sentRev = Math.max(rev, result.rev);
				dirty = current() > sentRev;
				if (dirty) plan(soon());
				break;
			default:
				fails++;
				failing(true);
				plan(Math.min(60_000, 10_000 * 1.6 ** (fails - 1)) * (0.8 + random() * 0.4));
		}
	}
	function stop(): void {
		stopped = true;
		dirty = false;
		failing(false);
		clear();
	}

	return {
		changed() {
			if (stopped || current() <= sentRev) return;
			dirty = true;
			if (!busy && !timer) plan(soon());
		},
		connected() {
			if (dirty && !busy && fails) plan(random() * 3_000);
		},
		flush() { void go(true); },
		stop
	};
}
