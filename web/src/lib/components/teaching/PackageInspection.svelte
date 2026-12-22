<script lang="ts">
	import { onMount } from 'svelte';
	import { apiRequest } from '#lib/api/client.js';
	import { ApiError, getErrorMessage } from '#lib/utils/errors.js';
	import { hasTags, type Blueprint } from '#lib/utils/blueprint.js';
	import { questionReadiness } from '#lib/utils/teaching.js';
	import type { PackageCheck } from '#lib/utils/packageCheck.js';
	import { typeLabel } from '#lib/utils/responseAnalysis.js';
	import Button from '#lib/components/ui/Button.svelte';
	import Icon from '#lib/components/ui/Icon.svelte';
	import Modal from '#lib/components/ui/Modal.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';
	import CheckReport from './CheckReport.svelte';
	import LoadIssue from '#lib/components/admin/LoadIssue.svelte';
	import PageWindow from '#lib/components/admin/PageWindow.svelte';

	const { path, name, onclose, onchecked, onblueprint }: { path: string; name: string; onclose: () => void; onchecked?: () => void; onblueprint?: () => void } = $props();
	let busy = $state(true);
	let issue = $state('');
	let listed = $state(false);
	let data = $state.raw<Blueprint>();
	let report = $state.raw<PackageCheck>();
	const questions = $derived(data?.questions ?? []);
	const linked = $derived(questions.filter(hasTags).length);
	const readiness = $derived(questionReadiness(questions.length, linked));

	async function inspect() {
		busy = true;
		issue = '';
		data = undefined;
		report = undefined;
		try {
			const check = await apiRequest<PackageCheck>(path + '/check', { method: 'POST', timeoutMs: 60_000 });
			report = check.data;
			onchecked?.();
			const response = await apiRequest<Blueprint>(path + '/blueprint');
			data = response.data;
		} catch (e) {
			// 422: the package has no readable question bank, which the report already explains.
			if (!(e instanceof ApiError && e.status === 422)) issue = getErrorMessage(e);
		} finally { busy = false; }
	}
	onMount(() => { void inspect(); });
</script>

<Modal open title="Hasil pemeriksaan" size="lg" {onclose}>
	<div class="grid min-w-0 grid-cols-1 gap-field [overflow-wrap:anywhere]">
		{#if busy}
			<p class="t-body font-semibold">{name}</p>
			<Spinner label="Memeriksa kunci, nilai, dan gambar…" />
		{:else}
			{#if report}<CheckReport {report} {name} />{/if}
			{#if issue}
				<LoadIssue message={issue} retry={inspect} />
			{:else if readiness === 'unavailable'}
				<p class="t-sm text-[var(--text-secondary)]">Daftar soal tidak terbaca, jadi paket ini belum bisa dipakai untuk analisis per soal.</p>
			{:else}
				<button type="button" class="t-sm flex min-h-9 w-fit items-center gap-1.5 font-medium text-[var(--accent)] hover:underline"
					aria-expanded={listed} onclick={() => listed = !listed}>
					{listed ? 'Sembunyikan' : 'Lihat'} daftar soal ({questions.length})
					<Icon name="chevron-down" size={16} class="ui-transition {listed ? 'rotate-180' : ''}" />
				</button>
				{#if listed}
					<p class="t-sm text-[var(--text-secondary)]">{readiness === 'mapped'
						? linked + ' soal memiliki isian kisi-kisi.'
						: 'Kisi-kisi opsional jika ingin mengelompokkan hasil berdasarkan materi atau tujuan pembelajaran.'}</p>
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
			{/if}
		{/if}
	</div>
	{#snippet footer()}
		<Button variant="secondary" size="sm" onclick={onclose}>Tutup</Button>
		{#if onblueprint && readiness !== 'unavailable'}<Button size="sm" disabled={busy} onclick={onblueprint}>Isi kisi-kisi</Button>{/if}
	{/snippet}
</Modal>
