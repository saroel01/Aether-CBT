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
	import Avatar from '#lib/components/ui/Avatar.svelte';
	import PageHead from '#lib/components/ui/PageHead.svelte';
	import SubjectMark from '#lib/components/ui/SubjectMark.svelte';
	import EmptyState from '#lib/components/ui/EmptyState.svelte';
	import Icon from '#lib/components/ui/Icon.svelte';
	import Modal from '#lib/components/ui/Modal.svelte';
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

	let downloadOpen = $state(false);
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
		{ value: 0, label: 'Semua ujian' },
		...sessions.map((s) => ({
			value: s.id,
			label: s.exam_nama && s.nama && s.exam_nama !== s.nama ? `${s.exam_nama}, ${s.nama}` : s.exam_nama || s.nama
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
		if (source === 'server') return '';
		if (source === 'mixed') return 'Sebagian dari perangkat siswa';
		if (source === 'unmatched') return 'Kunci jawaban tidak cocok';
		return source === 'client' ? 'Dari perangkat siswa' : 'Asal nilai tidak diketahui';
	}

	onMount(() => {
		const fromWave = Number(page.url.searchParams.get('session_id'));
		if (Number.isSafeInteger(fromWave) && fromWave > 0) filterSessionId = fromWave;
		void loadInitial();
	});
</script>

<svelte:head>
	<title>Rekap nilai | Aether CBT</title>
</svelte:head>

<div class="flex flex-col gap-6">
	<PageHead title="Rekap nilai">
		<Button onclick={() => (downloadOpen = true)} disabled={!results.length}><Icon name="download" size={16} /> Unduh</Button>
	</PageHead>

	{#if authState.role === 'admin'}
		<SubmissionFailuresBanner alwaysShow ondecided={() => void fetchResults()} />
	{/if}

	<section class="card overflow-hidden">
		<form class="filters" onsubmit={(e) => { e.preventDefault(); void fetchResults(); }}>
			<div class="search">
				<Input aria-label="Cari siswa" bind:value={searchQuery} placeholder="Cari nama atau nomor" />
				<Button type="submit" variant="secondary" aria-label="Cari" class="shrink-0"><Icon name="search" size={16} /></Button>
			</div>
			<Select ariaLabel="Ujian" options={sessionOptions} bind:value={filterSessionId} onchange={() => void fetchResults()} />
			<Select ariaLabel="Kelas" options={classOptions} bind:value={filterKelasId} onchange={() => void fetchResults()} />
			<Select ariaLabel="Ruang" options={roomOptions} bind:value={filterRuangId} onchange={() => void fetchResults()} />
			{#if hasActiveFilters}<Button variant="ghost" onclick={resetFilters} disabled={loading}>Hapus pilihan</Button>{/if}
		</form>
		{#if loading && !movingPage}
			<Spinner label="Memuat nilai…" />
		{:else if loadError}
			<LoadIssue message={loadError} retry={loadInitial} />
		{:else if results.length === 0}
			{#if hasActiveFilters}
				<EmptyState
					icon="search"
					title="Tidak ada hasil yang cocok"
				>
					{#snippet action()}
						<Button variant="secondary" size="sm" onclick={resetFilters}>Hapus pilihan</Button>
					{/snippet}
				</EmptyState>
			{:else}
				<EmptyState
					icon="file-text"
					title="Belum ada hasil ujian"
				/>
			{/if}
		{:else}
			<PageWindow items={results} unit="hasil" server={resultPage && { info: resultPage, busy: loading, move: (p) => void fetchResults(p, true) }}>
				{#snippet children(visible)}
					<table aria-label="Daftar nilai" class="w-full border-collapse text-left">
						<thead><tr class="border-b border-[var(--border-default)]">
							<th scope="col" class="py-2.5">Nama</th>
							<th scope="col" class="py-2.5">Ujian</th>
							<th scope="col" class="py-2.5">Dikumpulkan</th>
							<th scope="col" class="py-2.5">Status</th>
							<th scope="col" class="py-2.5 text-right">Nilai</th>
						</tr></thead>
						<tbody class="divide-y divide-[var(--border-default)]">
							{#each visible as row (row.id)}
								{@const pending = isPendingEssayCount(row.pending_essay_count)}
								{@const source = scoreSourceLabel(row.score_source)}
								{@const exam = row.exam_nama || row.nama_mapel}
								<tr class="ui-transition hover:bg-[var(--bg-canvas)]">
									<td class="py-2.5">
										<div class="keep flex items-center gap-3">
											<Avatar name={row.nama_peserta} />
											<div class="min-w-0">
												<p class="t-body font-medium">{row.nama_peserta}</p>
												<p class="t-sm tabular font-normal text-[var(--text-muted)]">{[row.no_id, row.nama_kelas, row.nama_ruang].filter((part) => part && part !== '—' && part !== '-').join(', ')}</p>
											</div>
										</div>
									</td>
									<td class="py-2.5" data-label="Ujian">
										<div class="flex items-center gap-3">
											<span class="hidden lg:block"><SubjectMark name={row.nama_mapel || exam} /></span>
											<span class="min-w-0">
												<span class="t-sm block font-medium">{exam}</span>
												{#if row.session_nama && row.session_nama !== exam}<span class="t-sm block text-[var(--text-muted)]">{row.session_nama}</span>{/if}
											</span>
										</div>
									</td>
									<td data-label="Dikumpulkan" class="t-sm tabular py-2.5 text-[var(--text-secondary)]">{row.waktu_selesai ? formatDateTime(row.waktu_selesai) : 'Belum'}</td>
									<td data-label="Status" class="py-2.5">
										<StatusBadge tone={pending ? 'warning' : statusTone(row.status)}>{pending ? 'Perlu dikoreksi' : statusLabel(row.status)}</StatusBadge>
									</td>
									<td data-label="Nilai" class="py-2.5 text-right">
										<strong class="tabular text-[1.0625rem] font-semibold">{row.skor.toLocaleString('id-ID', { maximumFractionDigits: 1 })}</strong>
										{#if row.skor_maks > 0 && row.skor_maks !== 100}<span class="t-sm tabular text-[var(--text-muted)]"> dari {row.skor_maks.toLocaleString('id-ID', { maximumFractionDigits: 1 })}</span>{/if}
										{#if pending}<span class="t-dense block text-[var(--text-muted)]">Sementara</span>{/if}
										{#if source}<span class="t-dense block text-[var(--status-warning)]">{source}</span>{/if}
										{#if row.has_essays}
											<a href={`/admin/results/essays?no_id=${encodeURIComponent(row.no_id)}&hasil_tes_id=${row.id}${pending ? '&status=pending' : ''}`}
												aria-label={`Koreksi esai ${row.nama_peserta}, ${exam}`} class="t-sm block font-medium text-[var(--accent)] hover:underline">Koreksi esai</a>
										{/if}
									</td>
								</tr>
							{/each}
						</tbody>
					</table>
				{/snippet}
			</PageWindow>
		{/if}
	</section>

</div>

<Modal bind:open={downloadOpen} title="Unduh nilai" size="sm">
	{#if !loading && appliedQuery !== buildQueryParams()}
		<p class="t-sm mb-4 text-[var(--status-warning)]">Tekan tombol cari dulu agar pencarian ikut diterapkan.</p>
	{/if}
	<div class="grid gap-5">
		<div>
			<h3 class="card-title">Rekap nilai</h3>
			<div class="mt-2 flex flex-wrap items-center justify-between gap-3">
				<SegmentedControl options={formatOptions} bind:value={scoreFormat} ariaLabel="Bentuk berkas rekap nilai" compact />
				<Button disabled={!canExport} loading={exportingScores} onclick={handleExportScores}><Icon name="download" size={16} /> Unduh</Button>
			</div>
		</div>
		<div class="border-t border-[var(--border-default)] pt-5">
			<h3 class="card-title">Jawaban esai</h3>
			<div class="mt-2 flex flex-wrap items-center justify-between gap-3">
				<SegmentedControl options={formatOptions} bind:value={essayFormat} ariaLabel="Bentuk berkas jawaban esai" compact />
				<Button variant="secondary" disabled={!canExport} loading={exportingEssays} onclick={handleExportEssays}><Icon name="download" size={16} /> Unduh</Button>
			</div>
		</div>
	</div>
</Modal>

<style>
	.filters { display: grid; gap: .625rem; padding: .875rem 1rem; border-bottom: 1px solid var(--border-default); }
	.search { display: flex; gap: .5rem; }
	.search > :global(:first-child) { flex: 1; min-width: 0; }
	@media (min-width: 64rem) {
		.filters { grid-template-columns: minmax(12rem, 1.3fr) minmax(0, 1.3fr) minmax(0, .8fr) minmax(0, .8fr) auto; align-items: center; padding-inline: 1.25rem; }
	}
</style>
