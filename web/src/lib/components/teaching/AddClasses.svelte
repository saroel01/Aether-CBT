<script lang="ts">
	import { apiRequest } from '#lib/api/client.js';
	import Button from '#lib/components/ui/Button.svelte';
	import Modal from '#lib/components/ui/Modal.svelte';
	import { getErrorMessage } from '#lib/utils/errors.js';
	import type { ClassChoice } from '#lib/utils/teaching.js';
	import ClassPicker from './ClassPicker.svelte';

	const { path, name, choices, onclose }: { path: string; name: string; choices: ClassChoice[]; onclose: (added: boolean) => void } = $props();
	let selected = $state<number[]>([]);
	let busy = $state(false);
	let issue = $state('');

	async function save() {
		busy = true;
		issue = '';
		try {
			await apiRequest(path + '/classes', { method: 'POST', body: { assignment_ids: selected } });
			onclose(true);
		} catch (e) { issue = getErrorMessage(e); }
		finally { busy = false; }
	}
</script>

<Modal open title="Tambah kelas" onclose={() => onclose(false)}>
	<div class="grid gap-field">
		<p class="t-body font-semibold">{name}</p>
		<ClassPicker {choices} bind:selected disabled={busy} legend="Kelas yang ikut memakai soal ini" />
		{#if issue}<p role="alert" class="t-sm text-[var(--status-danger)]">{issue}</p>{/if}
	</div>
	{#snippet footer()}
		<Button variant="secondary" size="sm" disabled={busy} onclick={() => onclose(false)}>Batal</Button>
		<Button size="sm" loading={busy} disabled={!selected.length} onclick={save}>Tambah kelas</Button>
	{/snippet}
</Modal>
