<script lang="ts">
	import { onMount } from 'svelte';
	import { apiRequest } from '#lib/api/client.js';
	import LoadIssue from '#lib/components/admin/LoadIssue.svelte';
	import Button from '#lib/components/ui/Button.svelte';
	import Modal from '#lib/components/ui/Modal.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';
	import { getErrorMessage } from '#lib/utils/errors.js';
	import { formatDateTime } from '#lib/utils/format.js';

	interface Entry { action: 'upload' | 'copy' | 'replace' | 'share'; actor_role: string; actor_name: string; at: string; class_name?: string; source_name?: string }
	const { path, name, onclose }: { path: string; name: string; onclose: () => void } = $props();
	const verbs = { upload: 'Soal diunggah', copy: 'Soal disalin', replace: 'Soal diganti', share: 'Kelas ditambahkan' };
	let entries = $state.raw<Entry[]>();
	let issue = $state('');

	async function load() {
		issue = '';
		try { entries = (await apiRequest<Entry[]>(path + '/history')).data ?? []; }
		catch (e) { issue = getErrorMessage(e); }
	}
	onMount(() => { void load(); });
</script>

<Modal open title="Riwayat soal" {onclose}>
	<p class="t-body mb-field font-semibold">{name}</p>
	{#if issue}
		<LoadIssue message={issue} retry={load} />
	{:else if !entries}
		<Spinner label="Memuat riwayat…" />
	{:else}
		<ol class="divide-y divide-[var(--border-default)]">
			{#each entries as e, i (i)}
				<li class="py-2.5">
					<p class="t-body font-medium">{verbs[e.action]}{e.source_name ? ' dari ' + e.source_name : ''}{e.class_name ? ': ' + e.class_name : ''}</p>
					<p class="t-sm text-[var(--text-muted)]">{e.actor_name || 'Admin'}{e.actor_role === 'teacher' ? '' : ' (admin)'}, {formatDateTime(e.at)}</p>
				</li>
			{/each}
		</ol>
	{/if}
	{#snippet footer()}<Button variant="secondary" size="sm" onclick={onclose}>Tutup</Button>{/snippet}
</Modal>
