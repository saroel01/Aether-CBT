<script module lang="ts">
	export type ModalSize = 'sm' | 'md' | 'lg' | 'xl';
</script>

<script lang="ts">
	import type { Snippet } from 'svelte';
	import { lockBodyScroll } from '#lib/utils/platform.js';
	import Icon from './Icon.svelte';

	interface Props {
		open: boolean;
		title: string;
		size?: ModalSize;
		closeOnBackdrop?: boolean;
		onclose?: () => void;
		children: Snippet;
		footer?: Snippet;
	}

	let {
		open = $bindable(false),
		title,
		size = 'md',
		closeOnBackdrop = true,
		onclose,
		children,
		footer
	}: Props = $props();

	const widths: Record<ModalSize, string> = {
		sm: 'max-w-md',
		md: 'max-w-lg',
		lg: 'max-w-2xl',
		xl: 'max-w-4xl'
	};

	function handleClose(): void {
		open = false;
		onclose?.();
	}

	function handleKeydown(e: KeyboardEvent): void {
		if (open && e.key === 'Escape' && closeOnBackdrop) {
			e.preventDefault();
			handleClose();
		}
	}

	$effect(() => {
		if (!open) return;
		const unlock = lockBodyScroll();
		return () => unlock();
	});
</script>

<svelte:window onkeydown={handleKeydown} />

{#if open}
	<div
		class="fixed inset-0 z-50 flex items-center justify-center p-4"
		role="dialog"
		aria-modal="true"
		aria-label={title}
	>
		<!-- Backdrop -->
		<button
			type="button"
			tabindex="-1"
			aria-label="Tutup dialog"
			onclick={() => closeOnBackdrop && handleClose()}
			class="fixed inset-0 bg-black/55 backdrop-blur-[2px]"
		></button>

		<!-- Panel -->
		<div
			class="relative z-10 flex max-h-[90dvh] w-full flex-col overflow-hidden rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface)] shadow-[var(--shadow-elevated)] {widths[size]}"
		>
			<div class="flex items-center justify-between gap-4 border-b border-[var(--border-default)] px-6 py-4">
				<h2 class="t-body font-semibold text-[var(--text-primary)]">{title}</h2>
				{#if closeOnBackdrop}
					<button
						type="button"
						onclick={handleClose}
						aria-label="Tutup"
						class="ui-transition inline-flex h-8 w-8 items-center justify-center rounded-md text-[var(--text-muted)] hover:bg-[var(--bg-subtle)] hover:text-[var(--text-primary)]"
					>
						<Icon name="x" size={18} />
					</button>
				{/if}
			</div>

			<div class="overflow-y-auto px-6 py-5">
				{@render children()}
			</div>

			{#if footer}
				<div class="flex items-center justify-end gap-2.5 border-t border-[var(--border-default)] bg-[var(--bg-subtle)]/50 px-6 py-3.5">
					{@render footer()}
				</div>
			{/if}
		</div>
	</div>
{/if}
