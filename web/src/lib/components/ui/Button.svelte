<script module lang="ts">
	export type ButtonVariant = 'primary' | 'secondary' | 'ghost' | 'danger' | 'warning';
	export type ButtonSize = 'sm' | 'md' | 'lg';
</script>

<script lang="ts">
	import type { Snippet } from 'svelte';
	import type { HTMLButtonAttributes } from 'svelte/elements';

	interface Props extends HTMLButtonAttributes {
		variant?: ButtonVariant;
		size?: ButtonSize;
		loading?: boolean;
		fullWidth?: boolean;
		children: Snippet;
	}

	let {
		variant = 'primary',
		size = 'md',
		loading = false,
		fullWidth = false,
		disabled = false,
		type = 'button',
		class: className = '',
		children,
		...rest
	}: Props = $props();

	const sizeStyles: Record<ButtonSize, string> = {
		sm: 'h-9 pointer-coarse:min-h-11 px-3 t-sm gap-1.5',
		md: 'h-10 pointer-coarse:min-h-11 px-4 t-body gap-2',
		lg: 'h-12 px-6 t-body gap-2'
	};

	const variantStyles: Record<ButtonVariant, string> = {
		primary:
			'bg-[var(--accent)] text-[var(--accent-fg)] border border-transparent shadow-[inset_0_1px_0_rgb(255_255_255/0.14),0_1px_2px_rgb(18_28_56/0.2)] hover:bg-[var(--accent-hover)]',
		secondary:
			'bg-[var(--bg-surface)] text-[var(--text-primary)] border border-[var(--border-strong)] shadow-[var(--shadow-surface)] hover:bg-[var(--bg-subtle)]',
		ghost:
			'bg-transparent text-[var(--text-secondary)] border border-transparent hover:bg-[var(--bg-subtle)] hover:text-[var(--text-primary)]',
		danger:
			'bg-[var(--status-danger)] text-[var(--status-danger-fg)] border border-transparent hover:opacity-90',
		warning:
			'bg-[var(--status-warning-soft)] text-[var(--status-warning)] border border-[var(--border-default)] hover:opacity-90'
	};
</script>

<button
	{type}
	disabled={disabled || loading}
	class="ui-transition pressable inline-flex items-center justify-center rounded-lg font-medium whitespace-nowrap select-none disabled:opacity-50 {sizeStyles[size]} {variantStyles[variant]} {fullWidth ? 'w-full' : ''} {className}"
	{...rest}
>
	{#if loading}
		<svg class="h-4 w-4 animate-spin" viewBox="0 0 24 24" fill="none" aria-hidden="true">
			<circle class="opacity-25" cx="12" cy="12" r="10" stroke="currentColor" stroke-width="3" />
			<path class="opacity-90" fill="currentColor" d="M4 12a8 8 0 0 1 8-8v3a5 5 0 0 0-5 5H4z" />
		</svg>
	{/if}
	{@render children()}
</button>
