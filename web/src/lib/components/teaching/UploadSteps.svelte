<script lang="ts">
	import Icon from '#lib/components/ui/Icon.svelte';

	const { percent }: { percent: number } = $props();
	const sent = $derived(percent >= 100);
</script>

<ol class="grid grid-cols-1 gap-field rounded-xl bg-[var(--bg-subtle)] p-4">
	<li>
		<span class="mark" class:done={sent} class:active={!sent}>
			{#if sent}<Icon name="check" size={16} />{:else}1{/if}
		</span>
		<div class="grid min-w-0 flex-1 gap-related">
			<p class="flex justify-between gap-3 t-body font-medium">
				<span>{sent ? 'Soal sudah terkirim' : 'Mengirim soal'}</span>
				{#if !sent}<span class="tabular text-[var(--text-secondary)]">{percent}%</span>{/if}
			</p>
			{#if !sent}
				<div role="progressbar" aria-label="Mengirim soal" aria-valuemin="0" aria-valuemax="100" aria-valuenow={percent}
					class="h-2 overflow-hidden rounded-full bg-[var(--border-default)]">
					<div class="h-full rounded-full bg-[var(--accent)]" style="width: {percent}%"></div>
				</div>
			{/if}
		</div>
	</li>
	<li>
		<span class="mark" class:active={sent}>
			{#if sent}
				<svg class="h-4 w-4 animate-spin" viewBox="0 0 24 24" fill="none" aria-hidden="true">
					<circle class="opacity-25" cx="12" cy="12" r="10" stroke="currentColor" stroke-width="3" />
					<path class="opacity-90" fill="currentColor" d="M4 12a8 8 0 0 1 8-8v3a5 5 0 0 0-5 5H4z" />
				</svg>
			{:else}2{/if}
		</span>
		<p role="status" class="t-body {sent ? 'font-medium' : 'text-[var(--text-muted)]'}">{sent ? 'Memeriksa kunci, nilai, dan gambar…' : 'Pemeriksaan soal'}</p>
	</li>
</ol>

<style>
	li { display: flex; align-items: flex-start; gap: var(--spacing-compact); }
	.mark { display: grid; place-items: center; flex-shrink: 0; width: 1.5rem; height: 1.5rem; border-radius: 50%; font-size: var(--text-sm); font-weight: 600; border: 1px solid var(--border-strong); color: var(--text-muted); }
	.active { border-color: transparent; background: var(--accent); color: var(--accent-fg); }
	.done { border-color: transparent; background: var(--status-success); color: var(--bg-surface); }
</style>
