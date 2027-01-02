<script lang="ts">
	import { apiDownloadBlob } from '#lib/api/client.js';
	import { toastState } from '#lib/stores/toast.svelte.js';
	import { levelText, type AbilityLevel, type AbilityResult } from '#lib/utils/ability.js';
	import { getErrorMessage } from '#lib/utils/errors.js';
	import Button from '#lib/components/ui/Button.svelte';
	import Icon from '#lib/components/ui/Icon.svelte';
	import Modal from '#lib/components/ui/Modal.svelte';

	/** What a test of ability says about one student. */
	const { name, detail, result, sheet, onclose }: {
		name: string;
		detail: string;
		result: AbilityResult;
		/** Where the page to hand out comes from. */
		sheet: string;
		onclose: () => void;
	} = $props();
	let busy = $state(false);

	async function download(): Promise<void> {
		busy = true;
		try { await apiDownloadBlob(sheet, 'lembar-hasil.pdf'); }
		catch (e) { toastState.error(getErrorMessage(e, 'Lembar hasil belum dapat diunduh.')); }
		finally { busy = false; }
	}
</script>

{#snippet bars(list: AbilityLevel[])}
	<ul class="bars">
		{#each list as l (l.name)}
			<li class:here={l.here}>
				<span class="name">{l.name}</span>
				<span class="t-sm tabular text-[var(--text-secondary)]">{levelText(l)}{#if l.here}<span class="mark"><Icon name="check" size={14} />sampai di sini</span>{:else if l.note}, {l.note.toLowerCase()}{/if}</span>
				<i aria-hidden="true"><u style:width={l.of ? `${(100 * l.right) / l.of}%` : '0'}></u></i>
			</li>
		{/each}
	</ul>
{/snippet}

<Modal open title="Hasil tes kemampuan" {onclose}>
	<p class="t-body font-semibold">{name}</p>
	<p class="t-sm text-[var(--text-muted)]">{detail}</p>
	<p class="title">{result.title}</p>
	{#if result.second}<p class="t-body text-[var(--text-secondary)]">Bagian 2 berisi soal tingkat {result.second}.</p>{/if}
	{#each result.lines as line (line)}<p class="t-body text-[var(--text-secondary)]">{line}</p>{/each}
	{#if result.levels.length}
		<h3 class="card-title">Per tingkat</h3>
		{@render bars(result.levels)}
	{/if}
	{#if result.topics?.length}
		<h3 class="card-title">Per materi</h3>
		{@render bars(result.topics)}
		<p class="t-sm mt-3 text-[var(--text-muted)]">{result.hint}</p>
	{/if}
	{#snippet footer()}
		<Button variant="secondary" loading={busy} onclick={() => void download()}><Icon name="download" size={16} />Unduh lembar hasil</Button>
		<Button onclick={onclose}>Tutup</Button>
	{/snippet}
</Modal>

<style>
	.title { margin-block: 1rem .25rem; font-size: 1.375rem; font-weight: 650; line-height: 1.25; letter-spacing: -.015em; overflow-wrap: anywhere; }
	h3 { margin-top: 1.5rem; }
	.bars { display: grid; gap: .875rem; margin-top: .625rem; }
	li { display: grid; grid-template-columns: minmax(0, 1fr) auto; align-items: baseline; gap: .375rem 1rem; }
	.name { overflow-wrap: anywhere; }
	.here .name { font-weight: 600; }
	.mark { display: inline-flex; align-items: baseline; gap: .25rem; margin-left: .5rem; font-weight: 600; color: var(--accent); }
	.mark :global(svg) { align-self: center; }
	i { grid-column: 1 / -1; height: .5rem; border-radius: 9px; background: var(--bg-subtle); box-shadow: inset 0 0 0 1px var(--border-default); overflow: hidden; }
	u { display: block; height: 100%; border-radius: 9px; background: var(--accent); }
</style>
