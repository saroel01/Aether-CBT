<script lang="ts">
	import LoadIssue from '#lib/components/admin/LoadIssue.svelte';
	import PageWindow from '#lib/components/admin/PageWindow.svelte';
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { apiDownloadBlob, apiRequest } from '#lib/api/client.js';
	import { authState } from '#lib/stores/auth.svelte.js';
	import { draftEssayPoints, essayDraftKey, needsGradeReason, essayGradeLabel, isPendingEssayCount } from '#lib/utils/essay-grading.js';
	import { formatDateTime, formatScore } from '#lib/utils/format.js';
	import { toastState } from '#lib/stores/toast.svelte.js';
	import type { ClassRoom, EssayAnswer, GradeEssayResponse, ResultPagination, Subject } from '#lib/types/api.js';
	import { ApiError, getErrorMessage } from '#lib/utils/errors.js';
	import ConfirmDialog from '#lib/components/ui/ConfirmDialog.svelte';
	import Input from '#lib/components/ui/Input.svelte';
	import Avatar from '#lib/components/ui/Avatar.svelte';
	import Button from '#lib/components/ui/Button.svelte';
	import EmptyState from '#lib/components/ui/EmptyState.svelte';
	import Icon from '#lib/components/ui/Icon.svelte';
	import SegmentedControl, { type SegmentOption } from '#lib/components/ui/SegmentedControl.svelte';
	import Select, { type SelectOption } from '#lib/components/ui/Select.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';

	const { teacher = false }: { teacher?: boolean } = $props();
	const listPath = $derived(teacher ? '/teacher/teaching/essays' : '/admin/results/essays');
	const viewPath = $derived.by(() => {
		const url = new URL(page.url.href);
		url.searchParams.delete('no_id');
		url.searchParams.delete('hasil_tes_id');
		return url.pathname + url.search;
	});
	const backPath = $derived.by(() => {
		if (!teacher) return '/admin/results' + (waveId ? '?session_id=' + waveId : '');
		const url = new URL(page.url.href);
		for (const key of ['view', 'no_id', 'hasil_tes_id', 'status']) url.searchParams.delete(key);
		return url.pathname + url.search;
	});
	const waveId = $derived(safeId(page.url.searchParams.get('session_id')));
	function safeId(input: string | null) {
		const parsed = Number(input);
		return Number.isSafeInteger(parsed) && parsed > 0 ? parsed : 0;
	}
	const canGrade = $derived(authState.role === 'admin' || authState.role === 'superadmin' ||
		(teacher && authState.role === 'teacher'));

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
	let resultPage = $state<ResultPagination>();
	let movingPage = $state(false);
	let exportFormat = $state<ExportFormat>('xlsx');
	let exporting = $state(false);

	let draftScores = $state<Record<number, string>>({});
	let savingDetailId = $state<number | null>(null);
	let gradeReasons = $state<Record<number, string>>({});
	const unsaved = new Map<number, { key: string; points: string; reason: string }>();
	let reviewFilter = $state<'all' | 'pending'>('all');
	let confirmBlankId = $state<number | null>(null);
	let gradeError = $state('');
	let conflict = $state(false);
	let conflictDetailId: number | null = null;
	const focused = $derived(Boolean(filterNoId || filterResultId));
	const pending = $derived(resultPage?.pending ?? 0);
	const visibleItems = $derived(reviewFilter === 'pending' ? essays.filter(item => item.grading_state === 'pending') : essays);
	const blankToConfirm = $derived(essays.find(item => item.detail_id === confirmBlankId));
	const reviewOptions = [
		{ value: 'all' as const, label: 'Semua jawaban' },
		{ value: 'pending' as const, label: 'Perlu dikoreksi' }
	];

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
		if (teacher) { await fetchEssays(); return; }
		const [clRes, mpRes] = await Promise.allSettled([
			apiRequest<ClassRoom[]>('/classes', { raw401: true }),
			apiRequest<Subject[]>('/mapel', { raw401: true }),
			fetchEssays()
		]);
		if (clRes.status === 'fulfilled' && Array.isArray(clRes.value.data)) classes = clRes.value.data;
		if (mpRes.status === 'fulfilled' && Array.isArray(mpRes.value.data)) subjects = mpRes.value.data;
	}

	function essayQuery() {
		const params = new URLSearchParams();
		const chosenClass = teacher ? safeId(page.url.searchParams.get('class_id')) : filterKelasId;
		if (chosenClass > 0) params.set('kelas_id', String(chosenClass));
		if (waveId) params.set('session_id', String(waveId));
		const selectedPackage = page.url.searchParams.get('package_id');
		if (selectedPackage) params.set('package_id', selectedPackage);
		if (reviewFilter === 'pending') params.set('grading_state', 'pending');
		if (filterMapelId > 0) params.set('mapel_id', String(filterMapelId));
		if (filterNoId) params.set('no_id', filterNoId);
		if (filterResultId) params.set('hasil_tes_id', filterResultId);
		return params.size ? `?${params.toString()}` : '';
	}

	async function fetchEssays(savedId?: number, requestedPage = 1, paging = false): Promise<void> {
		const discardId = savedId ?? conflictDetailId;
		for (const item of essays) {
			const id = item.detail_id;
			const initial = draftEssayPoints(item.grading_state, item.awarded_points);
			const points = draftScores[id] ?? initial;
			const reason = gradeReasons[id] ?? '';
			if (id !== discardId && item.can_grade !== false && (points !== initial || reason !== '')) {
				unsaved.set(id, { key: essayDraftKey(item), points, reason });
			} else {
				unsaved.delete(id);
			}
		}
		if (discardId != null) unsaved.delete(discardId);
		const request = ++requestNumber;
		movingPage = paging;
		loading = true;
		loadError = '';
		gradeError = '';
		conflict = false;
		conflictDetailId = null;
		try {
			const query = new URLSearchParams(essayQuery());
			query.set('page', String(requestedPage));
			query.set('page_size', '8');
			const res = await apiRequest<EssayAnswer[]>(`${listPath}?${query}`);
			if (request !== requestNumber) return;
			if (!res.pagination || !Array.isArray(res.data)) throw new Error('Server belum mendukung halaman koreksi esai.');
			resultPage = res.pagination;
			const fresh = res.data;
			const nextDrafts: Record<number, string> = {};
			const nextReasons: Record<number, string> = {};
			for (const item of fresh) {
				const id = item.detail_id;
				const draft = unsaved.get(id);
				const keep = draft && item.can_grade !== false && draft.key === essayDraftKey(item);
				nextDrafts[id] = keep ? draft.points : draftEssayPoints(item.grading_state, item.awarded_points);
				if (keep) nextReasons[id] = draft.reason;
				else unsaved.delete(id);
			}
			essays = fresh;
			draftScores = nextDrafts;
			gradeReasons = nextReasons;
		} catch (err: unknown) {
			if (request === requestNumber) loadError = getErrorMessage(err, 'Gagal memuat jawaban esai peserta.');
		} finally {
			if (request === requestNumber) loading = false;
		}
	}

	function clearStudentFilter(): void {
		filterNoId = '';
		filterResultId = '';
		void goto(viewPath, { replaceState: true });
		void fetchEssays();
	}

	function setReviewFilter(value: 'all' | 'pending') {
		if (savingDetailId !== null || confirmBlankId !== null || value === reviewFilter) return;
		reviewFilter = value;
		void fetchEssays();
	}

	async function saveGrade(item: EssayAnswer, blankConfirmed = false): Promise<void> {
		if (loading || savingDetailId !== null || conflict || !canGrade || item.can_grade === false) return;
		const raw = draftScores[item.detail_id] ?? '';
		const pts = Number(raw);
		const reason = gradeReasons[item.detail_id]?.trim() ?? '';
		if (!raw.trim() || !Number.isFinite(pts) || pts < 0 || pts > item.max_points) {
			gradeError = `Nilai harus berada antara 0 dan ${item.max_points}.`;
			return;
		}
		if (needsGradeReason(item.grading_state, item.grade_version) && !reason) {
			gradeError = 'Isi alasan koreksi terlebih dahulu.';
			return;
		}
		if (item.grading_state === 'blank' && !blankConfirmed) {
			confirmBlankId = item.detail_id;
			return;
		}
		confirmBlankId = null;
		savingDetailId = item.detail_id;
		gradeError = '';
		try {
			const res = await apiRequest<GradeEssayResponse>(listPath + '/grade', {
				method: 'POST',
				body: {
					detail_id: item.detail_id,
					awarded_points: pts,
					version: item.grade_version ?? 0,
					reason
				}
			});
			if (res.data.hasil_tes_id !== item.hasil_tes_id || !Number.isFinite(res.data.new_total_skor)) {
				throw new Error('Perubahan belum terkonfirmasi. Segarkan untuk memeriksa nilai terakhir.');
			}
			toastState.success(isPendingEssayCount(res.data.pending_essay_count) ?
				`Nilai disimpan. Masih ada ${res.data.pending_essay_count} esai peserta ini yang perlu dikoreksi.` :
				res.data.nilai == null ? 'Nilai disimpan.' : `Nilai disimpan. Nilai akhir siswa ini ${formatScore(res.data.nilai)}.`);
			await fetchEssays(item.detail_id, resultPage?.page ?? 1, true);
		} catch (err: unknown) {
			conflict = err instanceof ApiError && err.status === 409;
			conflictDetailId = conflict ? item.detail_id : null;
			gradeError = conflict ? 'Nilai sudah berubah atau belum dapat dikoreksi di server ini. Segarkan sebelum mencoba lagi.' :
				getErrorMessage(err, 'Gagal menyimpan nilai esai.');
		} finally {
			savingDetailId = null;
		}
	}

	async function handleExport(): Promise<void> {
		exporting = true;
		try {
			const query = new URLSearchParams(essayQuery());
			query.set('complete_only', '1');
			await apiDownloadBlob(`/admin/results/export-essay/${exportFormat}?${query}`, `rekap_esai.${exportFormat}`);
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
		reviewFilter = page.url.searchParams.get('status') === 'pending' ? 'pending' : 'all';
		void loadFiltersAndEssays();
	});
