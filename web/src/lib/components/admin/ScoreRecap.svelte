<script lang="ts">
	import AbilityDialog from '#lib/components/results/AbilityDialog.svelte';
	import LoadIssue from '#lib/components/admin/LoadIssue.svelte';
	import PageWindow from '#lib/components/admin/PageWindow.svelte';
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import { isPendingEssayCount } from '#lib/utils/essay-grading.js';
	import { apiDownloadBlob, apiRequest } from '#lib/api/client.js';
	import { authState } from '#lib/stores/auth.svelte.js';
	import { toastState } from '#lib/stores/toast.svelte.js';
	import { RESULT_KIND_LABEL, type ClassRoom, type ResultKind, type ExamResultRow, type ExamRoom, type ExamSession, type ResultPagination } from '#lib/types/api.js';
	import { getErrorMessage } from '#lib/utils/errors.js';
	import { formatDateTime, formatScore } from '#lib/utils/format.js';
	import SubmissionFailuresBanner from '#lib/components/domain/SubmissionFailuresBanner.svelte';
	import Button from '#lib/components/ui/Button.svelte';
	import Avatar from '#lib/components/ui/Avatar.svelte';
	import LinkButton from '#lib/components/ui/LinkButton.svelte';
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

	/** Teachers see the students of their own classes; the panitia sees everyone. */
	const { teacher = false }: { teacher?: boolean } = $props();
	const base = $derived(teacher ? '/teacher/teaching/results' : '/admin/results');
	const essays = $derived(teacher ? '/teacher?tab=analisis&view=koreksi&' : '/admin/results/essays?');

	type ExportFormat = 'xlsx' | 'pdf' | 'csv';

	let loading = $state(true);
	let loadError = $state('');
	let results = $state<ExamResultRow[]>([]);
	let sessionChoices = $state<(SelectOption<number> & { kind?: ResultKind })[]>([]);
	let classChoices = $state<SelectOption<number>[]>([]);
	let rooms = $state<ExamRoom[]>([]);

	let filterSessionId = $state<number>(0);
	let filterKind = $state<ResultKind | ''>('');
	let filterKelasId = $state<number>(0);
	let filterRuangId = $state<number>(0);
	let searchQuery = $state('');
	let appliedQuery = $state('');
	let resultRequest = 0;
	let resultPage = $state<ResultPagination>();
	let movingPage = $state(false);
	/** How many students of the chosen exam have handed in, so a running recap is not taken for a full one. */
	let progress = $state<{ submitted: number; expected: number } | null>(null);
	const canExport = $derived(!loading && !loadError && results.length > 0 && appliedQuery === buildQueryParams());

	let downloadOpen = $state(false);
	let scoreFormat = $state<ExportFormat>('xlsx');
	let essayFormat = $state<ExportFormat>('xlsx');
	let exportingScores = $state(false);
	let exportingSheets = $state(false);
	let opened = $state.raw<ExamResultRow>();
	const levels = $derived(results.length > 0 && results.every((r) => r.ability));
	let exportingEssays = $state(false);

	const formatOptions: ReadonlyArray<SegmentOption<ExportFormat>> = [
		{ value: 'xlsx', label: 'Excel' },
		{ value: 'pdf', label: 'PDF' },
		{ value: 'csv', label: 'CSV' }
	];

	const sessionOptions = $derived<ReadonlyArray<SelectOption<number>>>([
		{ value: 0, label: filterKind ? `Semua ${RESULT_KIND_LABEL[filterKind].toLowerCase()}` : 'Semua ujian' },
		...sessionChoices.filter((s) => !filterKind || s.kind === filterKind)
	]);

	const kindOptions: ReadonlyArray<SelectOption<ResultKind | ''>> = [
		{ value: '', label: 'Semua jenis' },
		...(Object.keys(RESULT_KIND_LABEL) as ResultKind[]).map((value) => ({ value, label: RESULT_KIND_LABEL[value] }))
	];
	// Schools that only hold semester exams need no such choice.
	// Practice and tests of ability show only when they are asked for, so then there is always a choice.
	const apart = $derived(sessionChoices.some((s) => s.kind === 'latihan' || s.kind === 'kemampuan'));
	const showKinds = $derived(filterKind !== '' || apart || new Set(sessionChoices.map((s) => s.kind)).size > 1);

	const classOptions = $derived<ReadonlyArray<SelectOption<number>>>([
		{ value: 0, label: 'Semua kelas' },
		...classChoices
	]);

	const roomOptions = $derived<ReadonlyArray<SelectOption<number>>>([
		{ value: 0, label: 'Semua ruang' },
		...rooms.map((r) => ({ value: r.id, label: r.nama_ruang }))
	]);

	const hasActiveFilters = $derived(
		filterKind !== '' || filterSessionId > 0 || filterKelasId > 0 || filterRuangId > 0 || searchQuery.trim().length > 0
	);

	function buildQueryParams(): string {
		const params = new URLSearchParams();
		if (filterKind) params.set('jenis', filterKind);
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
			if (teacher) {
				type Choice = { id: number; name: string; kind?: ResultKind };
				const { data } = await apiRequest<{ sessions?: Choice[]; classes?: Choice[] }>('/teacher/teaching/analysis-filters?for=scores');
				sessionChoices = (data.sessions ?? []).map(({ id, name, kind }) => ({ value: id, label: name, kind }));
				classChoices = (data.classes ?? []).map(({ id, name }) => ({ value: id, label: name }));
				await fetchResults();
				return;
			}
			const [sessRes, clsRes, rmRes] = await Promise.all([
				apiRequest<ExamSession[]>('/admin/exam-sessions'),
				apiRequest<ClassRoom[]>('/classes'),
				apiRequest<ExamRoom[]>('/rooms')
			]);
			sessionChoices = (Array.isArray(sessRes.data) ? sessRes.data : []).map((s) => ({
				value: s.id,
				kind: s.kemampuan ? 'kemampuan' : s.latihan ? 'latihan' : s.jenis,
				label: s.exam_nama && s.nama && s.exam_nama !== s.nama ? `${s.exam_nama}, ${s.nama}` : s.exam_nama || s.nama
			}));
			classChoices = (Array.isArray(clsRes.data) ? clsRes.data : []).map((c) => ({ value: c.id, label: c.nama_kelas }));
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
		if (!paging) void loadProgress(request);
		try {
			const res = await apiRequest<ExamResultRow[]>(`${base}?${params}`);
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

	async function loadProgress(request: number): Promise<void> {
		progress = null;
		if (filterSessionId <= 0) return;
		const params = new URLSearchParams({ session_id: String(filterSessionId) });
		if (filterKelasId > 0) params.set('kelas_id', String(filterKelasId));
		try {
			const { data } = await apiRequest<{ submitted: number; expected: number }>(`${base}/progress?${params}`);
			if (request === resultRequest) progress = data;
		} catch {
			// The scores are the point of this page; without the count they still stand.
		}
	}

	function resetFilters(): void {
		filterKind = '';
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
				`${base}/export/${scoreFormat}${downloadQuery()}`,
				`rekap_hasil_ujian.${scoreFormat}`
			);
			toastState.success(`Rekap nilai (${scoreFormat.toUpperCase()}) berhasil diunduh.`);
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Gagal mengunduh rekap nilai.'));
		} finally {
			exportingScores = false;
		}
	}

	async function handleExportSheets(): Promise<void> {
		exportingSheets = true;
		try {
			await apiDownloadBlob(`${base}/export/lembar${downloadQuery()}`, 'lembar-hasil.pdf');
			toastState.success('Lembar hasil tiap siswa berhasil diunduh.');
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Gagal mengunduh lembar hasil.'));
		} finally {
			exportingSheets = false;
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

	function verdict(row: ExamResultRow): { tone: 'success' | 'warning' | 'danger' | 'neutral'; label: string } {
		if (row.awaiting_correction) return { tone: 'warning', label: 'Menunggu koreksi' };
		if (row.tuntas === true) return { tone: 'success', label: 'Tuntas' };
		if (row.tuntas === false) return { tone: 'danger', label: 'Belum tuntas' };
		return { tone: 'neutral', label: statusLabel(row.status) };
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

	function scoreSourceLabel(source?: string | null, essays = false): string {
		// An essay always makes the source mixed, so it says nothing unusual there.
		if (source === 'server' || (source === 'mixed' && essays)) return '';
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

<div class="flex flex-col gap-6">
	<PageHead title={teacher ? 'Nilai siswa' : 'Rekap nilai'}>
		{#if teacher}<LinkButton variant="secondary" href="/teacher?tab=nilai&view=tryout">Tryout</LinkButton>{/if}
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
			{#if showKinds}<Select ariaLabel="Jenis" options={kindOptions} bind:value={filterKind} onchange={() => { if (sessionChoices.some((s) => s.value === filterSessionId && s.kind !== filterKind) && filterKind) filterSessionId = 0; void fetchResults(); }} />{/if}
			<Select ariaLabel="Ujian" options={sessionOptions} bind:value={filterSessionId} onchange={() => void fetchResults()} />
			<Select ariaLabel="Kelas" options={classOptions} bind:value={filterKelasId} onchange={() => void fetchResults()} />
			{#if !teacher}<Select ariaLabel="Ruang" options={roomOptions} bind:value={filterRuangId} onchange={() => void fetchResults()} />{/if}
			{#if hasActiveFilters}<Button variant="ghost" onclick={resetFilters} disabled={loading}>Hapus pilihan</Button>{/if}
		</form>
		{#if progress && progress.expected > 0}
			<p class="t-sm border-b border-[var(--border-default)] px-5 py-3 {progress.submitted < progress.expected ? 'text-[var(--status-warning)]' : 'text-[var(--text-secondary)]'}" role="status">
				{progress.submitted < progress.expected
					? `${progress.submitted} dari ${progress.expected} siswa sudah mengumpulkan.`
					: `Semua ${progress.expected} siswa sudah mengumpulkan.`}
			</p>
		{/if}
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
					icon="bar-chart"
					title="Belum ada hasil ujian"
					description={apart ? 'Hasil latihan dan tes kemampuan tidak termasuk nilai. Pilih jenisnya di atas untuk melihatnya.' : teacher ? 'Nilai siswa muncul di sini begitu mereka mengumpulkan jawaban.' : ''}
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
							<th scope="col" class="py-2.5 text-right">{levels ? 'Hasil' : 'Nilai'}</th>
						</tr></thead>
						<tbody class="divide-y divide-[var(--border-default)]">
							{#each visible as row (row.id)}
								{@const pending = isPendingEssayCount(row.pending_essay_count)}
								{@const result = verdict(row)}
								{@const source = scoreSourceLabel(row.score_source, row.has_essays)}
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
										<div class="flex flex-col items-start gap-1">
											<StatusBadge tone={result.tone}>{result.label}</StatusBadge>
											<p class="t-dense text-[var(--text-muted)]">
												{#if row.kkm}<span class="tabular">KKM {row.kkm.toLocaleString('id-ID')}</span>{/if}
												{#if row.has_essays}
													<a href={`${essays}no_id=${encodeURIComponent(row.no_id)}&hasil_tes_id=${row.id}${pending ? '&status=pending' : ''}`}
														aria-label={`${pending ? 'Koreksi' : 'Lihat'} esai ${row.nama_peserta}, ${exam}`} class="ml-2 font-medium text-[var(--accent)] hover:underline">{pending ? 'Koreksi esai' : 'Lihat esai'}</a>
												{/if}
											</p>
										</div>
									</td>
									<td data-label={row.ability ? 'Hasil' : 'Nilai'} class="py-2.5 lg:text-right">
										<div>
											{#if row.ability}
												<button type="button" class="t-body font-semibold text-[var(--accent)] hover:underline lg:text-right" onclick={() => (opened = row)}>{row.ability.title}<span class="sr-only">, buka hasil {row.nama_peserta}</span></button>
											{:else if formatScore(row.nilai_sementara)}
												<span class="tabular text-[1.0625rem] text-[var(--text-secondary)]">{formatScore(row.nilai_sementara)}</span>
												<span class="t-dense block text-[var(--text-muted)]">Nilai sementara, {row.pending_essay_count} esai belum dinilai</span>
											{:else}
												<strong class="tabular text-[1.0625rem] font-semibold">{formatScore(row.nilai) || '–'}</strong>
											{/if}
											{#if source}<span class="t-dense block text-[var(--status-warning)]">{source}</span>{/if}
										</div>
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

{#if opened?.ability}
	{@const row = opened}
	<AbilityDialog name={row.nama_peserta} detail={[row.no_id, row.nama_kelas, row.exam_nama || row.nama_mapel].filter((part) => part && part !== '—').join(', ')} result={opened.ability}
		sheet={`${base}/export/lembar?hasil_tes_id=${row.id}`} onclose={() => (opened = undefined)} />
{/if}

<Modal bind:open={downloadOpen} title={levels ? 'Unduh hasil' : 'Unduh nilai'} size="sm">
	{#if !loading && appliedQuery !== buildQueryParams()}
		<p class="t-sm mb-4 text-[var(--status-warning)]">Tekan tombol cari dulu agar pencarian ikut diterapkan.</p>
	{/if}
	<div class="grid gap-5">
		<div>
			<h3 class="card-title">{levels ? 'Daftar hasil' : 'Rekap nilai'}</h3>
			<div class="mt-2 flex flex-wrap items-center justify-between gap-3">
				<SegmentedControl options={formatOptions} bind:value={scoreFormat} ariaLabel="Bentuk berkas rekap nilai" compact />
				<Button disabled={!canExport} loading={exportingScores} onclick={handleExportScores}><Icon name="download" size={16} /> Unduh</Button>
			</div>
		</div>
		{#if levels}
		<div class="border-t border-[var(--border-default)] pt-5">
			<h3 class="card-title">Lembar tiap siswa</h3>
			<div class="mt-2 flex flex-wrap items-center justify-between gap-3">
				<p class="t-sm text-[var(--text-secondary)]">PDF, satu halaman per siswa untuk dibagikan.</p>
				<Button variant="secondary" disabled={!canExport} loading={exportingSheets} onclick={handleExportSheets}><Icon name="download" size={16} /> Unduh</Button>
			</div>
		</div>
		{/if}
		{#if !teacher}
		<div class="border-t border-[var(--border-default)] pt-5">
			<h3 class="card-title">Jawaban esai</h3>
			<div class="mt-2 flex flex-wrap items-center justify-between gap-3">
				<SegmentedControl options={formatOptions} bind:value={essayFormat} ariaLabel="Bentuk berkas jawaban esai" compact />
				<Button variant="secondary" disabled={!canExport} loading={exportingEssays} onclick={handleExportEssays}><Icon name="download" size={16} /> Unduh</Button>
			</div>
		</div>
		{/if}
	</div>
</Modal>

<style>
	.filters { display: grid; gap: .625rem; padding: .875rem 1rem; border-bottom: 1px solid var(--border-default); }
	.search { display: flex; gap: .5rem; }
	.search > :global(:first-child) { flex: 1; min-width: 0; }
	@media (min-width: 64rem) {
		.filters { grid-template-columns: minmax(12rem, 1.4fr); grid-auto-flow: column; grid-auto-columns: minmax(0, 1fr); align-items: center; padding-inline: 1.25rem; }
	}
</style>
