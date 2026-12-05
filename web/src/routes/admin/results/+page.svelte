<script lang="ts">
	import { onMount } from 'svelte';
	import { apiDownloadBlob, apiRequest } from '#lib/api/client.js';
	import { toastState } from '#lib/stores/toast.svelte.js';
	import type { ClassRoom, ExamResultRow, ExamRoom, ExamSession } from '#lib/types/api.js';
	import { getErrorMessage } from '#lib/utils/errors.js';
	import { formatDateTime } from '#lib/utils/format.js';
	import SubmissionFailuresBanner from '#lib/components/domain/SubmissionFailuresBanner.svelte';
	import Button from '#lib/components/ui/Button.svelte';
	import EmptyState from '#lib/components/ui/EmptyState.svelte';
	import Icon from '#lib/components/ui/Icon.svelte';
	import Input from '#lib/components/ui/Input.svelte';
	import SegmentedControl, { type SegmentOption } from '#lib/components/ui/SegmentedControl.svelte';
	import Select, { type SelectOption } from '#lib/components/ui/Select.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';
	import StatusBadge from '#lib/components/ui/StatusBadge.svelte';

	type ExportFormat = 'xlsx' | 'pdf' | 'csv';

	let loading = $state(true);
	let results = $state<ExamResultRow[]>([]);
	let sessions = $state<ExamSession[]>([]);
	let classes = $state<ClassRoom[]>([]);
	let rooms = $state<ExamRoom[]>([]);

	let filterSessionId = $state<number>(0);
	let filterKelasId = $state<number>(0);
	let filterRuangId = $state<number>(0);
	let searchQuery = $state('');

	let scoreFormat = $state<ExportFormat>('xlsx');
	let essayFormat = $state<ExportFormat>('xlsx');
	let exportingScores = $state(false);
	let exportingEssays = $state(false);

	const formatOptions: ReadonlyArray<SegmentOption<ExportFormat>> = [
		{ value: 'xlsx', label: 'Excel' },
		{ value: 'pdf', label: 'PDF' },
		{ value: 'csv', label: 'CSV' }
	];

	const sessionOptions = $derived<ReadonlyArray<SelectOption<number>>>([
		{ value: 0, label: 'Semua gelombang' },
		...sessions.map((s) => ({
			value: s.id,
			label: s.exam_nama ? `${s.nama} — ${s.exam_nama}` : s.nama
		}))
	]);

	const classOptions = $derived<ReadonlyArray<SelectOption<number>>>([
		{ value: 0, label: 'Semua kelas' },
		...classes.map((c) => ({ value: c.id, label: c.nama_kelas }))
	]);

	const roomOptions = $derived<ReadonlyArray<SelectOption<number>>>([
		{ value: 0, label: 'Semua ruang' },
		...rooms.map((r) => ({ value: r.id, label: r.nama_ruang }))
	]);

	const hasActiveFilters = $derived(
		filterSessionId > 0 || filterKelasId > 0 || filterRuangId > 0 || searchQuery.trim().length > 0
	);

	function buildQueryParams(): string {
		const params = new URLSearchParams();
		if (filterSessionId > 0) params.set('session_id', String(filterSessionId));
		if (filterKelasId > 0) params.set('kelas_id', String(filterKelasId));
		if (filterRuangId > 0) params.set('ruang_id', String(filterRuangId));
		if (searchQuery.trim()) params.set('q', searchQuery.trim());
		const qs = params.toString();
		return qs ? `?${qs}` : '';
	}

	async function loadInitial(): Promise<void> {
		loading = true;
		try {
			const [sessRes, clsRes, rmRes] = await Promise.all([
				apiRequest<ExamSession[]>('/admin/exam-sessions'),
				apiRequest<ClassRoom[]>('/classes'),
				apiRequest<ExamRoom[]>('/rooms')
			]);
			sessions = Array.isArray(sessRes.data) ? sessRes.data : [];
			classes = Array.isArray(clsRes.data) ? clsRes.data : [];
			rooms = Array.isArray(rmRes.data) ? rmRes.data : [];
			await fetchResults();
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Gagal memuat halaman hasil ujian.'));
			loading = false;
		}
	}

	async function fetchResults(): Promise<void> {
		loading = true;
		try {
			const res = await apiRequest<ExamResultRow[]>(`/admin/results${buildQueryParams()}`);
			results = Array.isArray(res.data) ? res.data : [];
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Gagal memuat daftar hasil ujian.'));
		} finally {
			loading = false;
		}
	}

	function resetFilters(): void {
		filterSessionId = 0;
		filterKelasId = 0;
		filterRuangId = 0;
		searchQuery = '';
		void fetchResults();
	}

	async function handleExportScores(): Promise<void> {
		exportingScores = true;
		try {
			await apiDownloadBlob(
				`/admin/results/export/${scoreFormat}${buildQueryParams()}`,
				`rekap_hasil_ujian.${scoreFormat}`
			);
			toastState.success(`Rekap nilai (${scoreFormat.toUpperCase()}) berhasil diunduh.`);
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Gagal mengunduh rekap nilai.'));
		} finally {
			exportingScores = false;
		}
	}

	async function handleExportEssays(): Promise<void> {
		exportingEssays = true;
		try {
			await apiDownloadBlob(
				`/admin/results/export-essay/${essayFormat}${buildQueryParams()}`,
				`rekap_essai_peserta.${essayFormat}`
			);
			toastState.success(`Lembar jawaban esai (${essayFormat.toUpperCase()}) berhasil diunduh.`);
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Gagal mengunduh lembar jawaban esai.'));
		} finally {
			exportingEssays = false;
		}
	}

	function statusTone(status: string): 'success' | 'warning' | 'danger' | 'neutral' {
		const norm = status.toLowerCase();
		if (norm.includes('lulus') || norm === 'passed' || norm === 'selesai') return 'success';
		if (norm.includes('tidak') || norm === 'failed') return 'danger';
		if (norm.includes('tunggu') || norm.includes('pending')) return 'warning';
		return 'neutral';
	}

	function scoreSourceLabel(source?: string | null): string {
		if (source === 'server') return 'Server';
		if (source === 'mixed') return 'Campuran (perlu tinjau)';
		if (source === 'unmatched') return 'Kunci tidak cocok';
		return 'Dilaporkan klien';
	}

	function scoreSourceTone(source?: string | null): 'success' | 'warning' | 'danger' | 'neutral' {
		if (source === 'server') return 'success';
		if (source === 'unmatched') return 'danger';
		return 'warning';
	}

	onMount(() => {
		void loadInitial();
	});
