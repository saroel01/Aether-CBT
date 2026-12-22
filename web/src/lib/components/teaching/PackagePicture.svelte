<script lang="ts">
	import { onMount } from 'svelte';
	import { apiPicture } from '#lib/api/client.js';

	const { path, label }: { path: string; label: string } = $props();
	let url = $state('');
	let failed = $state(false);

	onMount(() => {
		const abort = new AbortController();
		apiPicture(path, abort.signal).then(u => {
			if (abort.signal.aborted) URL.revokeObjectURL(u);
			else url = u;
		}).catch(() => { failed = !abort.signal.aborted; });
		return () => {
			abort.abort();
			if (url) URL.revokeObjectURL(url);
		};
	});
</script>

{#if url}
	<img src={url} alt={label} class="max-h-80 max-w-full rounded-lg border border-[var(--border-default)] bg-white object-contain" />
{:else if failed}
	<p class="t-sm text-[var(--status-warning)]">Gambar tidak dapat dimuat.</p>
{:else}
	<div class="h-24 w-40 max-w-full rounded-lg bg-[var(--bg-subtle)]" role="status" aria-label="Memuat gambar"></div>
{/if}
