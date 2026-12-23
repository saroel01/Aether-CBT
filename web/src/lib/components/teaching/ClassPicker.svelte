<script lang="ts">
	import type { ClassChoice } from '#lib/utils/teaching.js';

	let { choices, selected = $bindable(), disabled = false, legend = 'Kelas yang memakai soal ini' }: {
		choices: ClassChoice[]; selected: number[]; disabled?: boolean; legend?: string;
	} = $props();
	const own = $derived(choices.filter(c => c.own));
	const others = $derived(choices.filter(c => !c.own));
</script>

{#snippet pick(c: ClassChoice)}
	<label class="choice" class:chosen={selected.includes(c.id)}>
		<input type="checkbox" value={c.id} bind:group={selected} />
		<span>{c.class_name}{#if !c.own}<span class="teacher">{c.teacher_name}</span>{/if}</span>
	</label>
{/snippet}

<fieldset {disabled} class="min-w-0">
	<legend class="t-sm mb-1 font-medium text-[var(--text-secondary)]">{legend}</legend>
	{#if own.length}<div class="picks">{#each own as c (c.id)}{@render pick(c)}{/each}</div>{/if}
	{#if others.length}
		{#if own.length}<p class="t-sm mt-1 text-[var(--text-secondary)]">Kelas guru lain di tingkat yang sama</p>{/if}
		<div class="picks">{#each others as c (c.id)}{@render pick(c)}{/each}</div>
	{/if}
</fieldset>

<style>
	.picks { display: flex; flex-wrap: wrap; gap: var(--spacing-related); max-height: 10rem; overflow: auto; padding-block: .25rem; }
	.choice { display: inline-flex; align-items: center; gap: var(--spacing-related); min-height: 2.5rem; padding: .375rem var(--spacing-compact); border: 1px solid var(--border-control); border-radius: .625rem; cursor: pointer; font-size: var(--text-sm); font-weight: 500; color: var(--text-secondary); overflow-wrap: anywhere; }
	.choice input { flex-shrink: 0; width: 1rem; height: 1rem; accent-color: var(--accent); }
	.chosen { border-color: var(--accent); background: var(--accent-soft); color: var(--accent); }
	.teacher { display: block; font-size: var(--text-dense); font-weight: 400; }
	@media (pointer: coarse) { .choice { min-height: 2.75rem; } }
</style>