</script>

<svelte:head>
	<title>Hasil Ujian | Aether CBT</title>
</svelte:head>

<div class="flex flex-col gap-6">
	<div class="flex flex-wrap items-end justify-between gap-4">
		<div>
			<h1 class="t-section text-[var(--text-primary)]">Hasil ujian</h1>
			<p class="t-sm prose-measure mt-1 text-[var(--text-muted)]">
				Tinjau nilai peserta, unduh rekap nilai atau lembar jawaban esai, dan pantau antrean pengiriman.
			</p>
		</div>
		<div class="flex flex-wrap items-center gap-2.5">
			<a
				href="/admin/results/essays"
				class="ui-transition inline-flex h-9 items-center gap-2 rounded-lg border border-[var(--border-default)] bg-[var(--bg-surface)] px-3.5 t-sm font-medium text-[var(--text-primary)] hover:bg-[var(--bg-subtle)]"
			>
				<Icon name="edit" size={15} />
				<span>Koreksi esai</span>
			</a>
			<a
				href="/admin/results/analysis"
				class="ui-transition inline-flex h-9 items-center gap-2 rounded-lg border border-[var(--border-default)] bg-[var(--bg-surface)] px-3.5 t-sm font-medium text-[var(--text-primary)] hover:bg-[var(--bg-subtle)]"
			>
				<Icon name="bar-chart" size={15} />
				<span>Analisis butir soal</span>
			</a>
		</div>
	</div>

	<!-- Unified Export Bar -->
	<div class="grid grid-cols-1 gap-4 rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface)] p-4 shadow-[var(--shadow-card)] lg:grid-cols-2">
		<div class="flex flex-wrap items-center justify-between gap-3 rounded-xl bg-[var(--bg-subtle)]/50 px-4 py-3">
			<div>
				<p class="t-sm font-semibold text-[var(--text-primary)]">Rekap nilai</p>
				<p class="t-dense text-[var(--text-muted)]">Mengikuti filter gelombang, kelas, dan ruang aktif.</p>
			</div>
			<div class="flex flex-wrap items-center gap-2">
				<SegmentedControl options={formatOptions} bind:value={scoreFormat} ariaLabel="Format unduhan rekap nilai" compact />
				<Button variant="primary" size="sm" loading={exportingScores} onclick={() => void handleExportScores()}>
					<Icon name="download" size={14} />
					<span>Unduh</span>
				</Button>
			</div>
		</div>

		<div class="flex flex-wrap items-center justify-between gap-3 rounded-xl bg-[var(--bg-subtle)]/50 px-4 py-3">
			<div>
				<p class="t-sm font-semibold text-[var(--text-primary)]">Lembar jawaban esai</p>
				<p class="t-dense text-[var(--text-muted)]">Siap dicetak atau dibagikan ke guru korektor.</p>
			</div>
			<div class="flex flex-wrap items-center gap-2">
				<SegmentedControl options={formatOptions} bind:value={essayFormat} ariaLabel="Format unduhan esai" compact />
				<Button variant="secondary" size="sm" loading={exportingEssays} onclick={() => void handleExportEssays()}>
					<Icon name="download" size={14} />
					<span>Unduh</span>
				</Button>
			</div>
		</div>
	</div>

	<!-- Filter Bar -->
	<form
		onsubmit={(e) => {
			e.preventDefault();
			void fetchResults();
		}}
		class="grid grid-cols-1 gap-4 rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface)] p-4 shadow-[var(--shadow-card)] sm:grid-cols-2 lg:grid-cols-12 lg:items-end"
	>
		<div class="lg:col-span-3">
			<Select label="Gelombang" options={sessionOptions} bind:value={filterSessionId} onchange={() => void fetchResults()} />
		</div>
		<div class="lg:col-span-3">
			<Select label="Kelas" options={classOptions} bind:value={filterKelasId} onchange={() => void fetchResults()} />
		</div>
		<div class="lg:col-span-2">
			<Select label="Ruang" options={roomOptions} bind:value={filterRuangId} onchange={() => void fetchResults()} />
		</div>
		<div class="lg:col-span-3">
			<Input label="Cari peserta" bind:value={searchQuery} placeholder="No. peserta atau nama" />
		</div>
		<div class="flex items-center justify-end gap-2 lg:col-span-1">
			<Button type="submit" variant="secondary" size="sm" fullWidth>
				<Icon name="search" size={14} />
				<span>Cari</span>
			</Button>
		</div>
	</form>

	<!-- Results Table -->
	<section class="overflow-hidden rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface)] shadow-[var(--shadow-card)]">
		{#if loading}
			<Spinner label="Memuat hasil ujian peserta..." />
		{:else if results.length === 0}
			{#if hasActiveFilters}
				<EmptyState
					icon="search"
					title="Tidak ada hasil yang cocok"
					description="Ubah filter gelombang, kelas, ruang, atau kata kunci pencarian."
				>
					{#snippet action()}
						<Button variant="secondary" size="sm" onclick={resetFilters}>Reset filter</Button>
					{/snippet}
				</EmptyState>
			{:else}
				<EmptyState
					icon="file-text"
					title="Belum ada hasil ujian"
					description="Nilai akan muncul otomatis segera setelah peserta menyelesaikan dan mengirimkan ujian."
				/>
			{/if}
		{:else}
			<div class="overflow-x-auto">
				<table class="w-full border-collapse text-left">
					<thead>
						<tr class="border-b border-[var(--border-default)] bg-[var(--bg-subtle)]/50 text-[var(--text-muted)]">
							<th class="t-sm px-5 py-2.5 font-medium">No. peserta</th>
							<th class="t-sm px-4 py-2.5 font-medium">Nama peserta</th>
							<th class="t-sm px-4 py-2.5 font-medium">Kelas &amp; ruang</th>
							<th class="t-sm px-4 py-2.5 font-medium">Ujian / gelombang</th>
							<th class="t-sm px-4 py-2.5 text-right font-medium">Skor</th>
							<th class="t-sm px-4 py-2.5 font-medium">Sumber nilai</th>
							<th class="t-sm px-4 py-2.5 font-medium">Status</th>
							<th class="t-sm px-4 py-2.5 font-medium">Waktu kirim</th>
							<th class="t-sm px-5 py-2.5 text-right font-medium">Esai</th>
						</tr>
					</thead>
					<tbody class="divide-y divide-[var(--border-default)]">
						{#each results as row (row.id)}
							<tr class="ui-transition hover:bg-[var(--bg-subtle)]/45">
								<td class="t-dense tabular px-5 py-2.5 font-medium text-[var(--text-primary)]">{row.no_id}</td>
								<td class="t-dense px-4 py-2.5 text-[var(--text-primary)]">{row.nama_peserta}</td>
								<td class="t-dense px-4 py-2.5 text-[var(--text-secondary)]">
									{row.nama_kelas} · {row.nama_ruang}
								</td>
								<td class="t-dense px-4 py-2.5 text-[var(--text-secondary)]">
									<div class="font-medium text-[var(--text-primary)]">
										{row.exam_nama || row.nama_mapel}
									</div>
									{#if row.session_nama}
										<div class="text-[var(--text-muted)]">{row.session_nama}</div>
									{/if}
								</td>
								<td class="t-dense tabular px-4 py-2.5 text-right font-semibold text-[var(--text-primary)]">
									{row.skor.toFixed(1)}{#if row.skor_maks > 0} <span class="font-normal text-[var(--text-muted)]">/ {row.skor_maks.toFixed(1)}</span>{/if}
								</td>
								<td class="px-4 py-2.5">
									<StatusBadge tone={scoreSourceTone(row.score_source)}>
										{scoreSourceLabel(row.score_source)}
									</StatusBadge>
								</td>
								<td class="px-4 py-2.5">
									<StatusBadge tone={statusTone(row.status)}>
										{row.status || 'Terkirim'}
									</StatusBadge>
								</td>
								<td class="t-dense tabular px-4 py-2.5 text-[var(--text-muted)]">
									{row.waktu_selesai ? formatDateTime(row.waktu_selesai) : '—'}
								</td>
								<td class="px-5 py-2.5 text-right">
									{#if row.has_essays}
										<a
											href={`/admin/results/essays?no_id=${encodeURIComponent(row.no_id)}`}
											class="t-sm font-medium text-[var(--accent)] underline-offset-4 hover:underline"
										>
											Koreksi esai
										</a>
									{:else}
										<span class="t-dense text-[var(--text-muted)]">—</span>
									{/if}
								</td>
							</tr>
						{/each}
					</tbody>
				</table>
			</div>
		{/if}
	</section>

	<!-- Permanent Rejected Submissions Queue Panel -->
	<SubmissionFailuresBanner alwaysShow />
</div>
