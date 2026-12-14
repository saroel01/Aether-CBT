<script lang="ts">
	import LoadIssue from '#lib/components/admin/LoadIssue.svelte';
	import PageWindow from '#lib/components/admin/PageWindow.svelte';
	import { onMount } from 'svelte';
	import { apiRequest } from '#lib/api/client.js';
	import type { ItemDifficultyAnalysis } from '#lib/types/api.js';
	import { getErrorMessage } from '#lib/utils/errors.js';
	import EmptyState from '#lib/components/ui/EmptyState.svelte';
	import Select, { type SelectOption } from '#lib/components/ui/Select.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';
	import StatusBadge, { type StatusTone } from '#lib/components/ui/StatusBadge.svelte';

	let loading = $state(true);
	let loadError = $state('');
	let items = $state<ItemDifficultyAnalysis[]>([]);
	let selectedPackage = $state('all');

	const packageOptions = $derived.by<ReadonlyArray<SelectOption<string>>>(() => {
		const seen = new Map<string, string>();
		for (const item of items) {
			const key = String(item.soal_package_id);
			if (!seen.has(key)) {
				seen.set(key, item.package_nama || `Paket #${item.soal_package_id}`);
			}
		}
		return [
			{ value: 'all', label: 'Semua paket soal' },
			...Array.from(seen.entries()).map(([value, label]) => ({ value, label }))
		];
	});

	const filteredItems = $derived.by(() => {
		if (selectedPackage === 'all') return items;
		return items.filter((i) => String(i.soal_package_id) === selectedPackage);
	});

	const summary = $derived.by(() => {
		const list = filteredItems;
		if (list.length === 0) return { avg: 0, hard: 0, easy: 0 };
		let sum = 0;
		let hard = 0;
		let easy = 0;
		for (const q of list) {
			sum += q.success_rate;
			if (q.success_rate < 50) hard++;
			if (q.success_rate >= 70) easy++;
		}
		return {
			avg: sum / list.length,
			hard,
			easy
		};
	});

	function difficultyTone(cls: string): StatusTone {
		if (cls.includes('Sukar')) return 'danger';
		if (cls === 'Sedang') return 'warning';
		return 'success';
	}

	async function loadAnalysis(): Promise<void> {
		loading = true;
		loadError = '';
		try {
			const res = await apiRequest<ItemDifficultyAnalysis[]>('/admin/results/item-analysis');
			items = Array.isArray(res.data) ? res.data : [];
		} catch (err: unknown) {
			loadError = getErrorMessage(err, 'Gagal memuat analisis butir soal.');
		} finally {
			loading = false;
		}
	}

	onMount(() => {
		void loadAnalysis();
	});
</script>

<svelte:head>
	<title>Analisis Butir Soal | Aether CBT</title>
</svelte:head>

<div class="flex flex-col gap-6">
	<div class="flex flex-wrap items-end justify-between gap-4">
		<div>
			<h1 class="t-section text-[var(--text-primary)]">Analisis butir soal</h1>
		</div>
		<div class="w-full sm:w-64">
			<Select label="Paket soal" options={packageOptions} bind:value={selectedPackage} />
		</div>
	</div>

	{#if loading}
		<Spinner label="Menghitung statistik butir soal..." />
	{:else if loadError}
		<LoadIssue message={loadError} retry={loadAnalysis} />
	{:else if filteredItems.length === 0}
		<div class="rounded-xl border border-[var(--border-default)] bg-[var(--bg-surface)]">
			<EmptyState
				icon="bar-chart"
				title="Belum ada data analisis"
				description="Statistik butir soal muncul otomatis setelah peserta mengirimkan hasil ujian."
			/>
		</div>
	{:else}
		<section class="grid grid-cols-1 divide-y divide-[var(--border-default)] overflow-hidden rounded-xl border border-[var(--border-default)] bg-[var(--bg-surface)] sm:grid-cols-3 sm:divide-x sm:divide-y-0">
			<div class="px-5 py-4">
				<p class="t-sm text-[var(--text-muted)]">Rata-rata jawaban benar per butir</p>
				<p class="t-section tabular mt-1 text-[var(--accent)]">{summary.avg.toFixed(1)}%</p>
			</div>
			<div class="px-5 py-4">
				<p class="t-sm text-[var(--text-muted)]">Butir dengan &lt; 50% benar</p>
				<p class="t-section tabular mt-1 text-[var(--status-danger)]">{summary.hard}</p>
			</div>
			<div class="px-5 py-4">
				<p class="t-sm text-[var(--text-muted)]">Butir dengan ≥ 70% benar</p>
				<p class="t-section tabular mt-1 text-[var(--status-success)]">{summary.easy}</p>
			</div>
		</section>

		<section class="overflow-hidden rounded-xl border border-[var(--border-default)] bg-[var(--bg-surface)]">
			<PageWindow items={filteredItems} unit="butir soal"
				placeholder="Cari kode, pertanyaan, atau paket"
				searchText={(row) => [row.question_id, row.question_text, row.package_nama].join(' ')}>
				{#snippet children(visible)}
					<div class="overflow-x-auto">
						<table aria-label="Daftar butir soal" class="w-full border-collapse text-left">
							<thead>
								<tr class="border-b border-[var(--border-default)] bg-[var(--bg-subtle)]/50 text-[var(--text-muted)]">
									<th scope="col" class="t-sm px-5 py-2.5 font-medium">Kode</th>
									<th scope="col" class="t-sm px-4 py-2.5 font-medium">Pertanyaan</th>
									<th scope="col" class="t-sm px-4 py-2.5 font-medium">Benar / Total</th>
									<th scope="col" class="t-sm px-4 py-2.5 font-medium">Daya serap</th>
									<th scope="col" class="t-sm px-5 py-2.5 font-medium">Klasifikasi</th>
								</tr>
							</thead>
							<tbody class="divide-y divide-[var(--border-default)]">
								{#each visible as q (`${q.soal_package_id}-${q.question_id}`)}
									<tr class="ui-transition hover:bg-[var(--bg-subtle)]/45">
										<td data-label="Kode" class="t-dense tabular px-5 py-2.5 font-medium text-[var(--text-primary)]">{q.question_id}</td>
										<td data-label="Pertanyaan" class="t-dense max-w-md px-4 py-2.5 text-[var(--text-secondary)]">
											<div class="whitespace-pre-wrap">{q.question_text}</div>
											{#if selectedPackage === 'all'}<p class="t-dense mt-1 text-[var(--text-muted)]">{q.package_nama}</p>{/if}
										</td>
										<td data-label="Benar / Total" class="t-dense tabular px-4 py-2.5 text-[var(--text-secondary)]">
											{q.correct_count} / {q.total_attempts}
										</td>
										<td data-label="Daya serap" class="t-dense tabular px-4 py-2.5 font-semibold text-[var(--text-primary)]">
											{q.success_rate.toFixed(1)}%
											<div class="mt-1 h-1.5 w-20 rounded bg-[var(--bg-subtle)]" aria-hidden="true">
												<div class="h-full rounded bg-[var(--accent)]" style:width={Math.max(0, Math.min(100, q.success_rate)) + '%'}></div>
											</div>
										</td>
										<td data-label="Klasifikasi" class="px-5 py-2.5">
											<StatusBadge tone={difficultyTone(q.difficulty_classification)}>
												{q.difficulty_classification}
											</StatusBadge>
										</td>
									</tr>
								{/each}
							</tbody>
						</table>
					</div>
				{/snippet}
			</PageWindow>
		</section>
	{/if}
</div>
