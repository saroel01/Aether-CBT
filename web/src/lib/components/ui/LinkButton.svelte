<script lang="ts">
	import type { Snippet } from 'svelte';
	import type { HTMLAnchorAttributes } from 'svelte/elements';
	import type { ButtonSize, ButtonVariant } from './Button.svelte';

	interface Props extends HTMLAnchorAttributes {
		href: string;
		variant?: ButtonVariant;
		size?: ButtonSize;
		fullWidth?: boolean;
		children: Snippet;
	}

	let {
		href,
		variant = 'primary',
		size = 'md',
		fullWidth = false,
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

<a
	{href}
	class="ui-transition pressable inline-flex items-center justify-center rounded-lg font-medium whitespace-nowrap no-underline {sizeStyles[size]} {variantStyles[variant]} {fullWidth ? 'w-full' : ''} {className}"
	{...rest}
>
	{@render children()}
</a>
