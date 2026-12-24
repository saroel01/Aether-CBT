<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { apiDownloadBlob, apiRequest } from '#lib/api/client.js';
	import { loadSchoolTimezone } from '#lib/api/school.js';
	import { toastState } from '#lib/stores/toast.svelte.js';
	import type { RoomSessionSummary } from '#lib/types/api.js';
	import { ApiError, getErrorMessage } from '#lib/utils/errors.js';
	import { formatDateTime, formatTime, schoolZoneLabel, type SchoolTimezone } from '#lib/utils/format.js';
	import { QUIZ_STATE } from '#lib/utils/quiz.js';
	import { partWord, type TryoutBook, type TryoutPart } from '#lib/utils/tryout.js';
	import LoadIssue from '#lib/components/admin/LoadIssue.svelte';
	import TokenCard from '#lib/components/supervision/TokenCard.svelte';
	import Button from '#lib/components/ui/Button.svelte';
	import ConfirmDialog from '#lib/components/ui/ConfirmDialog.svelte';
	import Icon from '#lib/components/ui/Icon.svelte';
	import LinkButton from '#lib/components/ui/LinkButton.svelte';
	import Modal from '#lib/components/ui/Modal.svelte';
	import PageHead from '#lib/components/ui/PageHead.svelte';
	import RowMenu, { type RowAction } from '#lib/components/ui/RowMenu.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';
	import StatusBadge from '#lib/components/ui/StatusBadge.svelte';
	import SubjectMark from '#lib/components/ui/SubjectMark.svelte';
	import TryoutResults from './TryoutResults.svelte';
	import TryoutScores from './TryoutScores.svelte';

	/** Mount it again for another tryout. */
	const { id, teacher = false }: { id: number; teacher?: boolean } = $props();
	const base = $derived(`${teacher ? '/teacher' : '/admin'}/tryouts/${id}`);
	const back = $derived(teacher ? '/teacher?tab=nilai&view=tryout' : '/admin/tryouts');

	let book = $state.raw<TryoutBook>();
	let zone = $state<SchoolTimezone>();
	let error = $state('');
	let gone = $state(false);
	let loading = $state(true);
	let busy = $state(false);
	let adding = $state<TryoutPart>();
	let starting = $state<TryoutPart>();
	let rotating = $state(false);
	let removing = $state(false);
	let downloading = $state(false);

	const tryout = $derived(book?.tryout);
	const opened = $derived(book?.students.some((s) => s.scores.some((x) => !['absent', 'scheduled'].includes(x.state))));
	const over = $derived(tryout?.state === 'over');
	/** Students who take none of the electives have probably not been asked yet. */
	const undecided = $derived.by(() => {
		const electives = new Set(tryout?.parts.filter((p) => p.elective).map((p) => p.session_id));
		return electives.size && !over && !teacher ? (book?.students.filter((s) => !s.scores.some((x) => electives.has(x.session_id))).length ?? 0) : 0;
	});
	/** The token card shows the whole series. */
	const series = $derived.by((): RoomSessionSummary | null => {
		const first = tryout?.parts[0];
		if (!tryout?.token || !first) return null;
		const end = tryout.parts.reduce((last, p) => (Date.parse(p.end_at) > Date.parse(last) ? p.end_at : last), first.end_at);
		return { id, exam_id: 0, nama: '', exam_nama: tryout.name, waktu_mulai: first.start_at, waktu_selesai: end, token: tryout.token, status: 'terjadwal', has_package: true };
	});
	const menu = $derived.by((): RowAction[] => [
		...(over ? [] : [{ label: 'Ganti token', icon: 'ticket' as const, onselect: () => (rotating = true) }]),
		...(opened ? [] : [{ label: 'Hapus tryout', icon: 'trash' as const, danger: true, onselect: () => (removing = true) }])
	]);

	async function load(): Promise<void> {
		try {
			const [{ data }, loadedZone] = await Promise.all([apiRequest<TryoutBook>(base), zone ?? loadSchoolTimezone()]);
			book = data;
			zone = loadedZone;
			error = '';
		} catch (e) {
			gone = e instanceof ApiError && e.status === 404;
			error = getErrorMessage(e, 'Tryout belum dapat dimuat.');
		} finally { loading = false; }
	}

	async function act(run: () => Promise<unknown>, message: string): Promise<void> {
		if (busy) return;
		busy = true;
		try {
			await run();
			toastState.success(message);
			adding = starting = undefined;
			rotating = false;
			await load();
		} catch (e) { toastState.error(getErrorMessage(e, 'Perubahan belum tersimpan.')); }
		finally { busy = false; }
	}

	async function remove(): Promise<void> {
		if (busy) return;
		busy = true;
		try {
			await apiRequest(base, { method: 'DELETE' });
			toastState.success('Tryout dihapus.');
			await goto(back, { replaceState: true });
		} catch (e) {
			toastState.error(getErrorMessage(e, 'Tryout belum dihapus.'));
			removing = false;
		} finally { busy = false; }
	}

	async function download(): Promise<void> {
		downloading = true;
		try { await apiDownloadBlob(`${base}/scores/xlsx`, 'rekap-tryout.xlsx'); }
		catch (e) { toastState.error(getErrorMessage(e, 'Rekap belum dapat diunduh.')); }
		finally { downloading = false; }
	}

	onMount(() => {
		void load();
		const poll = setInterval(() => { if (!document.hidden && !gone && !busy) void load(); }, 15_000);
		return () => clearInterval(poll);
	});
