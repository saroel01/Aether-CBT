<script lang="ts">
	import { formatScore } from '#lib/utils/format.js';
	import { partWord, tryoutScoreNote, type TryoutBook, type TryoutScore, type TryoutStudent } from '#lib/utils/tryout.js';
	import { subjectShort } from '#lib/utils/subject.js';
	import EmptyState from '#lib/components/ui/EmptyState.svelte';
	import Icon from '#lib/components/ui/Icon.svelte';
	import Select from '#lib/components/ui/Select.svelte';

	/** All subjects of a tryout side by side, best average first. */
	const { book }: { book: TryoutBook } = $props();

	let query = $state('');
	let room = $state(0);
	const parts = $derived(book.tryout.parts);
	const word = $derived(partWord(book.tryout.sequential));
	/** Many long names do not fit above their columns; the note below the table spells them out. */
	const short = $derived(parts.length > 5 && new Set(parts.map((p) => subjectShort(p.subject))).size === parts.length);
	const classes = $derived(book.tryout.classes);
	const shown = $derived.by(() => {
		const text = query.trim().toLowerCase();
		return book.students.filter((s) => (!room || s.class_id === room) && (!text || `${s.name} ${s.number}`.toLowerCase().includes(text)));
	});
	const averages = $derived(book.students.flatMap((s) => (s.average === undefined ? [] : [s.average])));
	const facts = $derived([
		{ label: 'Nilai lengkap', value: `${averages.length} dari ${book.students.length} siswa` },
		{ label: 'Rata-rata', value: averages.length ? formatScore(averages.reduce((sum, a) => sum + a, 0) / averages.length) : '–' },
		{ label: 'Tertinggi', value: averages.length ? formatScore(Math.max(...averages)) : '–' }
	]);
	const hasIrt = $derived(book.students.some((s) => s.scores.some((x) => x.irt !== undefined)));
	const scoreOf = (s: TryoutStudent, session: number): TryoutScore | undefined => s.scores.find((x) => x.session_id === session);
</script>

