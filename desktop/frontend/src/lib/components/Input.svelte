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
		required = false,
		...rest
	}: Props = $props();

	const uid = Math.random().toString(36).slice(2, 9);
	const inputId = $derived(id ?? `input-${uid}`);
</script>

<div class="flex flex-col gap-1.5 {className}">
	{#if label}
		<label for={inputId} class="t-sm font-medium text-[var(--text-secondary)]">
			{label}
			{#if required}
				<span class="text-[var(--status-danger)]" aria-hidden="true">*</span>
			{/if}
		</label>
	{/if}

	<input
		id={inputId}
		bind:value
		{required}
		aria-invalid={error ? 'true' : undefined}
		class="ui-transition h-10 w-full rounded-xl border bg-[var(--bg-surface)] px-3.5 t-body text-[var(--text-primary)] placeholder:text-[var(--text-muted)] disabled:opacity-60 {error
			? 'border-[var(--status-danger)] focus:border-[var(--status-danger)]'
			: 'border-[var(--border-default)] hover:border-[var(--border-strong)] focus:border-[var(--accent)] focus:ring-2 focus:ring-[var(--accent)]/15 focus:outline-none'}"
		{...rest}
	/>

	{#if error}
		<p class="t-sm text-[var(--status-danger)]">{error}</p>
	{:else if hint}
		<p class="t-sm text-[var(--text-muted)]">{hint}</p>
	{/if}
</div>