</script>

<PageHead title={tryout?.name ?? 'Tryout'} detail={tryout?.classes.map((c) => c.name).join(', ') ?? ''}>
	<LinkButton variant="secondary" href={back}><Icon name="arrow-left" size={16} />Semua tryout</LinkButton>
	{#if tryout && !teacher}
		{#if !over}<LinkButton variant="secondary" href={`/admin/tryouts/form?id=${id}`}><Icon name="edit" size={16} />Ubah</LinkButton>{/if}
		{#if menu.length}<RowMenu label={tryout.name} actions={menu} />{/if}
	{/if}
</PageHead>

{#if loading}
	<div class="card mt-5"><Spinner label="Memuat tryout…" /></div>
{:else if !book || !tryout || !zone}
	<div class="card mt-5 overflow-hidden"><LoadIssue message={error || 'Tryout tidak ditemukan.'} retry={() => void load()} /></div>
{:else}
	{#if error}<p role="alert" class="t-body mt-4 rounded-xl bg-[var(--status-warning-soft)] p-4 text-[var(--status-warning)]">{error} Data belum diperbarui.</p>{/if}

	{#if undecided}
		<div class="mt-5 flex flex-wrap items-center justify-between gap-3 rounded-xl bg-[var(--status-warning-soft)] px-5 py-3">
			<p class="t-body text-[var(--status-warning)]"><strong class="font-semibold">{undecided} siswa</strong> belum punya mapel pilihan untuk tryout ini.</p>
			<LinkButton size="sm" variant="secondary" href="/admin/tryouts/electives"><Icon name="branch" size={16} />Atur mapel pilihan</LinkButton>
		</div>
	{/if}

	<div class="top" class:with-token={series && !over}>
		<section class="card overflow-hidden" aria-label={tryout.sequential ? 'Bagian' : 'Mapel'}>
			<ul>
				{#each tryout.parts as p (p.session_id)}
					<li class="part">
						<SubjectMark name={p.subject} />
						<div class="min-w-0">
							<p class="t-body font-semibold">{p.subject}{#if p.elective}<span class="font-normal text-[var(--text-muted)]">, pilihan</span>{/if}</p>
							<p class="t-sm tabular text-[var(--text-secondary)]">{formatDateTime(p.start_at, zone)} – {formatTime(p.end_at, zone).slice(0, 5)} {schoolZoneLabel(zone)}, {p.minutes} menit</p>
							{#if p.elective && !p.expected}
								<p class="t-sm font-medium text-[var(--status-warning)]">Belum ada siswa yang memilih mapel ini.{#if !teacher}{' '}<a class="underline underline-offset-2" href="/admin/tryouts/electives">Atur pilihan</a>{/if}</p>
							{:else}
								<p class="t-sm tabular text-[var(--text-muted)]">{p.state === 'upcoming' ? `${p.expected} siswa` : `${p.submitted} dari ${p.expected} siswa mengumpulkan`}</p>
							{/if}
						</div>
						<div class="state"><StatusBadge tone={QUIZ_STATE[p.state].tone}>{QUIZ_STATE[p.state].label}</StatusBadge></div>
						{#if !teacher && (p.state !== 'upcoming' || p.startable)}
							<div class="acts">
								{#if p.startable}<Button size="sm" variant="secondary" onclick={() => (starting = p)}><Icon name="clock-move" size={16} />Atur mulai</Button>{/if}
								{#if p.extendable}<Button size="sm" variant="secondary" onclick={() => (adding = p)}><Icon name="clock-plus" size={16} />Tambah waktu</Button>{/if}
								{#if p.state !== 'upcoming'}<LinkButton size="sm" variant="secondary" href={`/admin/exam-sessions/live?session_id=${p.session_id}`}><Icon name="watch" size={16} />Pantau</LinkButton>{/if}
							</div>
						{/if}
					</li>
				{/each}
			</ul>
		</section>
		{#if series && !over}<TokenCard session={series} label={tryout.name} {zone} disabled={Boolean(error)} />{/if}
	</div>

	{#if over && (opened || book.results.visible)}
		<h2 class="card-title mt-8 mb-3">Hasil untuk siswa</h2>
		<TryoutResults {book} {base} {zone} {teacher} onchange={load} />
	{/if}

	<div class="mt-8 mb-3 flex flex-wrap items-center justify-between gap-3">
		<h2 class="card-title">Nilai</h2>
		<Button size="sm" variant="secondary" loading={downloading} disabled={!book.students.length} onclick={() => void download()}><Icon name="download" size={16} />Unduh Excel</Button>
	</div>
	<TryoutScores {book} />

	{#if adding}
		{@const part = adding}
		<Modal open title={`Tambah waktu ${part.subject}`} size="sm" closeOnBackdrop={!busy} onclose={() => (adding = undefined)}>
			<p class="t-body mb-4 text-[var(--text-secondary)]">Waktu mengerjakan semua siswa yang belum mengumpulkan bertambah, termasuk yang sudah mulai.{#if tryout.sequential}{' '}Bagian sesudahnya ikut mundur.{#if part.state === 'over'}{' '}Waktunya dihitung dari sekarang, misalnya setelah listrik padam.{/if}{/if}</p>
			<div class="grid grid-cols-2 gap-2 sm:grid-cols-4">
				{#each [5, 10, 15, 30] as minutes (minutes)}
					<Button variant="secondary" disabled={busy} onclick={() => void act(() => apiRequest(`${base}/parts/${part.session_id}/extend`, { method: 'POST', body: { minutes } }), `Waktu ditambah ${minutes} menit.`)}>{minutes} menit</Button>
				{/each}
			</div>
		</Modal>
	{/if}
	{#if starting}
		{@const part = starting}
		<Modal open title={`Atur mulai ${part.subject}`} size="sm" closeOnBackdrop={!busy} onclose={() => (starting = undefined)}>
			<p class="t-body mb-4 text-[var(--text-secondary)]">Pilih kapan bagian ini dimulai, dihitung dari sekarang. Bagian sesudahnya ikut menyesuaikan.</p>
			<div class="grid grid-cols-2 gap-2 sm:grid-cols-3">
				{#each [0, 2, 5, 10, 15, 30] as minutes (minutes)}
					<Button variant="secondary" disabled={busy} onclick={() => void act(() => apiRequest(`${base}/parts/${part.session_id}/start`, { method: 'POST', body: { minutes } }), minutes ? `${part.subject} dimulai ${minutes} menit lagi.` : `${part.subject} dimulai.`)}>{minutes ? `${minutes} menit lagi` : 'Sekarang'}</Button>
				{/each}
			</div>
		</Modal>
	{/if}
	<ConfirmDialog open={rotating} title="Ganti token tryout?" confirmLabel="Ganti token" loading={busy}
		message="Token lama tidak bisa dipakai lagi untuk semua {partWord(tryout.sequential)}. Siswa yang sedang mengerjakan tidak terganggu, tetapi perlu token baru untuk {partWord(tryout.sequential)} berikutnya."
		onconfirm={() => void act(() => apiRequest(`${base}/token`, { method: 'POST' }), 'Token diganti.')} oncancel={() => (rotating = false)} />
	<ConfirmDialog open={removing} title="Hapus tryout ini?" confirmLabel="Hapus" variant="danger" loading={busy}
		message="Belum ada siswa yang mengerjakannya. Soal dan mapel pilihan siswa tetap tersimpan." onconfirm={() => void remove()} oncancel={() => (removing = false)} />
{/if}

<style>
	.top { display: grid; grid-template-columns: minmax(0, 1fr); gap: 1.25rem; align-items: start; margin-top: 1.25rem; }
	.top > :global(.token-card) { order: -1; }
	.part { display: grid; grid-template-columns: auto minmax(0, 1fr) auto; gap: .5rem .875rem; align-items: center; padding: .875rem 1.25rem; }
	.part + .part { border-top: 1px solid var(--border-default); }
	.state { align-self: start; }
	.acts { grid-column: 2 / -1; display: flex; flex-wrap: wrap; gap: .5rem; }
	@media (min-width: 64rem) {
		.with-token { grid-template-columns: minmax(0, 1fr) 20rem; }
		.top > :global(.token-card) { order: 0; }
	}
	@media (min-width: 80rem) {
		.part { grid-template-columns: auto minmax(0, 1fr) auto 17rem; }
		.state { align-self: center; }
		.acts { grid-column: auto; justify-content: flex-end; }
	}
</style>
