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
		sm: 'h-9 px-3 t-sm gap-1.5',
		md: 'h-10 px-4 t-body gap-2',
		lg: 'h-12 px-6 t-body gap-2'
	};

	const variantStyles: Record<ButtonVariant, string> = {
		primary:
			'bg-[var(--accent)] text-[var(--accent-fg)] border border-transparent hover:bg-[var(--accent-hover)]',
		secondary:
			'bg-[var(--bg-surface)] text-[var(--text-primary)] border border-[var(--border-default)] hover:bg-[var(--bg-subtle)] hover:border-[var(--border-strong)]',
		ghost:
			'bg-transparent text-[var(--text-secondary)] border border-transparent hover:bg-[var(--bg-subtle)] hover:text-[var(--text-primary)]',
		danger:
			'bg-[var(--status-danger)] text-white border border-transparent hover:opacity-90',
		warning:
			'bg-[var(--status-warning-soft)] text-[var(--status-warning)] border border-[var(--border-default)] hover:opacity-90'
	};
</script>

<a
	{href}
	class="ui-transition inline-flex items-center justify-center rounded-lg font-medium whitespace-nowrap no-underline {sizeStyles[size]} {variantStyles[variant]} {fullWidth ? 'w-full' : ''} {className}"
	{...rest}
>
	{@render children()}
</a>
