<script lang="ts">
	import type { Snippet } from 'svelte';
	import Icon, { type IconName } from './Icon.svelte';

	interface Props {
		title: string;
		description?: string;
		icon?: IconName;
		action?: Snippet;
	}

	let { title, description = '', icon = 'file-text', action }: Props = $props();
</script>

<div class="flex flex-col items-center justify-center py-12 text-center">
	<div class="mb-3 inline-flex h-11 w-11 items-center justify-center rounded-lg bg-[var(--bg-subtle)] text-[var(--text-muted)]">
		<Icon name={icon} size={20} />
	</div>
	<h3 class="t-body font-semibold text-[var(--text-primary)]">{title}</h3>
	{#if description}
		<p class="t-sm prose-measure mt-1 text-[var(--text-muted)]">{description}</p>
	{/if}
	{#if action}
		<div class="mt-4">
			{@render action()}
		</div>
	{/if}
</div>
