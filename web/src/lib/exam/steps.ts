// The line to the server of a quiz that is given question by question. Events go one at a time
// and carry a number, so one that is sent again after a lost reply happens once.

export interface StepReply { next: number; stale?: boolean; reply: unknown }
export type StepEvent = Record<string, unknown>;
export interface StepLine {
	/** Sends one event and keeps trying. Never settles once the line is stopped. */
	step: (event: StepEvent) => Promise<StepReply>;
	stop: () => void;
}

interface Options {
	next: number;
	/** The status of the answer, 0 without one. */
	post: (n: number, event: StepEvent) => Promise<{ status: number; data?: StepReply }>;
	failing: (failing: boolean) => void;
	/** The server does not let the student go on: locked, out of time, or moved to another device. */
	refused: () => void;
	/** This page is behind, for example an old tab. It has to begin from what the server holds. */
	behind: () => void;
	wait?: (ms: number) => Promise<void>;
}

export function createStepLine({ next, post, failing, refused, behind, wait = ms => new Promise(done => setTimeout(done, ms)) }: Options): StepLine {
	let n = next, stopped = false;
	const never = new Promise<never>(() => {});

	async function step(event: StepEvent): Promise<StepReply> {
		for (let tries = 0; !stopped; tries++) {
			const { status, data } = await post(n, event).catch(() => ({ status: 0, data: undefined }));
			if (stopped) break;
			if (status >= 200 && status < 300 && data) {
				failing(false);
				if (data.stale) {
					stopped = true;
					behind();
					break;
				}
				n = data.next;
				return data;
			}
			if (status === 409 || status === 403) refused();
			if (status === 409) {
				stopped = true;
				break;
			}
			if (status === 403) {
				await wait(3000);
				continue;
			}
			if (status >= 400 && status < 500 && status !== 408 && status !== 429) throw new Error(String(status));
			failing(true);
			await wait(Math.min(8000, 800 * 1.7 ** tries));
		}
		return never;
	}
	return { step, stop: () => { stopped = true; } };
}

const heldKey = (attemptKey: string): string => 'aether_exam_step:' + attemptKey;

/** What is on the screen and not yet at the server; it survives a reload and a power cut. */
export function holdStep(storage: Storage | null, attemptKey: string, event: StepEvent | null): boolean {
	try {
		if (!storage) return false;
		if (event) storage.setItem(heldKey(attemptKey), JSON.stringify(event));
		else storage.removeItem(heldKey(attemptKey));
		return true;
	} catch {
		return false;
	}
}

export function heldStep(storage: Storage | null, attemptKey: string): StepEvent | null {
	try {
		const event = JSON.parse(storage?.getItem(heldKey(attemptKey)) ?? 'null') as StepEvent | null;
		return event && typeof event === 'object' && event.action === 'save' ? event : null;
	} catch {
		return null;
	}
}
