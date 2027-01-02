<script lang="ts">
	import type { ExamScreen } from '#lib/types/api.js';
	import Button from '#lib/components/ui/Button.svelte';
	import Icon from '#lib/components/ui/Icon.svelte';
	import SegmentedControl from '#lib/components/ui/SegmentedControl.svelte';
	import SampleScreen from './SampleScreen.svelte';

	/** What students see of questions made with Aether Quiz Crafter. */
	let { screen = $bindable(), animate = $bindable(), path, name, locked = false, disabled = false, practice = false, counted = $bindable(false), title = 'Tampilan soal untuk siswa' }: {
		screen: ExamScreen;
		animate: boolean;
		/** Address of the question package, for the sample. */
		path: string;
		name: string;
		/** A student already opened the exam. */
		locked?: boolean;
		disabled?: boolean;
		/** Given question by question, which only the page of Quiz Crafter can do. */
		practice?: boolean;
		/** The results of practice are among the scores. */
		counted?: boolean;
		title?: string;
	} = $props();
	let sample = $state(false);
	const options = [{ value: 'cbt', label: 'Aether CBT' }, { value: 'crafter', label: 'Quiz Crafter' }] as const;
</script>

{#snippet animation()}
	<label class="t-sm mt-2 inline-flex min-h-8 cursor-pointer items-center gap-2 pointer-coarse:min-h-11">
		<input type="checkbox" class="h-4 w-4 shrink-0 accent-[var(--accent)]" bind:checked={animate} disabled={disabled || locked} />Jalankan animasi slide, bila ada
	</label>
{/snippet}

{#if practice}
<fieldset class="min-w-0" {disabled}>
	<legend class="t-sm mb-1.5 font-medium text-[var(--text-secondary)]">Kuis latihan</legend>
	<div class="flex flex-wrap items-center justify-between gap-x-4 gap-y-1">
		<p class="t-sm text-[var(--text-secondary)]">Soal muncul satu per satu dengan tampilan Quiz Crafter.</p>
		<Button variant="ghost" size="sm" onclick={() => (sample = true)}><Icon name="eye" size={16} />Lihat contoh</Button>
	</div>
	{#if !locked}{@render animation()}{/if}
	<label class="t-sm mt-2 flex min-h-8 cursor-pointer items-start gap-2 pointer-coarse:min-h-11">
		<input type="checkbox" class="mt-0.5 h-4 w-4 shrink-0 accent-[var(--accent)]" bind:checked={counted} />
		<span>Masukkan ke nilai<span class="block text-[var(--text-muted)]">{counted ? 'Hasilnya ikut rekap nilai.' : 'Hasilnya tetap bisa dilihat, tetapi tidak ikut rekap nilai.'} Bisa diubah kapan saja.</span></span>
	</label>
</fieldset>
{:else}
<fieldset class="min-w-0" disabled={disabled || locked}>
	<legend class="t-sm mb-1.5 font-medium text-[var(--text-secondary)]">{title}</legend>
	{#if locked}
		<p class="t-body">{screen === 'crafter' ? 'Quiz Crafter' : 'Aether CBT'}{screen === 'crafter' && animate ? ', dengan animasi slide' : ''}</p>
		<p class="t-sm mt-1 text-[var(--text-muted)]">Sudah ada siswa yang membuka soalnya, jadi tampilannya tidak bisa diubah.</p>
	{:else}
		<div class="flex flex-wrap items-center gap-x-4 gap-y-2">
			<SegmentedControl ariaLabel={title} {options} bind:value={screen} />
			{#if screen === 'crafter'}<Button variant="ghost" size="sm" onclick={() => (sample = true)}><Icon name="eye" size={16} />Lihat contoh</Button>{/if}
		</div>
		{#if screen === 'crafter'}{@render animation()}{/if}
	{/if}
</fieldset>
{/if}

{#if sample}<SampleScreen {path} {name} {animate} onclose={() => (sample = false)} />{/if}