</script>

<div class="flex flex-col gap-6">
	<div class="flex flex-wrap items-end justify-between gap-4">
		<div>
			<a
				href={backPath}
				class="ui-transition t-sm inline-flex items-center gap-1.5 font-medium text-[var(--accent)] hover:underline"
			>
				<Icon name="arrow-left" size={14} />
				<span>{teacher ? 'Analisis' : 'Rekap nilai'}</span>
			</a>
			<h1 class="t-section mt-1 text-[var(--text-primary)]">Koreksi esai</h1>
		</div>
		{#if !teacher}
		<div class="flex flex-wrap items-center gap-2.5">
			<SegmentedControl options={formatOptions} bind:value={exportFormat} ariaLabel="Format unduhan esai" compact />
			<Button variant="secondary" size="sm" disabled={loading || Boolean(loadError) || !essays.length || savingDetailId !== null} loading={exporting} onclick={handleExport}>
				<Icon name="download" size={15} />
				<span>Unduh</span>
			</Button>
		</div>
		{/if}
	</div>

	{#if focused}
		<div class="flex flex-wrap items-center justify-between gap-compact border-y border-[var(--border-default)] py-related">
			<p class="t-sm text-[var(--text-primary)]">
				{#if filterNoId}Nomor <span class="tabular font-semibold">{filterNoId}</span>{:else}Satu hasil ujian{/if}
			</p>
			<Button variant="ghost" size="sm" disabled={savingDetailId !== null} onclick={clearStudentFilter}>Tampilkan semua siswa</Button>
		</div>
	{/if}

	{#if !teacher && !focused}
	<div class="grid grid-cols-1 gap-4 card p-4 sm:grid-cols-3 sm:items-end">
		<Select disabled={savingDetailId !== null} label="Kelas" options={classOptions} bind:value={filterKelasId} onchange={() => void fetchEssays()} />
		<Select disabled={savingDetailId !== null} label="Mata pelajaran" options={subjectOptions} bind:value={filterMapelId} onchange={() => void fetchEssays()} />
		<div class="flex justify-end">
			<Button variant="secondary" disabled={loading || savingDetailId !== null} onclick={() => void fetchEssays()}>
				<Icon name="refresh" size={15} />
				<span>Segarkan</span>
			</Button>
		</div>
	</div>
	{/if}

	<div class="flex flex-wrap items-center justify-between gap-compact">
		<div inert={savingDetailId !== null}>
			<SegmentedControl options={reviewOptions} value={reviewFilter} ariaLabel="Status koreksi" onchange={setReviewFilter} compact />
		</div>
		{#if pending > 0}
			<p class="t-sm text-[var(--status-warning)]">{pending} jawaban perlu dikoreksi</p>
		{/if}
		{#if teacher || focused}
			<Button variant="secondary" size="sm" disabled={loading || savingDetailId !== null} onclick={() => void fetchEssays()}>
				<Icon name="refresh" size={15} />Segarkan
			</Button>
		{/if}
	</div>
	{#if gradeError}
		<p role="alert" class="t-sm rounded-lg bg-[var(--status-danger-soft)] p-field text-[var(--status-danger)]">{gradeError}</p>
	{/if}

	{#if loading && !movingPage}
		<Spinner label="Memuat jawaban esai…" />
	{:else if loadError}
		<LoadIssue message={loadError} retry={loadFiltersAndEssays} />
	{:else if visibleItems.length === 0}
		<div class="card">
			<EmptyState
				icon="essay"
				title={reviewFilter === 'pending' ? 'Tidak ada esai yang perlu dikoreksi' :
					filterNoId || filterResultId || filterKelasId || filterMapelId ? 'Tidak ada jawaban yang cocok' : 'Belum ada jawaban esai'}
				description={reviewFilter === 'pending' ? undefined : teacher ? 'Jawaban muncul setelah ujian selesai.' : undefined}
			/>
		</div>
	{:else}
		<div class="overflow-hidden card">
			<PageWindow items={visibleItems} unit="jawaban" size={8} server={resultPage && { info: resultPage, busy: loading || savingDetailId !== null || confirmBlankId !== null, move: (p) => void fetchEssays(undefined, p, true) }}>
				{#snippet children(visible)}
					{#each visible as item (item.detail_id)}
						<article class="flex min-w-0 flex-col gap-field border-b border-[var(--border-default)] p-field [overflow-wrap:anywhere] sm:p-group">
							<div class="flex flex-wrap items-baseline justify-between gap-2">
								<div class="flex min-w-0 items-center gap-3"><Avatar name={item.nama_peserta} /><div class="min-w-0">
									<h2 class="t-body font-semibold text-[var(--text-primary)]">
										{item.nama_peserta} <span class="tabular font-normal text-[var(--text-muted)]">({item.no_id})</span>
									</h2>
									<p class="t-sm text-[var(--text-muted)]">
										{[item.nama_kelas, item.nama_mapel, item.exam_nama, item.session_nama].filter(Boolean).join(', ')}
									</p>
								</div></div>
								<div class="t-sm tabular text-[var(--text-secondary)]">
									{#if item.grading_state}
										<p class={item.grading_state === 'pending' ? 'font-semibold text-[var(--status-warning)]' : 'font-medium'}>{essayGradeLabel(item.grading_state)}</p>
									{/if}
									{#if item.grading_state === 'pending' || item.grading_state === 'blank'}
										<p>Maksimal {item.max_points}</p>
									{:else}
										<p>Skor: {item.awarded_points} / {item.max_points}</p>
									{/if}
								</div>
							</div>

							<div class="rounded-lg bg-[var(--bg-subtle)]/60 p-3.5">
								<p class="t-sm font-medium text-[var(--text-muted)]">Pertanyaan</p>
								<p class="t-body prose-measure mt-1 text-[var(--text-primary)]">{item.question_text}</p>
							</div>

							{#if item.rubric}
								<details class="t-sm rounded-lg border border-[var(--border-default)] p-3.5" open={item.grading_state === 'pending'}>
									<summary class="cursor-pointer font-medium text-[var(--text-secondary)]">Pedoman penilaian</summary>
									<p class="t-body prose-measure mt-1 whitespace-pre-wrap text-[var(--text-primary)]">{item.rubric}</p>
								</details>
							{/if}

							<div>
								<p class="t-sm font-medium text-[var(--text-muted)]">Jawaban siswa</p>
								<p class="t-body prose-measure mt-1 whitespace-pre-wrap text-[var(--text-primary)]">
									{item.user_answer || (item.grading_state === 'blank' ? 'Tidak ada jawaban.' : 'Jawaban tidak tersedia.')}
								</p>
							</div>

							{#if item.last_grade?.at}
								<details class="t-sm border-y border-[var(--border-default)] py-related text-[var(--text-secondary)]">
									<summary class="cursor-pointer font-medium">Koreksi terakhir</summary>
									<div class="mt-related">
										<p>{item.last_grade.actor_name || 'Petugas ujian'} · {formatDateTime(item.last_grade.at)}</p>
										{#if item.last_grade.reason}<p class="whitespace-pre-wrap [overflow-wrap:anywhere]">{item.last_grade.reason}</p>{/if}
									</div>
								</details>
							{/if}

							{#if canGrade && item.can_grade !== false}
							<div class="grid grid-cols-1 items-end gap-compact border-t border-[var(--border-default)] pt-field sm:grid-cols-[8rem_minmax(0,1fr)_auto]">
								<div>
									<label for={`score-${item.detail_id}`} class="t-sm mb-1 block font-medium text-[var(--text-secondary)]">Skor (maks {item.max_points})</label>
									<input
										id={`score-${item.detail_id}`}
										type="number" disabled={loading || savingDetailId !== null || conflict}
										min="0" max={item.max_points} step="any"
										value={draftScores[item.detail_id] ?? ''}
										oninput={(e) => {
											draftScores = { ...draftScores, [item.detail_id]: e.currentTarget.value };
										}}
										class="ui-transition tabular h-11 w-full rounded-xl border border-[var(--border-control)] bg-[var(--bg-surface)] px-3 t-body text-[var(--text-primary)] focus:border-[var(--accent)]"
									/>
								</div>
								{#if needsGradeReason(item.grading_state, item.grade_version)}
									<Input label="Alasan koreksi" value={gradeReasons[item.detail_id] ?? ''} maxlength={500}
										disabled={loading || savingDetailId !== null || conflict} oninput={e => {
											gradeReasons = { ...gradeReasons, [item.detail_id]: e.currentTarget.value };
										}} />
								{:else}
									<span class="hidden sm:block"></span>
								{/if}
								<Button
									variant="primary" size="sm"
									disabled={savingDetailId !== null || conflict || !draftScores[item.detail_id]?.trim() ||
										(needsGradeReason(item.grading_state, item.grade_version) && !gradeReasons[item.detail_id]?.trim())}
									loading={savingDetailId === item.detail_id}
									onclick={() => void saveGrade(item)}
								>
									<Icon name="check" size={15} /><span>Simpan nilai</span>
								</Button>
							</div>
							{:else if canGrade && item.can_grade === false && item.grading_state === 'pending'}
								<p class="t-sm text-[var(--text-muted)]">Koreksi belum tersedia di server ini.</p>
							{/if}
						</article>
					{/each}
				{/snippet}
			</PageWindow>
		</div>
	{/if}
</div>


{#if blankToConfirm}
	<ConfirmDialog open title="Beri skor pada jawaban kosong?"
		message={blankToConfirm.nama_peserta + ' tidak menjawab soal ini. Skor dan alasan akan disimpan sebagai koreksi.'}
		confirmLabel="Simpan nilai" variant="primary" oncancel={() => confirmBlankId = null}
		onconfirm={() => { if (blankToConfirm) void saveGrade(blankToConfirm, true); }} />
{/if}
