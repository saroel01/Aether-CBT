<script lang="ts">
	import { untrack } from 'svelte';
	import { apiRequest } from '#lib/api/client.js';
	import Button from '#lib/components/ui/Button.svelte';
	import Input from '#lib/components/ui/Input.svelte';
	import Modal from '#lib/components/ui/Modal.svelte';
	import Select from '#lib/components/ui/Select.svelte';
	import { getErrorMessage } from '#lib/utils/errors.js';
	import { classChoices, copyName, termLabel, type Group } from '#lib/utils/teaching.js';
	import ClassPicker from './ClassPicker.svelte';

	const { path, name: original, targets, onclose }: {
		path: string;
		name: string;
		/** The semesters the copy can be for, the latest first. */
		targets: Group[];
		onclose: (saved: boolean) => void;
	} = $props();
	/** A single class needs no choosing. */
	const only = (g?: Group): number[] => (g?.classes.length === 1 ? [g.classes[0]!.id] : []);
	let name = $state(untrack(() => copyName(original, targets.flatMap((g) => g.packages.map((p) => p.nama)))));
	let key = $state(untrack(() => targets[0]?.key ?? ''));
	let selected = $state<number[]>(untrack(() => only(targets[0])));
	let busy = $state(false);
	let issue = $state('');
	const target = $derived(targets.find((g) => g.key === key));
	const choices = $derived(target ? classChoices(target, []) : []);

	async function save(e: SubmitEvent): Promise<void> {
		e.preventDefault();
		if (busy || !selected.length || !name.trim()) return;
		busy = true;
		issue = '';
		try {
			await apiRequest(path + '/copy', { method: 'POST', body: { name: name.trim(), assignment_ids: selected } });
			onclose(true);
		} catch (err) { issue = getErrorMessage(err, 'Soal belum disalin. Coba lagi.'); }
		finally { busy = false; }
	}
</script>

<Modal open title="Salin soal" onclose={() => onclose(false)} closeOnBackdrop={!busy}>
	<form id="copy-package" class="grid gap-field" onsubmit={save}>
		<p class="t-body text-[var(--text-secondary)]">Salinannya berdiri sendiri: kisi-kisinya ikut terbawa dan soalnya masih bisa diganti. Soal asli dan nilainya tidak berubah.</p>
		<Input label="Nama salinan" bind:value={name} maxlength={120} required disabled={busy} />
		{#if targets.length > 1}
			<Select label="Semester" bind:value={key} onchange={() => (selected = only(target))} disabled={busy}
				options={targets.map((g) => ({ value: g.key, label: termLabel(g.scope) }))} />
		{/if}
		<ClassPicker {choices} bind:selected disabled={busy} legend="Kelas yang memakai salinan ini" />
		{#if issue}<p role="alert" class="t-sm text-[var(--status-danger)]">{issue}</p>{/if}
	</form>
	{#snippet footer()}
		<Button variant="secondary" size="sm" disabled={busy} onclick={() => onclose(false)}>Batal</Button>
		<Button size="sm" type="submit" form="copy-package" loading={busy} disabled={!selected.length || !name.trim()}>Salin soal</Button>
	{/snippet}
</Modal>
