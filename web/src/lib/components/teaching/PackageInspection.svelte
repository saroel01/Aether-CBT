<script lang="ts">
	import { onMount } from 'svelte';
	import { apiRequest } from '#lib/api/client.js';
	import { ApiError, getErrorMessage } from '#lib/utils/errors.js';
	import { hasTags, type Blueprint } from '#lib/utils/blueprint.js';
	import { questionReadiness } from '#lib/utils/teaching.js';
	import { typeLabel } from '#lib/utils/responseAnalysis.js';
	import Button from '#lib/components/ui/Button.svelte';
	import Modal from '#lib/components/ui/Modal.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';
	import LoadIssue from '#lib/components/admin/LoadIssue.svelte';
	import PageWindow from '#lib/components/admin/PageWindow.svelte';

	const { path, name, onclose }: { path: string; name: string; onclose: () => void } = $props();
	let busy = $state(true);
	let issue = $state('');
	let data = $state.raw<Blueprint>();
	const questions = $derived(data?.questions ?? []);
	const linked = $derived(questions.filter(hasTags).length);
	const readiness = $derived(questionReadiness(questions.length, linked));

	async function inspect() {
		busy = true;
		issue = '';
		data = undefined;
		try {
			const response = await apiRequest<Blueprint>(path);
			data = response.data;
		} catch (e) {
			if (!(e instanceof ApiError && e.status === 422)) issue = getErrorMessage(e);
		} finally { busy = false; }
	}
	onMount(() => { void inspect(); });
</script>

<Modal open title="Periksa paket" size="lg" {onclose}>
	<div class="grid gap-field [overflow-wrap:anywhere]">
		<h3 class="t-body font-semibold">{name}</h3>
		{#if busy}
			<Spinner label="Memeriksa paket…" />
		{:else if issue}
			<LoadIssue message={issue} retry={inspect} />
		{:else if readiness === 'unavailable'}
			<div role="status" class="grid gap-related">
				<p class="font-medium">Daftar soal tidak terbaca</p>
				<p class="t-sm">Ekspor ulang soal dari iSpring, lalu periksa paket baru sebelum dipakai. Paket ini belum bisa dipakai untuk analisis per soal.</p>
			</div>
		{:else}
			<div role="status" class="grid gap-related">
				<p class="font-medium">{questions.length} soal terbaca</p>
				<p class="t-sm">Analisis per soal, jenis, dan grup tersedia setelah hasil ujian tercatat.</p>
				<p class="t-sm">{readiness === 'mapped'
					? linked + ' soal memiliki isian kisi-kisi.'
					: 'Kisi-kisi opsional jika ingin mengelompokkan hasil berdasarkan materi atau tujuan pembelajaran.'}</p>
			</div>
			<div class="rounded-lg border border-[var(--border-default)]">
				<PageWindow items={questions} unit="soal" size={5} placeholder="Cari soal atau grup"
					searchText={q => [q.bank_position, q.question_text, q.group_name].join(' ')}>
					{#snippet children(rows)}
						<ol class="divide-y divide-[var(--border-default)]">
							{#each rows as q (q.question_id)}
								<li class="grid gap-label p-field">
									<p class="t-sm text-[var(--text-secondary)]">Soal {q.bank_position} · {typeLabel(q.question_type)}{q.group_name ? ' · ' + q.group_name : ''}</p>
									<p class="t-sm whitespace-pre-wrap">{q.question_text || 'Soal tanpa teks'}</p>
								</li>
							{/each}
						</ol>
					{/snippet}
				</PageWindow>
			</div>
		{/if}
	</div>
	{#snippet footer()}
		<Button variant="secondary" size="sm" onclick={onclose}>Tutup</Button>
	{/snippet}
</Modal>
