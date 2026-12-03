<script lang="ts">
	import { onMount } from 'svelte';
	import { apiRequest } from '#lib/api/client.js';
	import { toastState } from '#lib/stores/toast.svelte.js';
	import type { ItemDifficultyAnalysis } from '#lib/types/api.js';
	import { getErrorMessage } from '#lib/utils/errors.js';
	import EmptyState from '#lib/components/ui/EmptyState.svelte';
	import Select, { type SelectOption } from '#lib/components/ui/Select.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';
	import StatusBadge, { type StatusTone } from '#lib/components/ui/StatusBadge.svelte';

	let loading = $state(true);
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
		try {
			const res = await apiRequest<ItemDifficultyAnalysis[]>('/admin/results/item-analysis');
			items = Array.isArray(res.data) ? res.data : [];
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Gagal memuat analisis butir soal.'));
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
			<p class="t-sm mt-1 text-[var(--text-muted)]">
				Tingkat daya serap dan klasifikasi kesukaran tiap butir soal dari seluruh hasil ujian terkumpul.
			</p>
		</div>
		<div class="w-full sm:w-64">
			<Select label="Filter paket soal" options={packageOptions} bind:value={selectedPackage} />
		</div>
	</div>

	{#if loading}
		<Spinner label="Menghitung statistik butir soal..." />
	{:else if filteredItems.length === 0}
		<div class="rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface)] shadow-[var(--shadow-card)]">
			<EmptyState
				icon="bar-chart"
				title="Belum ada data analisis"
				description="Statistik butir soal muncul otomatis setelah peserta mengirimkan hasil ujian."
			/>
		</div>
	{:else}
		<section class="grid grid-cols-1 divide-y divide-[var(--border-default)] overflow-hidden rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface)] shadow-[var(--shadow-card)] sm:grid-cols-3 sm:divide-x sm:divide-y-0">
			<div class="px-5 py-4">
				<p class="t-sm text-[var(--text-muted)]">Rata-rata ketepatan</p>
				<p class="t-section tabular mt-1 text-[var(--accent)]">{summary.avg.toFixed(1)}%</p>
			</div>
			<div class="px-5 py-4">
				<p class="t-sm text-[var(--text-muted)]">Soal kategori sukar (&lt; 50%)</p>
				<p class="t-section tabular mt-1 text-[var(--status-danger)]">{summary.hard}</p>
			</div>
			<div class="px-5 py-4">
				<p class="t-sm text-[var(--text-muted)]">Soal kategori mudah (&ge; 70%)</p>
				<p class="t-section tabular mt-1 text-[var(--status-success)]">{summary.easy}</p>
			</div>
		</section>

		<section class="overflow-hidden rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface)] shadow-[var(--shadow-card)]">
			<div class="overflow-x-auto">
				<table class="w-full border-collapse text-left">
					<thead>
						<tr class="border-b border-[var(--border-default)] bg-[var(--bg-subtle)]/50 text-[var(--text-muted)]">
							<th class="t-sm px-5 py-2.5 font-medium">Kode</th>
							<th class="t-sm px-4 py-2.5 font-medium">Pertanyaan</th>
							<th class="t-sm px-4 py-2.5 font-medium">Benar / Total</th>
							<th class="t-sm px-4 py-2.5 font-medium">Daya serap</th>
							<th class="t-sm px-5 py-2.5 font-medium">Klasifikasi</th>
						</tr>
					</thead>
					<tbody class="divide-y divide-[var(--border-default)]">
						{#each filteredItems as q (`${q.soal_package_id}-${q.question_id}`)}
							<tr class="ui-transition hover:bg-[var(--bg-subtle)]/45">
								<td class="t-dense tabular px-5 py-2.5 font-medium text-[var(--text-primary)]">{q.question_id}</td>
								<td class="t-dense max-w-md px-4 py-2.5 text-[var(--text-secondary)]">
									<div class="line-clamp-2">{q.question_text}</div>
								</td>
								<td class="t-dense tabular px-4 py-2.5 text-[var(--text-secondary)]">
									{q.correct_count} / {q.total_attempts}
								</td>
								<td class="t-dense tabular px-4 py-2.5 font-semibold text-[var(--text-primary)]">
									{q.success_rate.toFixed(1)}%
								</td>
								<td class="px-5 py-2.5">
									<StatusBadge tone={difficultyTone(q.difficulty_classification)}>
										{q.difficulty_classification}
									</StatusBadge>
								</td>
							</tr>
						{/each}
					</tbody>
				</table>
			</div>
		</section>
	{/if}
</div>
