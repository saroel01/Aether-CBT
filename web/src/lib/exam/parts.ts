// A test in two parts. Part 1 is handed in once; the server then chooses the questions of Part 2.
import type { Answer } from './sheet.js';

export interface ExamPart {
	part: 1 | 2;
	/** Place of the first question that can still be answered. */
	from: number;
	/** Questions of the whole test. */
	total: number;
}

export function readPart(value: unknown): ExamPart | undefined {
	const v = value as Partial<ExamPart> | null | undefined;
	return v && (v.part === 1 || v.part === 2) && Number.isInteger(v.from) && Number.isInteger(v.total) ? { part: v.part, from: v.from!, total: v.total! } : undefined;
}

/** Part 2 came, and the student has done nothing in it yet. */
export const isFresh = (part: ExamPart | undefined, index: number, answers: Answer[], unsure: boolean[]): boolean =>
	part?.part === 2 && index <= part.from && !unsure.slice(part.from).some(Boolean)
	&& !answers.slice(part.from).some(a => Object.values(a ?? {}).some(v => (Array.isArray(v) ? v.length > 0 : v !== undefined && v !== '')));

/** done: the server has Part 1. later: no answer yet. refused: this page may not hand it in now. */
export type PartOutcome = 'done' | 'later' | 'refused';
export function partOutcome(status: number): PartOutcome {
	// 412: another page of this student handed it in before.
	if ((status >= 200 && status < 300) || status === 412) return 'done';
	return status === 408 || status === 429 || status >= 500 ? 'later' : 'refused';
}

interface Options<T> {
	/** Hands in Part 1 and gives the status of the answer. */
	send: () => Promise<number>;
	settled: (outcome: 'done' | 'refused') => void;
	later: (run: () => void, ms: number) => T;
	cancel: (timer: T) => void;
}

/** Tries again until the server has answered. The same answers can be sent as often as needed. */
export function closePart<T>({ send, settled, later, cancel }: Options<T>): { again: () => void; stop: () => void } {
	let timer: { id: T } | null = null;
	let busy = false, over = false, fails = 0;
	const clear = (): void => {
		if (timer) cancel(timer.id);
		timer = null;
	};
	async function go(): Promise<void> {
		if (busy || over) return;
		clear();
		busy = true;
		const outcome = await send().then(partOutcome, (): PartOutcome => 'later');
		busy = false;
		if (over) return;
		if (outcome === 'later') {
			timer = { id: later(() => void go(), Math.min(15_000, 2_000 * 1.5 ** fails++)) };
			return;
		}
		over = true;
		settled(outcome);
	}
	void go();
	return {
		again: () => void go(),
		stop() {
			over = true;
			clear();
		}
	};
}
