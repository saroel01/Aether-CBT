<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { apiDownloadBlob, apiRequest } from '#lib/api/client.js';
	import { loadSchoolTimezone } from '#lib/api/school.js';
	import { toastState } from '#lib/stores/toast.svelte.js';
	import { ApiError, getErrorMessage } from '#lib/utils/errors.js';
	import { formatDateTime, formatTime, schoolZoneLabel, type SchoolTimezone } from '#lib/utils/format.js';
	import { QUIZ_STATE, type QuizDetail, type QuizKind } from '#lib/utils/quiz.js';
	import LoadIssue from '#lib/components/admin/LoadIssue.svelte';
	import SubmissionFailuresBanner from '#lib/components/domain/SubmissionFailuresBanner.svelte';
	import LiveLayout from '#lib/components/supervision/LiveLayout.svelte';
	import StudentBoard from '#lib/components/supervision/StudentBoard.svelte';
	import TokenCard from '#lib/components/supervision/TokenCard.svelte';
	import Button from '#lib/components/ui/Button.svelte';
	import ConfirmDialog from '#lib/components/ui/ConfirmDialog.svelte';
	import Icon from '#lib/components/ui/Icon.svelte';
	import LinkButton from '#lib/components/ui/LinkButton.svelte';
	import Modal from '#lib/components/ui/Modal.svelte';
	import PageHead from '#lib/components/ui/PageHead.svelte';
	import SegmentedControl from '#lib/components/ui/SegmentedControl.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';
	import StatusBadge from '#lib/components/ui/StatusBadge.svelte';
	import FollowUp from './FollowUp.svelte';
	import AbilityScores from './AbilityScores.svelte';
	import QuizScores from './QuizScores.svelte';
	import RenameQuiz from './RenameQuiz.svelte';

	/** Mount it again for another quiz. */
	const { id }: { id: number } = $props();
	const base = $derived(`/teacher/quizzes/${id}`);

	let detail = $state.raw<QuizDetail>();
	let zone = $state<SchoolTimezone>();
	let error = $state('');
	let gone = $state(false);
	let loading = $state(true);
	let view = $state<'live' | 'scores'>();
	let clock = $state(Date.now());
	let offset = 0;
	let busy = $state(false);
	let adding = $state(false);
	let ending = $state(false);
	let removing = $state(false);
	let renaming = $state(false);
	let planning = $state<QuizKind>();
	let downloading = $state<'xlsx' | 'lembar'>();
	let banner = $state<SubmissionFailuresBanner>();
	let inFlight: Promise<void> | undefined;

	const order = new Intl.Collator('id-ID', { numeric: true });
	const quiz = $derived(detail?.quiz);
	const root = $derived(detail?.family.find((q) => q.id === quiz?.root_id));
	const students = $derived([...(detail?.students ?? [])].sort((a, b) => order.compare(a.nama_kelas, b.nama_kelas) || order.compare(a.no_id, b.no_id)));
	const shownView = $derived(view ?? (quiz?.state === 'over' ? 'scores' : 'live'));
	const label = $derived(quiz ? (quiz.kind ? `${quiz.name}, ${quiz.label.toLowerCase()}` : quiz.name) : 'Ulangan');
	const opened = $derived(students.some((s) => s.is_logged_in || s.status === 'submitted'));
	const working = $derived(students.filter((s) => s.is_logged_in && s.status !== 'submitted').length);
	const due = $derived({
		susulan: detail?.scores.filter((s) => s.state === 'absent') ?? [],
		remedial: detail?.scores.filter((s) => s.passed === false && !s.remedial_state) ?? []
	});
	const left = $derived.by(() => {
		if (!quiz) return '';
		const minutes = Math.ceil((Date.parse(quiz.state === 'upcoming' ? quiz.start_at : quiz.end_at) - clock) / 60_000);
		if (minutes <= 0) return '';
		const text = minutes >= 1440 ? `${Math.floor(minutes / 1440)} hari` : minutes >= 60 ? `${Math.floor(minutes / 60)} jam ${minutes % 60} menit` : `${minutes} menit`;
		return quiz.state === 'upcoming' ? `Dibuka ${text} lagi` : `Ditutup ${text} lagi`;
	});

	async function read(): Promise<void> {
		try {
			const [{ data }, loadedZone] = await Promise.all([apiRequest<QuizDetail>(base), zone ?? loadSchoolTimezone()]);
			detail = data;
			zone = loadedZone;
			offset = Date.parse(data.now) - Date.now();
			clock = Date.now() + offset;
			error = '';
		} catch (e) {
			gone = e instanceof ApiError && e.status === 404;
			error = getErrorMessage(e, 'Ulangan belum dapat dimuat.');
		} finally { loading = false; }
	}

	/** After an action a poll that started earlier must not be taken for the new state. */
	async function load(fresh = false): Promise<void> {
		if (inFlight) {
			await inFlight;
			if (!fresh) return;
		}
		inFlight = read().finally(() => (inFlight = undefined));
		await inFlight;
	}

	async function act(run: () => Promise<unknown>, message: string, done: () => void): Promise<void> {
		if (busy) return;
		busy = true;
		try {
			await run();
			done();
			toastState.success(message);
		} catch (e) { toastState.error(getErrorMessage(e, 'Perubahan belum tersimpan.')); }
		finally { busy = false; }
		await load(true);
	}

	async function remove(): Promise<void> {
		if (busy) return;
		busy = true;
		try {
			await apiRequest(base, { method: 'DELETE' });
			toastState.success('Ulangan dihapus.');
			await goto(quiz?.kind ? `/teacher?tab=ulangan&id=${quiz.root_id}` : '/teacher?tab=ulangan', { replaceState: true });
		} catch (e) {
			toastState.error(getErrorMessage(e, 'Ulangan belum dihapus.'));
			removing = false;
		} finally { busy = false; }
	}

	async function download(what: 'xlsx' | 'lembar'): Promise<void> {
		downloading = what;
		try { await apiDownloadBlob(`${base}/scores/${what}`, what === 'xlsx' ? 'nilai-ulangan.xlsx' : 'lembar-hasil.pdf'); }
		catch (e) { toastState.error(getErrorMessage(e, 'Nilai belum dapat diunduh.')); }
		finally { downloading = undefined; }
	}

	onMount(() => {
		void load();
		const poll = setInterval(() => { if (!document.hidden && !gone && !busy) { void load(); void banner?.refresh(); } }, 5000);
		const tick = setInterval(() => (clock = Date.now() + offset), 1000);
		return () => { clearInterval(poll); clearInterval(tick); };
	});
