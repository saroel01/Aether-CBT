<script lang="ts">
	import LoadIssue from '#lib/components/admin/LoadIssue.svelte';
	import PageWindow from '#lib/components/admin/PageWindow.svelte';
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { apiDownloadBlob, apiRequest } from '#lib/api/client.js';
	import { toastState } from '#lib/stores/toast.svelte.js';
	import type { ClassRoom, EssayAnswer, GradeEssayResponse, Subject } from '#lib/types/api.js';
	import { getErrorMessage } from '#lib/utils/errors.js';
	import Button from '#lib/components/ui/Button.svelte';
	import EmptyState from '#lib/components/ui/EmptyState.svelte';
	import Icon from '#lib/components/ui/Icon.svelte';
	import SegmentedControl, { type SegmentOption } from '#lib/components/ui/SegmentedControl.svelte';
	import Select, { type SelectOption } from '#lib/components/ui/Select.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';

	type ExportFormat = 'xlsx' | 'pdf' | 'csv';

	let loading = $state(true);
	let loadError = $state('');
	let essays = $state<EssayAnswer[]>([]);
	let classes = $state<ClassRoom[]>([]);
	let subjects = $state<Subject[]>([]);
	let filterKelasId = $state<number>(0);
	let filterMapelId = $state<number>(0);
	let filterNoId = $state<string>('');
	let filterResultId = $state('');
	let requestNumber = 0;
	let exportFormat = $state<ExportFormat>('xlsx');
	let exporting = $state(false);

	let draftScores = $state<Record<number, string>>({});
	let savingDetailId = $state<number | null>(null);

	const formatOptions: ReadonlyArray<SegmentOption<ExportFormat>> = [
		{ value: 'xlsx', label: 'Excel' },
		{ value: 'pdf', label: 'PDF' },
		{ value: 'csv', label: 'CSV' }
	];

	const classOptions = $derived<ReadonlyArray<SelectOption<number>>>([
		{ value: 0, label: 'Semua kelas' },
		...classes.map((c) => ({ value: c.id, label: c.nama_kelas }))
	]);

	const subjectOptions = $derived<ReadonlyArray<SelectOption<number>>>([
		{ value: 0, label: 'Semua mata pelajaran' },
		...subjects.map((s) => ({ value: s.id, label: s.nama_mapel }))
	]);

	async function loadFiltersAndEssays(): Promise<void> {
		loading = true;
		loadError = '';
		try {
			const [clRes, mpRes] = await Promise.all([
				apiRequest<ClassRoom[]>('/classes'),
				apiRequest<Subject[]>('/mapel')
			]);
			classes = Array.isArray(clRes.data) ? clRes.data : [];
			subjects = Array.isArray(mpRes.data) ? mpRes.data : [];
			await fetchEssays();
		} catch (err: unknown) {
			loadError = getErrorMessage(err, 'Gagal memuat halaman koreksi esai.');
			loading = false;
		}
	}

	function essayQuery() {
		const params = new URLSearchParams();
		if (filterKelasId > 0) params.set('kelas_id', String(filterKelasId));
		if (filterMapelId > 0) params.set('mapel_id', String(filterMapelId));
		if (filterNoId) params.set('no_id', filterNoId);
		if (filterResultId) params.set('hasil_tes_id', filterResultId);
		return params.size ? `?${params.toString()}` : '';
	}

	async function fetchEssays(): Promise<void> {
		const request = ++requestNumber;
		loading = true;
		loadError = '';
		try {
			const query = essayQuery();
			const res = await apiRequest<EssayAnswer[]>(`/admin/results/essays${query}`);
			if (request !== requestNumber) return;
			essays = Array.isArray(res.data) ? res.data : [];
			const nextDrafts: Record<number, string> = {};
			for (const item of essays) {
				nextDrafts[item.detail_id] = String(item.awarded_points);
			}
			draftScores = nextDrafts;
		} catch (err: unknown) {
			if (request === requestNumber) loadError = getErrorMessage(err, 'Gagal memuat jawaban esai peserta.');
		} finally {
			if (request === requestNumber) loading = false;
		}
	}

	function clearStudentFilter(): void {
		filterNoId = '';
		filterResultId = '';
		void goto('/admin/results/essays', { replaceState: true });
		void fetchEssays();
	}

	async function saveGrade(item: EssayAnswer): Promise<void> {
		if (savingDetailId !== null) return;
		const raw = draftScores[item.detail_id] ?? '';
		const pts = Number(raw);
		if (!raw.trim() || !Number.isFinite(pts) || pts < 0 || pts > item.max_points) {
			toastState.error(`Nilai harus berada antara 0 sampai ${item.max_points}.`);
			return;
		}
		savingDetailId = item.detail_id;
		try {
			const res = await apiRequest<GradeEssayResponse>('/admin/results/essays/grade', {
				method: 'POST',
				body: {
					detail_id: item.detail_id,
					awarded_points: pts
				}
			});
			essays = essays.map((e) =>
				e.detail_id === item.detail_id ? { ...e, awarded_points: pts } : e
			);
			toastState.success(`Nilai disimpan. Total skor peserta diperbarui menjadi ${res.data.new_total_skor.toFixed(1)}.`);
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Gagal menyimpan nilai esai.'));
		} finally {
			savingDetailId = null;
		}
	}

	async function handleExport(): Promise<void> {
		exporting = true;
		try {
			const query = essayQuery();
			await apiDownloadBlob(`/admin/results/export-essay/${exportFormat}${query}`, `rekap_esai.${exportFormat}`);
			toastState.success(`Dokumen esai (${exportFormat.toUpperCase()}) berhasil diunduh.`);
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Gagal mengunduh dokumen esai.'));
		} finally {
			exporting = false;
		}
	}

	onMount(() => {
		filterNoId = page.url.searchParams.get('no_id')?.trim() ?? '';
		filterResultId = page.url.searchParams.get('hasil_tes_id')?.trim() ?? '';
		void loadFiltersAndEssays();
	});
