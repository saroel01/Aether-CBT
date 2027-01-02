<script lang="ts">
	import { abilitySpread } from '#lib/utils/ability.js';
	import { scoreNote, type QuizScore } from '#lib/utils/quiz.js';
	import AbilityDialog from '#lib/components/results/AbilityDialog.svelte';
	import Avatar from '#lib/components/ui/Avatar.svelte';
	import EmptyState from '#lib/components/ui/EmptyState.svelte';
	import Icon from '#lib/components/ui/Icon.svelte';
	import Select from '#lib/components/ui/Select.svelte';

	/** The results of a test of ability with its makeups, one line per student. */
	const { scores, base }: { scores: QuizScore[]; base: string } = $props();

	let query = $state('');
	let room = $state(0);
	let open = $state<number>();
	const classes = $derived([...new Map(scores.map((s) => [s.class_id, s.class]))]);
	const shown = $derived.by(() => {
		const text = query.trim().toLowerCase();
		return scores.filter((s) => (!room || s.class_id === room) && (!text || `${s.name} ${s.number}`.toLowerCase().includes(text)));
	});
	const results = $derived(scores.flatMap((s) => s.ability ?? []));
	const spread = $derived(abilitySpread(results));
	const chosen = $derived(scores.find((s) => s.id === open));
</script>

<section class="card overflow-hidden" aria-label="Hasil siswa">
	<dl class="facts">
		<div><dt>Sudah mengumpulkan</dt><dd class="tabular">{results.length} dari {scores.length}</dd></div>
		{#each spread as s (s.label)}<div><dt>{s.label}</dt><dd class="tabular">{s.count}</dd></div>{/each}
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
		<ul>
			{#each shown as s (s.id)}
				{#snippet cells()}
					<span class="who"><Avatar name={s.name} /><span class="min-w-0"><span class="t-body block font-medium">{s.name}</span><span class="t-sm tabular block text-[var(--text-muted)]">{s.number}, {s.class}</span></span></span>
					{#if s.ability}
						<span class="result"><span class="t-body block font-semibold">{s.ability.title}</span><span class="t-sm block text-[var(--text-secondary)]">{s.ability.lines[0] ?? ''}{s.makeup ? ' Ikut susulan.' : ''}</span></span>
						<Icon name="chevron-right" size={16} class="chevron text-[var(--text-muted)]" />
					{:else}
						<span class="result t-sm text-[var(--text-muted)]">{scoreNote(s)}</span>
					{/if}
				{/snippet}
				<li>
					{#if s.ability}
						<button type="button" class="line" onclick={() => (open = s.id)}>{@render cells()}<span class="sr-only">Buka hasil lengkap</span></button>
					{:else}
						<div class="line">{@render cells()}</div>
					{/if}
				</li>
			{/each}
		</ul>
	{/if}
</section>

{#if chosen?.ability}
	<AbilityDialog name={chosen.name} detail={`${chosen.number}, ${chosen.class}`} result={chosen.ability} sheet={`${base}/scores/lembar?student=${chosen.id}`} onclose={() => (open = undefined)} />
{/if}

<style>
	.facts { display: grid; grid-template-columns: repeat(auto-fit, minmax(8.5rem, 1fr)); gap: 1rem; padding: 1.125rem 1.25rem; border-bottom: 1px solid var(--border-default); }
	dt { font-size: var(--text-sm); color: var(--text-muted); overflow-wrap: anywhere; }
	dd { margin-top: .125rem; font-size: 1.25rem; font-weight: 600; letter-spacing: -.01em; }
	.filters { display: grid; gap: .625rem; padding: .875rem 1.25rem; }
	.line { display: grid; width: 100%; grid-template-columns: minmax(0, 1fr) 1rem; gap: .375rem 1rem; align-items: center; min-height: 3.75rem; padding: .625rem 1.25rem; border-top: 1px solid var(--border-default); text-align: left; }
	button.line:focus-visible { outline-offset: -2px; }
	@media (hover: hover) { button.line:hover { background: var(--bg-subtle); } }
	.who { display: flex; align-items: center; gap: .75rem; min-width: 0; }
	.result { grid-column: 1; grid-row: 2; min-width: 0; padding-left: 3rem; overflow-wrap: anywhere; }
	.line :global(.chevron) { grid-column: 2; grid-row: 1; }
	@media (min-width: 48rem) {
		.two { grid-template-columns: minmax(0, 1fr) 14rem; }
		.line { grid-template-columns: minmax(0, 1fr) minmax(0, 1.5fr) 1rem; }
		.result { grid-column: 2; grid-row: 1; padding-left: 0; }
		.line :global(.chevron) { grid-column: 3; }
	}
</style>
