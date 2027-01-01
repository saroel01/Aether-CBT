import { SvelteMap } from 'svelte/reactivity';

/** How often a recording was started, and where it stands in seconds. 0 is not running. */
export interface Played { times: number; at: number }

/** Pictures, sounds and videos of the questions, as addresses the browser can show. */
export class QuestionFiles {
	#urls = new SvelteMap<number, string>();
	#failed = new SvelteMap<number, true>();
	#loading = new Map<number, Promise<void>>();
	#abort = new AbortController();
	#store: string | undefined;
	#played = new SvelteMap<string, Played>();
	#fetch: (file: number, signal: AbortSignal) => Promise<string>;

	/** fetch returns an object URL for a file; it is called once per file until it succeeds.
	 * store names where this device remembers how often a recording was played, so that
	 * loading the page again does not give it back. */
	constructor(fetch: (file: number, signal: AbortSignal) => Promise<string>, store?: string) {
		this.#fetch = fetch;
		this.#store = store;
		try {
			if (store) for (const [k, v] of Object.entries(JSON.parse(localStorage.getItem(store) ?? '{}') as Record<string, Played>)) this.#played.set(k, v);
		} catch { /* a device without storage counts until the page is loaded again */ }
	}

	played = (key: string): Played => this.#played.get(key) ?? { times: 0, at: 0 };
	setPlayed(key: string, played: Played): void {
		this.#played.set(key, played);
		try { if (this.#store) localStorage.setItem(this.#store, JSON.stringify(Object.fromEntries(this.#played))); } catch { /* see above */ }
	}

	url = (file: number): string => this.#urls.get(file) ?? '';
	failed = (file: number): boolean => this.#failed.has(file);

	load(file: number): Promise<void> {
		if (this.#urls.has(file)) return Promise.resolve();
		const running = this.#loading.get(file);
		if (running) return running;
		const job = this.#fetch(file, this.#abort.signal).then(url => {
			if (this.#abort.signal.aborted) return URL.revokeObjectURL(url);
			this.#failed.delete(file);
			this.#urls.set(file, url);
		}).catch(() => {
			if (!this.#abort.signal.aborted) this.#failed.set(file, true);
		}).finally(() => this.#loading.delete(file));
		this.#loading.set(file, job);
		return job;
	}

	/** Loads files a few at a time, so that a class of phones does not flood the Wi-Fi. */
	async loadAll(files: number[]): Promise<boolean> {
		const queue = [...files];
		const worker = async () => {
			for (let next = queue.shift(); next !== undefined && !this.#abort.signal.aborted; next = queue.shift()) await this.load(next);
		};
		await Promise.all([worker(), worker(), worker()]);
		return files.every(f => this.#urls.has(f));
	}

	close(): void {
		this.#abort.abort();
		for (const url of this.#urls.values()) URL.revokeObjectURL(url);
	}
}
