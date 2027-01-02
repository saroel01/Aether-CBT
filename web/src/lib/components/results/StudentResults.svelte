<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { apiDownloadBlob, apiRequest } from '#lib/api/client.js';
	import { loadSchoolTimezone } from '#lib/api/school.js';
	import { authState } from '#lib/stores/auth.svelte.js';
	import { toastState } from '#lib/stores/toast.svelte.js';
	import { getErrorMessage } from '#lib/utils/errors.js';
	import { formatDateTime, formatScore, type SchoolTimezone } from '#lib/utils/format.js';
	import { irtNote, reviewNote, scoreReasons, type Share, type StudentPart, type StudentTryout } from '#lib/utils/studentResults.js';
	import { partWord } from '#lib/utils/tryout.js';
	import AccountMenu from '#lib/components/ui/AccountMenu.svelte';
	import BrandMark from '#lib/components/ui/BrandMark.svelte';
	import Button from '#lib/components/ui/Button.svelte';
	import EmptyState from '#lib/components/ui/EmptyState.svelte';
	import Icon from '#lib/components/ui/Icon.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';
	import SubjectMark from '#lib/components/ui/SubjectMark.svelte';
	import ReviewDialog from './ReviewDialog.svelte';

	/** The results of the tryouts this student took, as far as the committee shows them. */
	let list = $state.raw<StudentTryout[]>([]);
	let zone = $state<SchoolTimezone>();
	let loading = $state(true);
	let error = $state('');
	let downloading = $state(false);
	let reading = $state.raw<StudentPart>();

	const chosen = $derived(Number(page.url.searchParams.get('id')));
	const tryout = $derived(list.length === 1 ? list[0] : list.find((t) => t.id === chosen));
	const reasons = $derived(tryout ? scoreReasons(tryout) : []);
	const day = (iso: string): string => formatDateTime(iso, zone).replace(/(\d{4}).*$/, '$1');
	const days = (t: StudentTryout): string => {
		const first = day(t.start_at);
		const last = day(t.parts.at(-1)?.start_at ?? t.start_at);
		return first === last ? first : `${first} sampai ${last}`;
	};
	const outcomes = (p: StudentPart) => [
		{ key: 'right', label: 'Benar', count: p.right },
		{ key: 'partial', label: 'Benar sebagian', count: p.partial },
		{ key: 'wrong', label: 'Salah', count: p.wrong },
		{ key: 'empty', label: 'Tidak dijawab', count: p.empty },
		{ key: 'essay', label: 'Esai', count: p.essays }
	].filter((o) => o.count > 0);
	const levels = (p: StudentPart): { label: string; share: Share }[] =>
		[{ label: 'Soal mudah', share: p.easy }, { label: 'Soal sedang', share: p.medium }, { label: 'Soal sukar', share: p.hard }]
			.flatMap(({ label, share }) => (share?.of ? [{ label, share }] : []));

	async function load(): Promise<void> {
		loading = true;
		error = '';
		try {
			const [{ data }, loadedZone] = await Promise.all([apiRequest<StudentTryout[]>('/student/results'), zone ?? loadSchoolTimezone()]);
			list = data ?? [];
			zone = loadedZone;
		} catch (e) { error = getErrorMessage(e, 'Hasil belum dapat dimuat.'); }
		finally { loading = false; }
	}

	async function download(id: number): Promise<void> {
		downloading = true;
		try { await apiDownloadBlob(`/student/results/${id}/pdf`, 'hasil-tryout.pdf'); }
		catch (e) { toastState.error(getErrorMessage(e, 'Lembar hasil belum dapat diunduh.')); }
		finally { downloading = false; }
	}

	function leave(): void {
		authState.logout();
		void goto('/student/results', { replaceState: true });
	}
	onMount(() => void load());
</script>