</script>

<svelte:head>
	<title>Koreksi Jawaban Esai | Aether CBT</title>
</svelte:head>

<div class="flex flex-col gap-6">
	<div class="flex flex-wrap items-end justify-between gap-4">
		<div>
			<a
				href="/admin/results"
				class="ui-transition t-sm inline-flex items-center gap-1.5 font-medium text-[var(--accent)] hover:underline"
			>
				<Icon name="arrow-left" size={14} />
				<span>Kembali ke hasil ujian</span>
			</a>
			<h1 class="t-section mt-1 text-[var(--text-primary)]">Koreksi jawaban esai</h1>
			<p class="t-sm prose-measure mt-1 text-[var(--text-muted)]">
				Skor akhir peserta dihitung ulang setiap kali nilai disimpan.
			</p>
		</div>
		<div class="flex flex-wrap items-center gap-2.5">
			<SegmentedControl options={formatOptions} bind:value={exportFormat} ariaLabel="Format unduhan esai" compact />
			<Button variant="secondary" size="sm" disabled={loading || Boolean(loadError) || !essays.length || savingDetailId !== null} loading={exporting} onclick={handleExport}>
				<Icon name="download" size={15} />
				<span>Unduh</span>
			</Button>
		</div>
	</div>

	{#if filterNoId || filterResultId}
		<div class="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-[var(--accent)]/30 bg-[var(--accent-soft)] px-4 py-2.5">
			<p class="t-sm text-[var(--text-primary)]">
				{filterResultId ? 'Satu hasil ujian' : 'Peserta'}{#if filterNoId} · <span class="tabular font-semibold">{filterNoId}</span>{/if}
			</p>
			<Button variant="ghost" size="sm" disabled={savingDetailId !== null} onclick={clearStudentFilter}>Tampilkan semua peserta</Button>
		</div>
	{/if}

	<div class="grid grid-cols-1 gap-4 rounded-xl border border-[var(--border-default)] bg-[var(--bg-surface)] p-4 sm:grid-cols-3 sm:items-end">
		<Select disabled={savingDetailId !== null} label="Kelas" options={classOptions} bind:value={filterKelasId} onchange={() => void fetchEssays()} />
		<Select disabled={savingDetailId !== null} label="Mata pelajaran" options={subjectOptions} bind:value={filterMapelId} onchange={() => void fetchEssays()} />
		<div class="flex justify-end">
			<Button variant="secondary" disabled={loading || savingDetailId !== null} onclick={() => void fetchEssays()}>
				<Icon name="refresh" size={15} />
				<span>Segarkan</span>
			</Button>
		</div>
	</div>

	{#if loading}
		<Spinner label="Memuat jawaban esai siswa..." />
	{:else if loadError}
		<LoadIssue message={loadError} retry={loadFiltersAndEssays} />
	{:else if essays.length === 0}
		<div class="rounded-xl border border-[var(--border-default)] bg-[var(--bg-surface)]">
			<EmptyState
				icon="edit"
				title={filterNoId || filterResultId || filterKelasId || filterMapelId ? "Tidak ada jawaban yang cocok" : "Belum ada jawaban esai"}
				description="Jawaban esai akan muncul otomatis setelah siswa mengumpulkan ujian yang memuat soal uraian."
			/>
		</div>
	{:else}
		<div class="overflow-hidden rounded-xl border border-[var(--border-default)] bg-[var(--bg-surface)] divide-y divide-[var(--border-default)]">
			<PageWindow items={essays} unit="jawaban" size={8}>
				{#snippet children(visible)}
					{#each visible as item (item.detail_id)}
						<article class="flex flex-col gap-4 border-b border-[var(--border-default)] p-4 sm:p-6">
							<div class="flex flex-wrap items-baseline justify-between gap-2">
								<div>
									<h2 class="t-body font-semibold text-[var(--text-primary)]">
										{item.nama_peserta} <span class="tabular font-normal text-[var(--text-muted)]">({item.no_id})</span>
									</h2>
									<p class="t-sm text-[var(--text-muted)]">
										{item.nama_kelas} · {item.nama_mapel} · Kode soal {item.question_id}
									</p>
								</div>
								<p class="t-sm tabular font-medium text-[var(--text-secondary)]">
									Nilai saat ini: {item.awarded_points} / {item.max_points}
								</p>
							</div>

							<div class="rounded-lg bg-[var(--bg-subtle)]/60 p-3.5">
								<p class="t-sm font-medium text-[var(--text-muted)]">Pertanyaan</p>
								<p class="t-body prose-measure mt-1 text-[var(--text-primary)]">{item.question_text}</p>
							</div>

							<div>
								<p class="t-sm font-medium text-[var(--text-muted)]">Jawaban siswa</p>
								<p class="t-body prose-measure mt-1 whitespace-pre-wrap text-[var(--text-primary)]">
									{item.user_answer || 'Siswa tidak mengisi jawaban.'}
								</p>
							</div>

							<div class="flex flex-wrap items-end justify-end gap-3 border-t border-[var(--border-default)] pt-3">
								<div class="w-36">
									<label for={`score-${item.detail_id}`} class="t-sm mb-1 block font-medium text-[var(--text-secondary)]">
										Skor (maks {item.max_points})
									</label>
									<input
										id={`score-${item.detail_id}`}
										type="number" disabled={savingDetailId === item.detail_id}
										min="0"
										max={item.max_points}
										step="0.5"
										value={draftScores[item.detail_id] ?? String(item.awarded_points)}
										oninput={(e) => {
											draftScores = { ...draftScores, [item.detail_id]: e.currentTarget.value };
										}}
										class="ui-transition tabular h-9 w-full rounded-lg border border-[var(--border-default)] bg-[var(--bg-canvas)] px-3 t-sm text-[var(--text-primary)] focus:border-[var(--accent)]"
									/>
								</div>
								<Button
									variant="primary"
									size="sm"
									disabled={savingDetailId !== null} loading={savingDetailId === item.detail_id}
									onclick={() => void saveGrade(item)}
								>
									<Icon name="check" size={15} />
									<span>Simpan nilai</span>
								</Button>
							</div>
						</article>
					{/each}
				{/snippet}
			</PageWindow>
		</div>
	{/if}
</div>
