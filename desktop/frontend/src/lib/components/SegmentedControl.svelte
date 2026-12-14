<script module lang="ts">
	import type { IconName } from './Icon.svelte';

	export interface SegmentOption<V extends string = string> {
		value: V;
		label: string;
		icon?: IconName;
	}
</script>

<script lang="ts" generics="T extends string">
	import Icon from './Icon.svelte';

	interface Props {
		options: ReadonlyArray<SegmentOption<T>>;
		value: T;
		onchange: (next: T) => void;
		ariaLabel: string;
		compact?: boolean;
		fullWidth?: boolean;
		iconOnly?: boolean;
	}

	let {
		options,
		value,
		onchange,
		ariaLabel,
		compact = false,
		fullWidth = false,
		iconOnly = false
	}: Props = $props();
</script>

<div
	role="group"
	aria-label={ariaLabel}
	class="inline-flex max-w-full flex-wrap items-center rounded-lg border border-[var(--border-default)] bg-[var(--bg-subtle)] p-1 {fullWidth
		? 'w-full'
		: ''}"
>
	{#each options as opt (opt.value)}
		{@const active = opt.value === value}
		<button
			type="button"
			aria-pressed={active}
			aria-label={opt.label}
			title={opt.label}
			onclick={() => onchange(opt.value)}
			class="ui-transition inline-flex min-w-0 items-center justify-center rounded-lg font-medium whitespace-nowrap {fullWidth
				? 'flex-1'
				: ''} {compact
				? fullWidth
					? 'gap-1 px-1.5 py-1.5 t-dense'
					: 'gap-1.5 px-2.5 py-1.5 t-sm'
				: 'gap-1.5 px-3 py-1.5 t-sm'} {active
				? 'bg-[var(--bg-surface)] text-[var(--accent)] shadow-[var(--shadow-surface)]'
				: 'text-[var(--text-muted)] hover:text-[var(--text-primary)]'}"
		>
			{#if opt.icon}
				<Icon name={opt.icon} size={compact && fullWidth ? 14 : 15} class="shrink-0" />
			{/if}
			{#if !iconOnly}
				<span class="truncate">{opt.label}</span>
			{/if}
		</button>
	{/each}
</div>
