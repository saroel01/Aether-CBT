<script lang="ts">
	import type { HTMLInputAttributes } from 'svelte/elements';

	interface Props extends Omit<HTMLInputAttributes, 'value'> {
		label?: string;
		value?: string;
		error?: string;
		hint?: string;
	}

	let {
		label = '',
		value = $bindable(''),
		error = '',
		hint = '',
		id,
		class: className = '',
		...rest
	}: Props = $props();

	const fallbackId = `field-${Math.random().toString(36).slice(2, 9)}`;
	const inputId = $derived(id ?? fallbackId);
</script>

<div class="flex flex-col gap-[var(--field-label-gap,0.375rem)]">
	{#if label}
		<label for={inputId} class="t-sm font-medium text-[var(--text-secondary)]">
			{label}
		</label>
	{/if}
	<input
		id={inputId}
		bind:value
		class="ui-transition h-11 w-full rounded-lg border bg-[var(--bg-surface)] px-3.5 t-body text-[var(--text-primary)] placeholder:text-[var(--text-muted)] disabled:opacity-60 {error
			? 'border-[var(--status-danger)]'
			: 'border-[var(--border-control)] hover:border-[var(--text-secondary)] focus:border-[var(--accent)]'} {className}"
		aria-invalid={error ? 'true' : undefined}
		{...rest}
	/>
	{#if error}
		<p class="t-sm text-[var(--status-danger)]">{error}</p>
	{:else if hint}
		<p class="t-sm text-[var(--text-muted)]">{hint}</p>
	{/if}
</div>
