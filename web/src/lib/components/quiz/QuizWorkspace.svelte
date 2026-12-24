<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { apiRequest } from '#lib/api/client.js';
	import { loadSchoolTimezone } from '#lib/api/school.js';
	import { toastState } from '#lib/stores/toast.svelte.js';
	import { getErrorMessage } from '#lib/utils/errors.js';
	import { formatDateTime, formatTime, type SchoolTimezone } from '#lib/utils/format.js';
	import { QUIZ_STATE, quizChoices, type Quiz, type QuizChoice, type QuizState } from '#lib/utils/quiz.js';
	import { buildGroups, type Assignment, type TeacherPackage } from '#lib/utils/teaching.js';
	import LoadIssue from '#lib/components/admin/LoadIssue.svelte';
	import PageWindow from '#lib/components/admin/PageWindow.svelte';
	import Button from '#lib/components/ui/Button.svelte';
	import EmptyState from '#lib/components/ui/EmptyState.svelte';
	import Icon from '#lib/components/ui/Icon.svelte';
	import LinkButton from '#lib/components/ui/LinkButton.svelte';
	import PageHead from '#lib/components/ui/PageHead.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';
	import StatusBadge from '#lib/components/ui/StatusBadge.svelte';
	import SubjectMark from '#lib/components/ui/SubjectMark.svelte';
	import HoldQuiz from './HoldQuiz.svelte';

	let quizzes = $state.raw<Quiz[]>([]);
	let choices = $state.raw<QuizChoice[]>([]);
	let zone = $state<SchoolTimezone>();
	let loading = $state(true);
	let issue = $state('');
	let holding = $state(false);

	const open = $derived(quizzes.filter((q) => q.state !== 'over').sort((a, b) =>
		Number(a.state !== 'running') - Number(b.state !== 'running') || Date.parse(a.start_at) - Date.parse(b.start_at)));
	const past = $derived(quizzes.filter((q) => q.state === 'over'));

	async function load(quiet = false): Promise<void> {
		if (!quiet) loading = true;
		try {
			const [list, jobs, packages, loadedZone] = await Promise.all([
				apiRequest<Quiz[]>('/teacher/quizzes'), apiRequest<Assignment[]>('/teacher/teaching/assignments'),
				apiRequest<TeacherPackage[]>('/teacher/teaching/packages'), zone ?? loadSchoolTimezone()
			]);
			quizzes = list.data ?? [];
			choices = quizChoices(buildGroups(jobs.data ?? [], packages.data ?? []));
			zone = loadedZone;
			issue = '';
		} catch (e) { if (!quiet) issue = getErrorMessage(e, 'Daftar ulangan belum dapat dimuat.'); }
		finally { loading = false; }
	}

	function progress(q: Quiz, state: QuizState = q.state): string {
		return state === 'upcoming' ? `${q.expected} siswa` : `${q.submitted} dari ${q.expected} siswa mengumpulkan`;
	}

	onMount(() => {
		void load();
		const timer = setInterval(() => { if (!document.hidden && !holding) void load(true); }, 20_000);
		return () => clearInterval(timer);
	});
</script>

{#snippet rows(list: Quiz[])}
	{#each list as q (q.id)}
		<a class="quiz ui-transition" href={`/teacher?tab=ulangan&id=${q.id}`}>
			<SubjectMark name={q.subject} />
			<span class="min-w-0">
				<span class="t-body block font-semibold">{q.name}{#if q.kind}<span class="font-normal text-[var(--text-secondary)]">, {q.label.toLowerCase()}</span>{/if}</span>
				<span class="t-sm block text-[var(--text-muted)]">{[q.subject === q.name ? '' : q.subject, q.classes.join(', ')].filter(Boolean).join(', ')}</span>
			</span>
			<span class="when t-sm tabular">{formatDateTime(q.start_at, zone)} – {formatTime(q.end_at, zone).slice(0, 5)}<span class="block text-[var(--text-muted)]">{progress(q)}</span></span>
			<span class="state"><StatusBadge tone={QUIZ_STATE[q.state].tone}>{QUIZ_STATE[q.state].label}</StatusBadge></span>
			<Icon name="chevron-down" size={16} class="chevron -rotate-90 text-[var(--text-muted)]" />
		</a>
	{/each}
{/snippet}

<div class="grid grid-cols-1 gap-6">
	<PageHead title="Ulangan">
		{#if choices.length}<Button disabled={loading} onclick={() => (holding = true)}><Icon name="plus" size={16} />Adakan ulangan</Button>{/if}
	</PageHead>
	{#if issue}
		<div class="card overflow-hidden"><LoadIssue message={issue} retry={() => void load()} /></div>
	{:else if loading}
		<Spinner label="Memuat ulangan…" />
	{:else if !quizzes.length}
		<div class="card px-field">
			<EmptyState icon="calendar" title="Belum ada ulangan"
				description={choices.length ? 'Pilih soal dan kelasnya, lalu bagikan token ke siswa. Tidak perlu menunggu jadwal dari admin.' : 'Unggah soal di menu Mengajar lebih dulu.'}>
				{#snippet action()}
					{#if choices.length}<Button onclick={() => (holding = true)}>Adakan ulangan</Button>
					{:else}<LinkButton href="/teacher?tab=mengajar">Buka menu Mengajar</LinkButton>{/if}
				{/snippet}
			</EmptyState>
		</div>
	{:else}
		{#if open.length}
			<section class="card overflow-hidden" aria-label="Berlangsung dan terjadwal">{@render rows(open)}</section>
		{/if}
		{#if past.length}
			<section class="grid grid-cols-1 gap-compact">
				<h2 class="card-title">Selesai</h2>
				<div class="card overflow-hidden">
					<PageWindow items={past} unit="ulangan" placeholder="Cari ulangan atau kelas" searchText={(q) => [q.name, q.label, q.subject, ...q.classes].join(' ')} children={rows} />
				</div>
			</section>
		{/if}
	{/if}
</div>

{#if holding}
	<HoldQuiz {choices} onclose={() => (holding = false)} oncreated={(id) => {
		holding = false;
		toastState.success('Ulangan dibuat.');
		void goto(`/teacher?tab=ulangan&id=${id}`);
	}} />
{/if}

<style>
	.quiz { display: grid; grid-template-columns: auto minmax(0, 1fr) auto; gap: .25rem .75rem; align-items: center; padding: .875rem 1.25rem; }
	.quiz + :global(.quiz) { border-top: 1px solid var(--border-default); }
	.quiz:hover { background: var(--bg-subtle); }
	.quiz:focus-visible { outline-offset: -2px; }
	.quiz :global(.chevron) { display: none; }
	.when { grid-column: 2 / -1; color: var(--text-secondary); }
	.state { grid-column: 3; grid-row: 1; align-self: start; }
	@media (min-width: 48rem) {
		.quiz { grid-template-columns: auto minmax(0, 1.4fr) minmax(0, 1fr) 7rem 1rem; gap: 1rem; }
		.quiz :global(.chevron) { display: block; }
		.when, .state { grid-column: auto; grid-row: auto; align-self: center; }
	}
</style>
