<script lang="ts">
	import LoadIssue from '#lib/components/admin/LoadIssue.svelte';
	import PageWindow from '#lib/components/admin/PageWindow.svelte';
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import { isPendingEssayCount } from '#lib/utils/essay-grading.js';
	import { apiDownloadBlob, apiRequest } from '#lib/api/client.js';
	import { authState } from '#lib/stores/auth.svelte.js';
	import { toastState } from '#lib/stores/toast.svelte.js';
	import type { ClassRoom, ExamResultRow, ExamRoom, ExamSession, ResultPagination } from '#lib/types/api.js';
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
	let loadError = $state('');
	let results = $state<ExamResultRow[]>([]);
	let sessions = $state<ExamSession[]>([]);
	let classes = $state<ClassRoom[]>([]);
	let rooms = $state<ExamRoom[]>([]);

	let filterSessionId = $state<number>(0);
	let filterKelasId = $state<number>(0);
	let filterRuangId = $state<number>(0);
	let searchQuery = $state('');
	let appliedQuery = $state('');
	let resultRequest = 0;
	let resultPage = $state<ResultPagination>();
	let movingPage = $state(false);
	const canExport = $derived(!loading && !loadError && results.length > 0 && appliedQuery === buildQueryParams());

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
		loadError = '';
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
			loadError = getErrorMessage(err, 'Gagal memuat halaman hasil ujian.');
			loading = false;
		}
	}

	async function fetchResults(requestedPage = 1, paging = false): Promise<void> {
		const request = ++resultRequest;
		// Moving within a result set must not silently submit newly typed search text.
		const query = paging ? appliedQuery : buildQueryParams();
		movingPage = paging;
		const params = new URLSearchParams(query);
		params.set('page', String(requestedPage));
		params.set('page_size', '20');
		loading = true;
		loadError = '';
		try {
			const res = await apiRequest<ExamResultRow[]>(`/admin/results?${params}`);
			if (request !== resultRequest) return;
			if (!res.pagination || !Array.isArray(res.data)) throw new Error('Server belum mendukung halaman hasil ujian.');
			resultPage = res.pagination;
			appliedQuery = query;
			results = Array.isArray(res.data) ? res.data : [];
		} catch (err: unknown) {
			if (request === resultRequest) loadError = getErrorMessage(err, 'Gagal memuat daftar hasil ujian.');
		} finally {
			if (request === resultRequest) loading = false;
		}
	}

	function resetFilters(): void {
		filterSessionId = 0;
		filterKelasId = 0;
		filterRuangId = 0;
		searchQuery = '';
		void fetchResults();
	}

	function downloadQuery(): string {
		const params = new URLSearchParams(appliedQuery);
		params.set('complete_only', '1');
		return `?${params}`;
	}

	async function handleExportScores(): Promise<void> {
		exportingScores = true;
		try {
			await apiDownloadBlob(
				`/admin/results/export/${scoreFormat}${downloadQuery()}`,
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
				`/admin/results/export-essay/${essayFormat}${downloadQuery()}`,
				`rekap_esai_peserta.${essayFormat}`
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
		if (norm.includes('tidak') || norm.includes('belum') || norm === 'failed') return 'danger';
		if (norm.includes('lulus') || ['passed', 'selesai', 'submitted', 'graded'].includes(norm)) return 'success';
		if (norm.includes('tunggu') || norm.includes('pending')) return 'warning';
		return 'neutral';
	}

	function statusLabel(status: string): string {
		const norm = status?.trim().toLowerCase() || '';
		switch (norm) {
			case 'submitted': return 'Terkirim';
			case 'graded': return 'Dinilai';
			case 'in_progress': return 'Sedang dikerjakan';
			case 'pending_review': return 'Perlu ditinjau';
			case 'passed': return 'Lulus';
			case 'failed': return 'Gagal';
			default: return status || 'Tidak diketahui';
		}
	}

	function scoreSourceLabel(source?: string | null): string {
		if (source === 'server') return 'Server';
		if (source === 'mixed') return 'Campuran (perlu tinjau)';
		if (source === 'unmatched') return 'Kunci tidak cocok';
		return source === 'client' ? 'Perangkat peserta' : 'Tidak diketahui';
	}

	function scoreSourceTone(source?: string | null): 'success' | 'warning' | 'danger' | 'neutral' {
		if (source === 'server') return 'success';
		if (source === 'unmatched') return 'danger';
		return 'warning';
	}

	onMount(() => {
		const fromWave = Number(page.url.searchParams.get('session_id'));
		if (Number.isSafeInteger(fromWave) && fromWave > 0) filterSessionId = fromWave;
		void loadInitial();
	});
</script>

<svelte:head>
	<title>Hasil Ujian | Aether CBT</title>
</svelte:head>

<div class="flex flex-col gap-group">
	<div class="flex flex-wrap items-center justify-between gap-4">
		<div>
			<h1 class="t-section text-[var(--text-primary)]">Hasil ujian</h1>
		</div>
		<div class="flex flex-wrap items-center gap-related">
			{#if hasActiveFilters}
				<Button variant="secondary" onclick={resetFilters} disabled={loading} size="sm">Hapus filter</Button>
			{/if}
			<a
				href="/admin/results/essays"
				class="ui-transition inline-flex h-9 items-center gap-2 rounded-lg border border-[var(--border-default)] bg-[var(--bg-surface)] px-field t-sm font-medium text-[var(--text-primary)] hover:bg-[var(--bg-subtle)]"
			>
				<Icon name="edit" size={15} />
				<span>Koreksi esai</span>
			</a>
			<a
				href="/admin/results/analysis"
				class="ui-transition inline-flex h-9 items-center gap-2 rounded-lg border border-[var(--border-default)] bg-[var(--bg-surface)] px-field t-sm font-medium text-[var(--text-primary)] hover:bg-[var(--bg-subtle)]"
			>
				<Icon name="bar-chart" size={15} />
				<span>Analisis butir soal</span>
			</a>
		</div>
	</div>

	{#if authState.role === 'admin'}
		<SubmissionFailuresBanner alwaysShow ondecided={() => void fetchResults()} />
	{/if}

	<!-- Filter Bar -->
	<form
		onsubmit={(e) => {
			e.preventDefault();
			void fetchResults();
		}}
		class="grid grid-cols-1 gap-field rounded-xl border border-[var(--border-default)] bg-[var(--bg-surface)] p-field [--field-label-gap:var(--spacing-label)] sm:px-group xl:grid-cols-[minmax(0,2fr)_minmax(0,1fr)] xl:items-end xl:gap-group"
	>
		<div class="grid grid-cols-1 gap-compact sm:grid-cols-3">
			<Select label="Gelombang" options={sessionOptions} bind:value={filterSessionId} onchange={() => void fetchResults()} />
			<Select label="Kelas" options={classOptions} bind:value={filterKelasId} onchange={() => void fetchResults()} />
			<Select label="Ruang" options={roomOptions} bind:value={filterRuangId} onchange={() => void fetchResults()} />
		</div>
		<div class="grid grid-cols-1 items-end gap-related min-[24rem]:grid-cols-[minmax(0,1fr)_auto]">
			<Input label="Cari peserta" bind:value={searchQuery} placeholder="No. peserta atau nama" />
			<Button type="submit" variant="secondary" size="sm" class="min-h-11">
				<Icon name="search" size={14} />
				<span>Cari</span>
			</Button>
		</div>
	</form>

	<details class="rounded-xl border border-[var(--border-default)] bg-[var(--bg-surface)]">
		<summary class="cursor-pointer px-4 py-3 font-semibold text-[var(--accent)]">Unduh rekap nilai atau jawaban esai</summary>
		{#if !loading && appliedQuery !== buildQueryParams()}
			<p class="t-sm px-4 pb-3 text-[var(--status-warning)]">Pilih Cari untuk menerapkan pencarian sebelum mengunduh.</p>
		{/if}
		<div class="grid gap-4 border-t border-[var(--border-default)] p-4 md:grid-cols-2">
			<div class="flex flex-wrap items-center gap-3">
				<SegmentedControl options={formatOptions} bind:value={scoreFormat} ariaLabel="Format unduhan rekap nilai" compact />
				<Button variant="primary" size="sm" disabled={!canExport} loading={exportingScores} onclick={handleExportScores}>
					<Icon name="download" size={14} /> Rekap nilai
				</Button>
			</div>
			<div class="flex flex-wrap items-center gap-3">
				<SegmentedControl options={formatOptions} bind:value={essayFormat} ariaLabel="Format unduhan esai" compact />
				<Button variant="secondary" size="sm" disabled={!canExport} loading={exportingEssays} onclick={handleExportEssays}>
					<Icon name="download" size={14} /> Jawaban esai
				</Button>
			</div>
		</div>
	</details>

	<!-- Results Table -->
	<section
		class="overflow-hidden rounded-xl border border-[var(--border-default)] bg-[var(--bg-surface)]"
		style:--listing-cell-inset="var(--spacing-field)"
		style:--listing-toolbar-space="var(--spacing-compact)"
		style:--listing-stack-gap="var(--spacing-related)"
	>
		{#if loading && !movingPage}
			<Spinner label="Memuat hasil ujian peserta..." />
		{:else if loadError}
			<LoadIssue message={loadError} retry={loadInitial} />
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
			<PageWindow items={results} unit="hasil" server={resultPage && { info: resultPage, busy: loading, move: (p) => void fetchResults(p, true) }}>
				{#snippet children(visible)}
					<div class="overflow-x-auto">
						<table aria-label="Daftar hasil" class="w-full border-collapse text-left">
							<thead>
								<tr class="border-b border-[var(--border-default)] bg-[var(--bg-subtle)]/50 text-[var(--text-muted)]">
									<th scope="col" class="t-sm py-compact font-medium">Nama peserta</th>
									<th scope="col" class="t-sm py-compact font-medium">Kelas &amp; ruang</th>
									<th scope="col" class="t-sm py-compact font-medium">Ujian / gelombang</th>
									<th scope="col" class="t-sm py-compact text-right font-medium">Skor</th>
									<th scope="col" class="t-sm py-compact font-medium">Sumber nilai</th>
									<th scope="col" class="t-sm py-compact font-medium">Status</th>
									<th scope="col" class="t-sm py-compact font-medium">Waktu kirim</th>
									<th scope="col" class="t-sm py-compact text-right font-medium">Esai</th>
								</tr>
							</thead>
							<tbody class="divide-y divide-[var(--border-default)]">
								{#each visible as row (row.id)}
									{@const pending = isPendingEssayCount(row.pending_essay_count)}
									<tr class="ui-transition hover:bg-[var(--bg-subtle)]/45">
										<td data-label="Nama peserta" class="t-dense py-compact text-[var(--text-primary)]">{row.nama_peserta}<span class="tabular block font-normal text-[var(--text-muted)]">{row.no_id}</span></td>
										<td data-label="Kelas &amp; ruang" class="t-dense py-compact text-[var(--text-secondary)]">
											{row.nama_kelas} · {row.nama_ruang}
										</td>
										<td data-label="Ujian / gelombang" class="t-dense py-compact text-[var(--text-secondary)]">
											<div class="font-medium text-[var(--text-primary)]">
												{row.exam_nama || row.nama_mapel}
											</div>
											{#if row.session_nama}
												<div class="text-[var(--text-muted)]">{row.session_nama}</div>
											{/if}
										</td>
										<td data-label="Skor" class="t-dense tabular py-compact text-right font-semibold text-[var(--text-primary)]">
											{#if pending}<span class="t-sm block font-normal text-[var(--text-muted)]">Sementara</span>{/if}
											{row.skor.toFixed(1)}{#if row.skor_maks > 0} <span class="font-normal text-[var(--text-muted)]">/ {row.skor_maks.toFixed(1)}</span>{/if}
										</td>
										<td data-label="Sumber nilai" class="py-compact">
											<StatusBadge tone={scoreSourceTone(row.score_source)}>
												{scoreSourceLabel(row.score_source)}
											</StatusBadge>
										</td>
										<td data-label="Status" class="py-compact">
											<StatusBadge tone={pending ? 'warning' : statusTone(row.status)}>
												{pending ? 'Perlu dikoreksi' : statusLabel(row.status)}
											</StatusBadge>
										</td>
										<td data-label="Waktu kirim" class="t-dense tabular py-compact text-[var(--text-muted)]">
											{row.waktu_selesai ? formatDateTime(row.waktu_selesai) : '—'}
										</td>
										<td data-label="Esai" class="py-compact text-right">
											{#if row.has_essays}
												<a
													href={`/admin/results/essays?no_id=${encodeURIComponent(row.no_id)}&hasil_tes_id=${row.id}${pending ? '&status=pending' : ''}`}
													aria-label={`Koreksi esai ${row.nama_peserta}, ${row.exam_nama || row.nama_mapel}`}
													class="t-sm inline-flex min-h-10 items-center font-medium text-[var(--accent)] underline-offset-4 hover:underline"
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
				{/snippet}
			</PageWindow>
		{/if}
	</section>

</div>