{#snippet score(p: StudentPart)}
	{#if p.score !== undefined}{formatScore(p.score)}
	{:else if p.provisional !== undefined}{formatScore(p.provisional)}<small>Sementara, esai belum dikoreksi</small>
	{:else}–{/if}
{/snippet}

<div class="flex min-h-dvh flex-col bg-[var(--bg-canvas)] text-[var(--text-primary)]">
	<header class="border-b border-[var(--border-default)] bg-[var(--bg-surface)]">
		<div class="mx-auto flex min-h-16 max-w-2xl items-center justify-between gap-2 px-4">
			<BrandMark size="sm" />
			<AccountMenu name={authState.user?.nama_peserta ?? 'Siswa'} onlogout={leave} />
		</div>
	</header>

	<main class="mx-auto w-full max-w-2xl px-4 py-8 [overflow-wrap:anywhere] sm:py-12">
		{#if loading}
			<h1 class="sr-only">Hasil tryout</h1>
			<Spinner label="Memuat hasil…" />
		{:else if error}
			<h1 class="t-section">Hasil tryout</h1>
			<div role="alert" class="mt-5 rounded-xl bg-[var(--status-danger-soft)] p-4">
				<p class="t-body font-medium text-[var(--status-danger)]">{error}</p>
				<div class="mt-3"><Button variant="secondary" onclick={() => void load()}>Coba lagi</Button></div>
			</div>
		{:else if !list.length}
			<h1 class="sr-only">Hasil tryout</h1>
			<EmptyState icon="bar-chart" title="Belum ada hasil yang ditampilkan" description="Hasil muncul di sini setelah panitia menampilkannya.">
				{#snippet action()}<Button variant="secondary" onclick={() => void load()}>Muat ulang</Button>{/snippet}
			</EmptyState>
		{:else if !tryout}
			<h1 class="t-section">Hasil tryout</h1>
			<ul class="card mt-5 divide-y divide-[var(--border-default)] overflow-hidden">
				{#each list as t (t.id)}
					<li>
						<a class="pick" href={`/student/results?id=${t.id}`}>
							<span class="min-w-0"><span class="t-body block font-semibold">{t.name}</span><span class="t-sm block text-[var(--text-muted)]">{days(t)}, {t.parts.length} {partWord(t.sequential)}</span></span>
							<Icon name="chevron-right" size={18} />
						</a>
					</li>
				{/each}
			</ul>
		{:else}
			{@const t = tryout}
			{#if list.length > 1}<a class="t-body mb-4 inline-flex min-h-11 items-center gap-2 font-medium text-[var(--accent)]" href="/student/results"><Icon name="arrow-left" size={16} />Semua tryout</a>{/if}
			<section class="card overflow-hidden" aria-labelledby="result">
				<div class="lead">
					<h1 id="result" class="t-section">{t.name}</h1>
					<p class="mt-1.5">{days(t)}</p>
					{#if t.parts.length > 1 && (t.average !== undefined || t.irt !== undefined)}
						<dl>
							{#if t.average !== undefined}<div><dt>Rata-rata nilai</dt><dd class="tabular">{formatScore(t.average)}</dd></div>{/if}
							{#if t.irt !== undefined}<div><dt>Rata-rata skor IRT latihan</dt><dd class="tabular">{t.irt}</dd></div>{/if}
						</dl>
					{/if}
				</div>
				<div class="flex flex-wrap items-center justify-between gap-3 px-5 py-4">
					<p class="t-body min-w-0"><strong class="block font-semibold">{authState.user?.nama_peserta}</strong><span class="t-sm tabular text-[var(--text-muted)]">Nomor peserta {authState.user?.no_id}</span></p>
					<Button variant="secondary" loading={downloading} onclick={() => void download(t.id)}><Icon name="download" size={16} />Unduh PDF</Button>
				</div>
			</section>

			{#each t.parts as p (p.session_id)}
				<section class="card mt-5 p-5" aria-label={p.subject}>
					<div class="flex items-center gap-3.5"><SubjectMark name={p.subject} /><h2 class="card-title min-w-0">{p.subject}</h2></div>
					{#if !p.taken}
						<p class="t-body mt-4 text-[var(--text-secondary)]">Anda tidak mengikuti {partWord(t.sequential)} ini.</p>
					{:else}
						<dl class="scores">
							<div><dt>Nilai</dt><dd class="tabular">{@render score(p)}</dd></div>
							{#if p.irt !== undefined}<div><dt>Skor IRT latihan</dt><dd class="tabular">{p.irt}</dd></div>{/if}
						</dl>
						{#if outcomes(p).length}<div class="bar" aria-hidden="true">{#each outcomes(p) as o (o.key)}<i class={o.key} style:flex-grow={o.count}></i>{/each}</div>
						<ul class="legend">{#each outcomes(p) as o (o.key)}<li><i class={o.key} aria-hidden="true"></i>{o.label} <b class="tabular">{o.count}</b></li>{/each}</ul>{/if}
						{#if levels(p).length}
							<dl class="levels">
								{#each levels(p) as l (l.label)}<div><dt>{l.label}</dt><dd class="tabular">{l.share.right} dari {l.share.of} benar</dd></div>{/each}
							</dl>
						{/if}
						{#if irtNote(p)}<p class="t-sm mt-4 text-[var(--text-muted)]">{irtNote(p)}</p>{/if}
						{#if p.review === 'open'}
							<div class="mt-5"><Button variant="secondary" fullWidth onclick={() => (reading = p)}><Icon name="eye" size={16} />Lihat pembahasan</Button></div>
						{:else if reviewNote(p)}<p class="t-sm mt-4 text-[var(--text-muted)]">{reviewNote(p)}</p>{/if}
					{/if}
				</section>
			{/each}

			{#if t.parts.some((p) => levels(p).length)}
				{@const guessable = t.parts.reduce((n, p) => n + (p.guessable ?? 0), 0)}
				<p class="t-sm mt-4 text-[var(--text-muted)]">Rata-rata nilai peserta di atas 70% pada soal mudah, dan paling tinggi 30% pada soal sukar.{#if guessable}{' '}{guessable} soal tidak dikelompokkan karena mudah ditebak, misalnya benar atau salah.{/if}</p>
			{/if}
			{#if reasons.length}
				<section class="mt-8" aria-labelledby="reasons">
					<h2 id="reasons" class="card-title">Mengapa nilai dan skor IRT berbeda?</h2>
					{#each reasons as reason (reason)}<p class="t-body mt-3 text-[var(--text-secondary)]">{reason}</p>{/each}
				</section>
			{/if}
		{/if}
	</main>
</div>

{#if reading && tryout}
	<ReviewDialog path={`/student/results/${tryout.id}/parts/${reading.session_id}`} name={reading.subject} detail={tryout.name} onclose={() => (reading = undefined)} />
{/if}

<style>
	.lead { padding: 1.5rem 1.25rem; color: #C9D4EE; background: radial-gradient(130% 140% at 0% 0%, #2B4585 0%, transparent 62%), var(--night); }
	.lead h1 { color: #fff; }
	.lead dl { display: flex; flex-wrap: wrap; gap: 1rem 2.5rem; margin-top: 1.25rem; }
	.lead dt { font-size: var(--text-sm); }
	.lead dd { color: #fff; font-size: 2rem; font-weight: 600; line-height: 1.2; letter-spacing: -.02em; }
	.pick { display: flex; align-items: center; justify-content: space-between; gap: 1rem; min-height: 4.25rem; padding: .75rem 1.25rem; }
	.pick:hover { background: var(--bg-canvas); }
	.pick:focus-visible { outline-offset: -2px; }
	.scores { display: flex; flex-wrap: wrap; gap: .75rem 2.5rem; margin-top: 1.125rem; }
	.scores dt { font-size: var(--text-sm); color: var(--text-muted); }
	.scores dd { font-size: 1.75rem; font-weight: 600; line-height: 1.25; letter-spacing: -.02em; }
	.scores small { display: block; font-size: var(--text-sm); font-weight: 400; letter-spacing: 0; color: var(--text-muted); }
	.bar { display: flex; gap: 2px; height: .625rem; margin-top: 1.125rem; }
	.bar i { min-width: 4px; }
	.bar i:first-child { border-radius: 99px 0 0 99px; }
	.bar i:last-child { border-radius: 0 99px 99px 0; }
	.bar i:only-child { border-radius: 99px; }
	.right { background: var(--status-success-vivid); }
	.partial { background: var(--status-warning-vivid); }
	.wrong { background: var(--status-danger); }
	.empty { background: var(--border-strong); }
	.essay { background: var(--accent-vivid); }
	.legend { display: flex; flex-wrap: wrap; gap: .375rem 1.125rem; margin-top: .75rem; font-size: var(--text-sm); color: var(--text-secondary); }
	.legend li { display: inline-flex; align-items: center; gap: .4rem; }
	.legend i { width: .625rem; height: .625rem; border-radius: 3px; }
	.legend b { font-weight: 600; color: var(--text-primary); }
	.levels { margin-top: 1.125rem; border-top: 1px solid var(--border-default); }
	.levels div { display: flex; justify-content: space-between; gap: 1rem; padding: .625rem 0; font-size: var(--text-sm); border-bottom: 1px solid var(--border-default); }
	.levels dt { color: var(--text-secondary); }
	.levels dd { font-weight: 600; }
	@media (min-width: 40rem) { .lead { padding: 1.75rem; } }
</style>
