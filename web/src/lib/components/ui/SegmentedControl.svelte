<script module lang="ts">
	import type { IconName } from './Icon.svelte';

	export interface SegmentOption<V extends string> {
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
		onchange?: (value: T) => void;
		ariaLabel: string;
		compact?: boolean;
		iconOnly?: boolean;
	}

	let {
		options,
		value = $bindable(),
		onchange,
		ariaLabel,
		compact = false,
		iconOnly = false
	}: Props = $props();

	function select(next: T): void {
		value = next;
		onchange?.(next);
	}
</script>

<div
	role="radiogroup"
	aria-label={ariaLabel}
	class="inline-flex items-center rounded-xl bg-[var(--bg-subtle)] p-1"
>
	{#each options as opt (opt.value)}
		{@const active = value === opt.value}
		<button
			type="button"
			role="radio"
			aria-checked={active}
			title={opt.label}
			onclick={() => select(opt.value)}
			class="ui-transition inline-flex items-center justify-center gap-1.5 rounded-lg font-medium whitespace-nowrap {compact
				? 'h-8 px-2.5 pointer-coarse:h-11 pointer-coarse:min-w-11 t-sm'
				: 'h-10 px-3.5 pointer-coarse:h-11 t-sm'} {active
				? 'bg-[var(--bg-surface)] text-[var(--text-primary)] ring-1 ring-[var(--border-strong)]'
				: 'text-[var(--text-muted)] hover:text-[var(--text-primary)]'}"
		>
			{#if opt.icon}
				<Icon name={opt.icon} size={15} />
			{/if}
			{#if !iconOnly}
				<span>{opt.label}</span>
			{:else}
				<span class="sr-only">{opt.label}</span>
			{/if}
		</button>
	{/each}
</div>
