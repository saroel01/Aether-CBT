<script lang="ts">
	import type { Snippet } from 'svelte';

	interface Props {
		title: string;
		detail?: string;
		children?: Snippet;
	}

	let { title, detail = '', children }: Props = $props();
</script>

<header class="head flex flex-wrap items-center justify-between gap-x-6 gap-y-3">
	<div class="min-w-0">
		<h1 class="t-section">{title}</h1>
		{#if detail}<p class="t-sm mt-1 text-[var(--text-muted)]">{detail}</p>{/if}
	</div>
	{#if children}<div class="actions flex flex-wrap items-center gap-2">{@render children()}</div>{/if}
</header>

<style>
	/* Three actions wrap on a phone, so they share the full width in even rows. */
	@media (max-width: 40rem) {
		.actions:has(> :global(:nth-child(3))) { width: 100%; }
		.actions:has(> :global(:nth-child(3))) > :global(*) { flex: 1 1 auto; }
	}
</style>
