import { SvelteMap } from 'svelte/reactivity';

/** Pictures, sounds and videos of the questions, as addresses the browser can show. */
export class QuestionFiles {
	#urls = new SvelteMap<number, string>();
	#failed = new SvelteMap<number, true>();
	#loading = new Map<number, Promise<void>>();
	#abort = new AbortController();
	#fetch: (file: number, signal: AbortSignal) => Promise<string>;

	/** fetch returns an object URL for a file; it is called once per file until it succeeds. */
	constructor(fetch: (file: number, signal: AbortSignal) => Promise<string>) {
		this.#fetch = fetch;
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
