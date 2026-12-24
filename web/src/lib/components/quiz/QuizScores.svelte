<script lang="ts">
	import { formatScore } from '#lib/utils/format.js';
	import { scoreNote, type QuizScore } from '#lib/utils/quiz.js';
	import Avatar from '#lib/components/ui/Avatar.svelte';
	import EmptyState from '#lib/components/ui/EmptyState.svelte';
	import Icon from '#lib/components/ui/Icon.svelte';
	import Select from '#lib/components/ui/Select.svelte';

	/** The scores of a quiz with its makeups and remedials in one line per student. */
	const { scores, kkm }: { scores: QuizScore[]; kkm: number } = $props();

	let query = $state('');
	let room = $state(0);
	const classes = $derived([...new Map(scores.map((s) => [s.class_id, s.class]))]);
	const remedial = $derived(scores.some((s) => s.remedial !== undefined));
	const shown = $derived.by(() => {
		const text = query.trim().toLowerCase();
		return scores.filter((s) => (!room || s.class_id === room) && (!text || `${s.name} ${s.number}`.toLowerCase().includes(text)));
	});
	const done = $derived(scores.filter((s) => s.final !== undefined));
	const facts = $derived([
		{ label: 'Sudah dinilai', value: `${done.length} dari ${scores.length}` },
		{ label: 'Rata-rata', value: done.length ? formatScore(done.reduce((sum, s) => sum + (s.final ?? 0), 0) / done.length) : '–' },
		{ label: 'Tuntas', value: done.length ? String(done.filter((s) => s.passed).length) : '–' },
		{ label: 'KKM', value: formatScore(kkm) }
	]);
	const tone = (s: QuizScore) => s.state === 'essay' || s.passed === false ? 'text-[var(--status-warning)]' : s.passed ? 'text-[var(--status-success)]' : 'text-[var(--text-muted)]';
</script>

<section class="card overflow-hidden" aria-label="Nilai siswa">
	<dl class="facts">
		{#each facts as fact (fact.label)}<div><dt>{fact.label}</dt><dd class="tabular">{fact.value}</dd></div>{/each}
	</dl>
	<div class="filters" class:two={classes.length > 1}>
		<div class="relative">
			<Icon name="search" size={17} class="pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 text-[var(--text-muted)]" />
			<input type="search" bind:value={query} aria-label="Cari nama atau nomor" placeholder="Cari siswa" enterkeyhint="search"
				class="t-body h-10 w-full rounded-lg border border-[var(--border-control)] bg-[var(--bg-surface)] pr-3 pl-10 placeholder:text-[var(--text-muted)] pointer-coarse:h-11" />
		</div>
		{#if classes.length > 1}
			<Select ariaLabel="Kelas" bind:value={room} options={[{ value: 0, label: 'Semua kelas' }, ...classes.map(([value, label]) => ({ value, label }))]} />
		{/if}
	</div>
	{#if !shown.length}
		<EmptyState icon={scores.length ? 'search' : 'users'} title={scores.length ? 'Tidak ada siswa yang cocok' : 'Belum ada siswa di kelas ini'} />
	{:else}
		<div class="scores" role="table" aria-label="Nilai siswa" class:remedial>
			<div role="row" class="head">
				<span role="columnheader">Siswa</span><span role="columnheader">Kelas</span><span role="columnheader">Keterangan</span>
				{#if remedial}<span role="columnheader" class="num">Nilai asli</span><span role="columnheader" class="num">Remedial</span>{/if}
				<span role="columnheader" class="num">Nilai akhir</span>
			</div>
			{#each shown as s (s.id)}
				<div role="row" class="line">
					<span role="cell" class="who"><Avatar name={s.name} /><span class="min-w-0"><span class="t-body block font-medium">{s.name}</span><span class="t-sm tabular block text-[var(--text-muted)]">{s.number}<span class="phone">, {s.class}</span></span></span></span>
					<span role="cell" class="class t-sm text-[var(--text-muted)]">{s.class}</span>
					<span role="cell" class="note t-sm {tone(s)}">{scoreNote(s)}</span>
					{#if remedial}
						<span role="cell" class="num part t-sm tabular">{#if s.remedial !== undefined}<span class="phone">Asli </span>{/if}<span class:phone-hidden={s.remedial === undefined}>{formatScore(s.original) || '–'}</span></span>
						<span role="cell" class="num part t-sm tabular">{#if s.remedial !== undefined}<span class="phone">Remedial </span>{/if}<span class:phone-hidden={s.remedial === undefined}>{formatScore(s.remedial) || '–'}</span></span>
					{/if}
					<span role="cell" class="num final tabular">
						{#if s.final !== undefined}{formatScore(s.final)}
						{:else if s.provisional !== undefined}<span class="font-normal text-[var(--text-muted)]">{formatScore(s.provisional)}<span class="t-dense block">Sementara</span></span>
						{:else}<span class="font-normal text-[var(--text-muted)]">–</span>{/if}
					</span>
				</div>
			{/each}
		</div>
	{/if}
</section>

<style>
	.facts { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 1rem; padding: 1.125rem 1.25rem; border-bottom: 1px solid var(--border-default); }
	dt { font-size: var(--text-sm); color: var(--text-muted); }
	dd { margin-top: .125rem; font-size: 1.25rem; font-weight: 600; letter-spacing: -.01em; }
	.filters { display: grid; gap: .625rem; padding: .875rem 1.25rem; }
	.head { display: none; }
	.line { display: grid; grid-template-columns: minmax(0, 1fr) auto; column-gap: 1rem; align-items: center; min-height: 3.75rem; padding: .625rem 1.25rem; border-top: 1px solid var(--border-default); }
	.who { display: flex; align-items: center; gap: .75rem; min-width: 0; }
	.class { display: none; }
	.final { grid-column: 2; grid-row: 1; font-weight: 600; font-size: 1.0625rem; }
	.note { grid-column: 1 / -1; padding-left: 3rem; }
	.part { display: inline; grid-column: 1 / -1; padding-left: 3rem; color: var(--text-secondary); }
	.phone-hidden { display: none; }
	.num { text-align: right; }
	.part.num { text-align: left; }
	@media (min-width: 48rem) {
		.facts { grid-template-columns: repeat(4, minmax(0, 1fr)); }
		.two { grid-template-columns: minmax(0, 1fr) 14rem; }
		.head, .line { display: grid; grid-template-columns: minmax(0, 2fr) minmax(0, 1fr) minmax(0, 1.6fr) 6rem; column-gap: 1rem; }
		.remedial .head, .remedial .line { grid-template-columns: minmax(0, 2fr) minmax(0, .8fr) minmax(0, 1.6fr) 5rem 5rem 5.5rem; }
		.head { align-items: center; min-height: 2.25rem; padding-inline: 1.25rem; border-top: 1px solid var(--border-default); background: var(--bg-canvas); font-size: var(--text-sm); font-weight: 500; color: var(--text-muted); }
		.class { display: block; }
		.phone { display: none; }
		.phone-hidden { display: inline; }
		.final, .note, .part { grid-column: auto; grid-row: auto; padding-left: 0; }
		.part.num { display: block; text-align: right; }
	}
</style>
