<script lang="ts">
	import Button from '#lib/components/ui/Button.svelte';
	let { message, retry }: { message: string; retry: () => void } = $props();
</script>

<div class="flex flex-wrap items-center gap-3 bg-[var(--status-danger-soft)] p-4 text-[var(--status-danger)]">
	<p role="alert" class="t-sm flex-auto">{message}</p>
	<Button variant="secondary" size="sm" onclick={retry}>Coba lagi</Button>
</div>
