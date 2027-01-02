<script lang="ts">
	import { onMount } from 'svelte';
	import { apiPicture, apiRequest } from '#lib/api/client.js';
	import { QuestionFiles } from '#lib/exam/files.svelte.js';
	import type { Answer, Sheet } from '#lib/exam/sheet.js';
	import { ApiError, getErrorMessage } from '#lib/utils/errors.js';
	import { lockBodyScroll } from '#lib/utils/platform.js';
	import Button from '#lib/components/ui/Button.svelte';
	import Icon from '#lib/components/ui/Icon.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';
	import type { StepEvent, StepReply } from '#lib/exam/steps.js';
	import CrafterExam, { type CrafterSheet, type StepSheet } from './CrafterExam.svelte';

	const { path, name, animate, onclose }: {
		/** Address of the question package. */
		path: string;
		name: string;
		animate: boolean;
		onclose: () => void;
	} = $props();

	let box = $state<HTMLDialogElement>();
	let data = $state.raw<{ sheet: Sheet; crafter?: CrafterSheet; steps?: StepSheet }>();
	let closed = false;
	let issue = $state('');
	let answers = $state<Answer[]>([]);
	let unsure = $state<boolean[]>([]);
	let index = $state(0);
	const files = new QuestionFiles((file, signal) => apiPicture(`${path}/sample/files/${file}`, signal));

	async function load(): Promise<void> {
		issue = '';
		try {
			const got = (await apiRequest<{ sheet: Sheet; crafter?: CrafterSheet; steps?: string }>(`${path}/sample`)).data;
			if (got.steps) {
				data = { sheet: got.sheet, steps: await practice(got.steps) };
				return;
			}
			if (!got.crafter) throw new Error('no screen');
			answers = got.sheet.questions.map(() => ({}));
			unsure = got.sheet.questions.map(() => false);
			data = { sheet: got.sheet, crafter: { ...got.crafter, animate } };
			void files.loadAll(got.crafter.files);
		} catch (e) { issue = getErrorMessage(e, 'Contoh tampilan belum dapat dimuat.'); }
	}

	/** The server keeps nothing of a sample: it plays all that was done so far again each time. */
	async function practice(code: string): Promise<StepSheet> {
		const began = Date.now();
		let done: { at: number; event: StepEvent; save?: boolean }[] = [];
		const play = async (events: typeof done) => (await apiRequest<{ kept: 0 | 1 | 2; reply: unknown }>(`${path}/sample/steps`, {
			method: 'POST', body: { code, events: events.map(({ at, event }) => ({ at, event })) }
		})).data;
		const step = async (event: StepEvent): Promise<StepReply> => {
			const events = [...done, { at: Date.now() - began, event }];
			let got: Awaited<ReturnType<typeof play>> | undefined;
			while (!got) {
				try {
					got = await play(events);
				} catch (e) {
					if (closed || (e instanceof ApiError && e.status >= 400 && e.status < 500)) throw e;
					await new Promise((done) => setTimeout(done, 1500));
				}
			}
			const { kept, reply } = got;
			// Of what was typed only the newest matters.
			if (kept) done = [...(kept === 1 && done.at(-1)?.save ? done.slice(0, -1) : done), { ...events.at(-1)!, save: kept === 1 }];
			return { next: 1, reply };
		};
		return { start: { next: 1, reply: (await play([])).reply }, animate, step, hold: () => {}, done: () => {}, close: () => box?.close() };
	}

	onMount(() => {
		const unlock = lockBodyScroll();
		box?.showModal();
		void load();
		return () => { closed = true; unlock(); files.close(); };
	});
</script>

<dialog bind:this={box} aria-label="Contoh tampilan {name}" {onclose}>
	<header>
		<p class="t-sm min-w-0 truncate"><strong class="font-semibold">Contoh tampilan siswa</strong><span class="max-sm:hidden">, {name}</span></p>
		<Button size="sm" variant="secondary" onclick={() => box?.close()}><Icon name="x" size={16} />Tutup</Button>
	</header>
	<div class="relative min-h-0">
		{#if (data?.crafter || data?.steps) && !issue}
			<CrafterExam crafter={data.crafter} steps={data.steps} sheet={data.sheet} {files} student="Nama siswa" {answers} {unsure} {index}
				onanswer={(i, answer) => (answers[i] = answer)} onunsure={(i) => (unsure[i] = !unsure[i])} onmove={(i) => (index = i)}
				online reconnected={false} timeDelayed={false} saved copied blocked={false} canFinish onfinish={() => box?.close()}
				sample="Contoh, jawaban tidak disimpan" onfail={() => (issue = 'Contoh tampilan tidak dapat dibuka di peramban ini.')} />
		{:else if issue}
			<div class="grid h-full place-content-center justify-items-center gap-4 p-6 text-center" role="alert">
				<p class="t-body">{issue}</p>
				<Button variant="secondary" onclick={() => { data = undefined; void load(); }}>Coba lagi</Button>
			</div>
		{:else}<Spinner label="Memuat contoh…" />{/if}
	</div>
</dialog>

<style>
	dialog { width: 100vw; height: 100dvh; max-width: none; max-height: none; margin: 0; padding: 0; border: 0; overflow: hidden; background: var(--bg-surface); color: var(--text-primary); }
	dialog[open] { display: grid; grid-template: auto minmax(0, 1fr) / minmax(0, 1fr); }
	header { display: flex; align-items: center; justify-content: space-between; gap: 1rem; padding: .375rem .75rem .375rem 1rem; border-bottom: 1px solid var(--border-default); }
</style>