</script>

<PageHead title={label} detail={quiz ? [quiz.subject === quiz.name ? '' : quiz.subject, quiz.classes.join(', ')].filter(Boolean).join(', ') : ''}>
	<LinkButton variant="secondary" href="/teacher?tab=ulangan"><Icon name="arrow-left" size={16} />Semua ulangan</LinkButton>
</PageHead>

{#if loading}
	<Spinner label="Memuat ulangan…" />
{:else if !detail || !quiz || !root || !zone}
	<div class="card mt-5 overflow-hidden"><LoadIssue message={error || 'Ulangan tidak ditemukan.'} retry={() => void load()} /></div>
{:else}
	{#if error}
		<p role="alert" class="t-body mt-4 rounded-xl bg-[var(--status-warning-soft)] p-4 text-[var(--status-warning)]">{error} Data belum diperbarui. Tindakan untuk siswa dijeda.</p>
	{/if}
	{#if detail.family.length > 1}
		<nav class="family" aria-label="Ulangan, susulan, dan remedial">
			{#each detail.family as q (q.id)}
				<a href={`/teacher?tab=ulangan&id=${q.id}`} aria-current={q.id === id ? 'page' : undefined} class="ui-transition t-sm">{q.kind ? q.label : 'Ulangan'}</a>
			{/each}
		</nav>
	{/if}

	<div class="status">
		<StatusBadge tone={QUIZ_STATE[quiz.state].tone}>{QUIZ_STATE[quiz.state].label}</StatusBadge>
		<p class="t-body tabular flex min-w-0 flex-wrap gap-x-3">
			{#if left}<strong class="font-semibold">{left}</strong>{/if}<span class="text-[var(--text-secondary)]">{formatDateTime(quiz.start_at, zone)} – {formatTime(quiz.end_at, zone).slice(0, 5)} {schoolZoneLabel(zone)}, {quiz.minutes} menit mengerjakan</span>
			{#if quiz.ability}<span class="text-[var(--text-secondary)]">Tes kemampuan</span>{/if}
			{#if quiz.practice}<span class="text-[var(--text-secondary)]">Latihan, {quiz.counted ? 'masuk nilai' : 'tidak masuk nilai'}</span>{/if}
		</p>
		<div class="acts">
			{#if quiz.state !== 'over'}<Button size="sm" variant="secondary" disabled={!!error} onclick={() => (adding = true)}><Icon name="clock-plus" size={16} />Tambah waktu</Button>{/if}
			{#if quiz.state === 'running'}<Button size="sm" variant="secondary" disabled={!!error} onclick={() => (ending = true)}>Akhiri</Button>{/if}
			{#if quiz.id === quiz.root_id}<Button size="sm" variant="secondary" disabled={!!error} onclick={() => (renaming = true)}><Icon name="edit" size={16} />Ubah</Button>{/if}
			{#if !opened && !(quiz.id === quiz.root_id && detail.family.length > 1)}<Button size="sm" variant="ghost" disabled={!!error} onclick={() => (removing = true)}><span class="text-[var(--status-danger)]">Hapus</span></Button>{/if}
		</div>
	</div>

	{#if root.state === 'over' && (detail.makeup || detail.remedial || detail.waiting)}
		<ul class="follow card">
			{#if detail.waiting}
				<li><p class="t-body"><strong>{detail.waiting} siswa</strong> menunggu esainya dikoreksi.</p>
					<LinkButton size="sm" variant="secondary" href="/teacher?tab=analisis&view=koreksi">Koreksi esai</LinkButton></li>
			{/if}
			{#if detail.makeup}
				<li><p class="t-body"><strong>{detail.makeup} siswa</strong> belum ikut ulangan ini.</p>
					<Button size="sm" variant="secondary" onclick={() => (planning = 'susulan')}>Adakan susulan</Button></li>
			{/if}
			{#if detail.remedial}
				<li><p class="t-body"><strong>{detail.remedial} siswa</strong> belum mencapai KKM.</p>
					<Button size="sm" variant="secondary" onclick={() => (planning = 'remedial')}>Adakan remedial</Button></li>
			{/if}
		</ul>
	{/if}

	<div class="views">
		<SegmentedControl ariaLabel="Tampilan" value={shownView} onchange={(v) => (view = v)}
			options={[{ value: 'live', label: quiz.state === 'over' ? 'Siswa' : 'Pantau siswa' }, { value: 'scores', label: root.ability ? 'Hasil' : 'Nilai' }]} />
		{#if shownView === 'scores'}
			<div class="flex flex-wrap gap-2">
				{#if root.ability}<Button size="sm" variant="secondary" loading={downloading === 'lembar'} disabled={!detail.scores.some((s) => s.ability)} onclick={() => void download('lembar')}><Icon name="download" size={16} />Lembar tiap siswa</Button>{/if}
				<Button size="sm" variant="secondary" loading={downloading === 'xlsx'} disabled={!detail.scores.length} onclick={() => void download('xlsx')}><Icon name="download" size={16} />Unduh Excel</Button>
			</div>
		{/if}
	</div>

	<div class="mt-4 empty:hidden"><SubmissionFailuresBanner bind:this={banner} {zone} base={base + '/supervision'} ondecided={() => void load(true)} /></div>

	{#if shownView === 'scores'}
		<div class="mt-4">{#if root.ability}<AbilityScores scores={detail.scores} {base} />{:else}<QuizScores scores={detail.scores} kkm={root.kkm} />{/if}</div>
	{:else if quiz.state === 'over'}
		<div class="mt-4 grid grid-cols-1 gap-4">
			<StudentBoard {students} sessionId={id} base={base + '/supervision'} canAct={!error} {zone} emptyHint="Pastikan siswa sudah terdaftar di kelasnya." onchanged={() => load(true)} />
		</div>
	{:else}
		<LiveLayout sideLabel="Token ulangan">
			{#snippet main()}
				<StudentBoard {students} sessionId={id} base={base + '/supervision'} canAct={!error} {zone} emptyHint="Pastikan siswa sudah terdaftar di kelasnya." onchanged={() => load(true)} />
			{/snippet}
			{#snippet side()}
				{#if detail?.session}<TokenCard session={detail.session} {label} zone={zone ?? null} disabled={Boolean(error)} />{/if}
				<div class="card p-5">
					<h2 class="card-title">Cara siswa masuk</h2>
					<ol class="t-sm mt-2 grid list-decimal gap-1.5 pl-4 text-[var(--text-secondary)]">
						<li>Buka halaman ujian di HP seperti biasa.</li>
						<li>Isi nomor siswa dan token di atas, atau pindai kode QR dari Tampilkan token.</li>
						<li>Pilih ulangan ini, lalu mulai.</li>
					</ol>
				</div>
			{/snippet}
		</LiveLayout>
	{/if}

	<Modal open={adding} title="Tambah waktu" size="sm" closeOnBackdrop={!busy} onclose={() => (adding = false)}>
		<p class="t-body mb-4 text-[var(--text-secondary)]">Waktu mengerjakan semua siswa yang belum mengumpulkan bertambah, termasuk yang sudah mulai.</p>
		<div class="grid grid-cols-2 gap-2 sm:grid-cols-4">
			{#each [5, 10, 15, 30] as minutes (minutes)}
				<Button variant="secondary" disabled={busy} onclick={() => void act(() => apiRequest(`${base}/extend`, { method: 'POST', body: { minutes } }), `Waktu ditambah ${minutes} menit.`, () => (adding = false))}>{minutes} menit</Button>
			{/each}
		</div>
	</Modal>
	<ConfirmDialog open={ending} title="Akhiri ulangan sekarang?" confirmLabel="Akhiri ulangan" variant="danger" loading={busy}
		message={working ? `${working} siswa masih mengerjakan. Jawaban mereka dikumpulkan otomatis dari HP-nya. Siswa yang belum masuk tidak bisa masuk lagi.` : 'Siswa yang belum masuk tidak bisa masuk lagi.'}
		onconfirm={() => void act(() => apiRequest(`${base}/end`, { method: 'POST' }), 'Ulangan diakhiri. Jawaban siswa dikumpulkan otomatis.', () => (ending = false))} oncancel={() => (ending = false)} />
	<ConfirmDialog open={removing} title="Hapus jadwal ini?" confirmLabel="Hapus" variant="danger" loading={busy}
		message="Belum ada siswa yang membukanya. Soalnya tetap tersimpan di menu Mengajar." onconfirm={() => void remove()} oncancel={() => (removing = false)} />
	{#if renaming}
		<RenameQuiz {root} fixedKkm={detail.family.some((q) => q.kind === 'remedial')} onclose={() => (renaming = false)} onsaved={() => {
			renaming = false;
			toastState.success('Perubahan disimpan.');
			void load(true);
		}} />
	{/if}
	{#if planning}
		<FollowUp {root} kind={planning} students={due[planning]} {zone} onclose={() => (planning = undefined)} oncreated={(next) => {
			toastState.success(planning === 'susulan' ? 'Susulan dibuat.' : 'Remedial dibuat.');
			planning = undefined;
			void goto(`/teacher?tab=ulangan&id=${next}`);
		}} />
	{/if}
{/if}

<style>
	.family { display: flex; gap: .25rem; margin-top: 1rem; overflow-x: auto; border-bottom: 1px solid var(--border-default); }
	.family a { padding: .625rem .875rem; font-weight: 500; white-space: nowrap; color: var(--text-secondary); border-bottom: 2px solid transparent; margin-bottom: -1px; }
	.family a:hover { color: var(--text-primary); }
	.family a[aria-current] { color: var(--accent); border-color: currentColor; font-weight: 600; }
	.family a:focus-visible { outline-offset: -2px; }
	.status { display: flex; flex-wrap: wrap; align-items: center; gap: .75rem; margin-top: 1.25rem; }
	.acts { display: flex; flex-wrap: wrap; gap: .5rem; }
	.views { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: .75rem; margin-top: 1.25rem; }
	.follow { margin-top: 1.25rem; }
	.follow li { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: .5rem 1rem; padding: .75rem 1.25rem; }
	.follow li + li { border-top: 1px solid var(--border-default); }
	.follow strong { font-weight: 600; }
	@media (min-width: 48rem) { .acts { margin-left: auto; } }
</style>
