<script lang="ts">
	import { onMount } from 'svelte';
	import { apiPicture, apiRequest } from '#lib/api/client.js';
	import { QuestionFiles } from '#lib/exam/files.svelte.js';
	import type { Answer, Sheet } from '#lib/exam/sheet.js';
	import { getErrorMessage } from '#lib/utils/errors.js';
	import { lockBodyScroll } from '#lib/utils/platform.js';
	import Button from '#lib/components/ui/Button.svelte';
	import Icon from '#lib/components/ui/Icon.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';
	import CrafterExam, { type CrafterSheet } from './CrafterExam.svelte';

	const { path, name, animate, onclose }: {
		/** Address of the question package. */
		path: string;
		name: string;
		animate: boolean;
		onclose: () => void;
	} = $props();

	let box = $state<HTMLDialogElement>();
	let data = $state.raw<{ sheet: Sheet; crafter?: CrafterSheet }>();
	let issue = $state('');
	let answers = $state<Answer[]>([]);
	let unsure = $state<boolean[]>([]);
	let index = $state(0);
	const files = new QuestionFiles((file, signal) => apiPicture(`${path}/sample/files/${file}`, signal));

	async function load(): Promise<void> {
		issue = '';
		try {
			const got = (await apiRequest<{ sheet: Sheet; crafter?: CrafterSheet }>(`${path}/sample`)).data;
			if (!got.crafter) throw new Error('no screen');
			answers = got.sheet.questions.map(() => ({}));
			unsure = got.sheet.questions.map(() => false);
			data = { sheet: got.sheet, crafter: { ...got.crafter, animate } };
			void files.loadAll(got.crafter.files);
		} catch (e) { issue = getErrorMessage(e, 'Contoh tampilan belum dapat dimuat.'); }
	}

	onMount(() => {
		const unlock = lockBodyScroll();
		box?.showModal();
		void load();
		return () => { unlock(); files.close(); };
	});
</script>

<dialog bind:this={box} aria-label="Contoh tampilan {name}" {onclose}>
	<header>
		<p class="t-sm min-w-0 truncate"><strong class="font-semibold">Contoh tampilan siswa</strong><span class="max-sm:hidden">, {name}</span></p>
		<Button size="sm" variant="secondary" onclick={() => box?.close()}><Icon name="x" size={16} />Tutup</Button>
	</header>
	<div class="relative min-h-0">
		{#if data?.crafter && !issue}
			<CrafterExam crafter={data.crafter} sheet={data.sheet} {files} student="Nama siswa" {answers} {unsure} {index}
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