{#snippet irt(score: number | undefined)}{#if score !== undefined}<span class="faint t-sm block whitespace-nowrap">IRT {score}</span>{/if}{/snippet}

{#snippet value(score: TryoutScore | undefined)}
	{#if !score}<span class="faint" title="Tidak mengambil mapel ini">–</span>
	{:else if score.score !== undefined}{formatScore(score.score)}
	{:else if score.provisional !== undefined}<span class="faint">{formatScore(score.provisional)}<span class="t-dense block">Sementara</span></span>
	{:else}<span class="t-sm {score.state === 'absent' ? 'text-[var(--status-warning)]' : 'faint'}">{tryoutScoreNote(score)}</span>{/if}
	{@render irt(score?.irt)}
{/snippet}

<section class="card overflow-hidden" aria-label="Nilai tryout">
	<dl class="facts">
		{#each facts as fact (fact.label)}<div><dt>{fact.label}</dt><dd class="tabular">{fact.value}</dd></div>{/each}
	</dl>
	{#if book.mixed_electives}
		<p class="t-sm border-b border-[var(--border-default)] bg-[var(--status-warning-soft)] px-5 py-3 text-[var(--status-warning)]">Mapel pilihan siswa berbeda-beda, jadi rata-rata dan peringkatnya tidak sepenuhnya sebanding.</p>
	{/if}
	<div class="filters" class:two={classes.length > 1}>
		<div class="relative">
			<Icon name="search" size={17} class="pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 text-[var(--text-muted)]" />
			<input type="search" bind:value={query} aria-label="Cari nama atau nomor" placeholder="Cari siswa" enterkeyhint="search"
				class="t-body h-10 w-full rounded-lg border border-[var(--border-control)] bg-[var(--bg-surface)] pr-3 pl-10 placeholder:text-[var(--text-muted)] pointer-coarse:h-11" />
		</div>
		{#if classes.length > 1}
			<Select ariaLabel="Kelas" bind:value={room} options={[{ value: 0, label: 'Semua kelas' }, ...classes.map((c) => ({ value: c.id, label: c.name }))]} />
		{/if}
	</div>
	{#if !shown.length}
		<EmptyState icon={book.students.length ? 'search' : 'users'} title={book.students.length ? 'Tidak ada siswa yang cocok' : 'Belum ada siswa di kelas peserta'} />
	{:else}
		<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
		<div class="wide" role="region" aria-label="Tabel nilai tryout" tabindex="0">
			<table>
				<thead>
					<tr>
						<th scope="col" class="who">Siswa</th>
						{#each parts as p (p.session_id)}<th scope="col" class="num" class:slim={short}>{#if short}<abbr title={p.subject}>{subjectShort(p.subject)}</abbr>{:else}{p.subject}{/if}</th>{/each}
						<th scope="col" class="num">Rata-rata</th><th scope="col" class="num">Peringkat kelas</th><th scope="col" class="num">Peringkat semua</th>
					</tr>
				</thead>
				<tbody>
					{#each shown as s (s.id)}
						<tr>
							<th scope="row" class="who"><span class="t-body block font-medium">{s.name}</span><span class="t-sm tabular block font-normal text-[var(--text-muted)]">{s.number}, {s.class}</span></th>
							{#each parts as p (p.session_id)}<td class="num tabular">{@render value(scoreOf(s, p.session_id))}</td>{/each}
							{#if s.average !== undefined}
								<td class="num tabular font-semibold">{formatScore(s.average)}{@render irt(s.irt)}</td><td class="num tabular">{s.class_rank}</td><td class="num tabular">{s.rank}</td>
							{:else}
								<td class="num t-sm faint" colspan="3">Belum lengkap, {s.taken} dari {s.scores.length} {word}</td>
							{/if}
						</tr>
					{/each}
				</tbody>
			</table>
		</div>
		<ul class="narrow">
			{#each shown as s (s.id)}
				<li>
					<details>
						<summary>
							<span class="min-w-0"><span class="t-body block font-medium">{s.name}</span><span class="t-sm tabular block text-[var(--text-muted)]">{s.number}, {s.class}</span></span>
							<span class="text-right">
								{#if s.average !== undefined}<strong class="tabular block font-semibold">{formatScore(s.average)}</strong><span class="t-sm tabular block text-[var(--text-muted)]">Peringkat {s.rank}</span>
								{:else}<span class="t-sm faint">{s.taken} dari {s.scores.length} {word}</span>{/if}
							</span>
							<Icon name="chevron-down" size={16} class="chevron" />
						</summary>
						<dl>
							{#each parts as p (p.session_id)}{@const score = scoreOf(s, p.session_id)}{#if score}<div><dt>{p.subject}</dt><dd class="tabular">{@render value(score)}</dd></div>{/if}{/each}
							{#if s.class_rank}<div><dt>Peringkat kelas</dt><dd class="tabular">{s.class_rank}</dd></div>{/if}
						</dl>
					</details>
				</li>
			{/each}
		</ul>
	{/if}
	<p class="t-sm border-t border-[var(--border-default)] px-5 py-3 text-[var(--text-muted)]">{#if short}<span class="names">{parts.map((p) => `${subjectShort(p.subject)}: ${p.subject}`).join(', ')}.{' '}</span>{/if}Peringkat hanya untuk siswa yang nilainya lengkap di semua {word}nya. Nilai yang kosong tidak dihitung nol. Siswa tidak melihat peringkat ini.{#if hasIrt}{' '}Angka IRT adalah skor latihan antara 200 dan 800 dengan rata-rata peserta 500, bukan perkiraan nilai TKA atau UTBK.{/if}</p>
</section>

<style>
	.facts { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 1rem; padding: 1.125rem 1.25rem; border-bottom: 1px solid var(--border-default); }
	.facts > :first-child { grid-column: 1 / -1; }
	.facts dt { font-size: var(--text-sm); color: var(--text-muted); }
	.facts dd { margin-top: .125rem; font-size: 1.25rem; font-weight: 600; letter-spacing: -.01em; }
	.filters { display: grid; gap: .625rem; padding: .875rem 1.25rem; }
	.faint { font-weight: 400; color: var(--text-muted); }
	.wide { display: none; overflow-x: auto; }
	.wide:focus-visible { outline-offset: -2px; }
	table { width: 100%; border-collapse: separate; border-spacing: 0; }
	th, td { padding: .625rem .875rem; border-top: 1px solid var(--border-default); text-align: left; vertical-align: middle; }
	thead th { background: var(--bg-canvas); font-size: var(--text-sm); font-weight: 500; color: var(--text-muted); vertical-align: bottom; }
	.num { min-width: 5.5rem; max-width: 9rem; text-align: right; }
	.slim { min-width: 4.75rem; }
	abbr { text-decoration: none; }
	.who { position: sticky; left: 0; z-index: 1; min-width: 13rem; padding-left: 1.25rem; background: var(--bg-surface); }
	thead .who { background: var(--bg-canvas); }
	th:last-child, td:last-child { padding-right: 1.25rem; }
	.narrow li { border-top: 1px solid var(--border-default); }
	summary { display: grid; grid-template-columns: minmax(0, 1fr) auto auto; align-items: center; gap: .75rem; min-height: 3.75rem; padding: .625rem 1.25rem; cursor: pointer; list-style: none; }
	summary::-webkit-details-marker { display: none; }
	summary:focus-visible { outline-offset: -2px; }
	summary :global(.chevron) { color: var(--text-muted); }
	details[open] summary :global(.chevron) { transform: rotate(180deg); }
	.narrow dl { padding: .25rem 1.25rem .875rem; background: var(--bg-canvas); }
	.narrow dl div { display: flex; justify-content: space-between; gap: 1rem; padding: .5rem 0; font-size: var(--text-sm); }
	.narrow dl div + div { border-top: 1px solid var(--border-default); }
	.narrow dt { color: var(--text-secondary); }
	.narrow dd { text-align: right; font-weight: 600; }
	.names { display: none; }
	@media (min-width: 48rem) {
		.names { display: inline; }
		.facts { grid-template-columns: repeat(3, minmax(0, 1fr)); }
		.facts > :first-child { grid-column: auto; }
		.two { grid-template-columns: minmax(0, 1fr) 14rem; }
		.wide { display: block; }
		.narrow { display: none; }
	}
</style>
