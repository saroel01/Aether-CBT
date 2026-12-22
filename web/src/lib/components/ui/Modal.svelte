<script module lang="ts">
	const panels: HTMLElement[] = [];
	export type ModalSize = 'sm' | 'md' | 'lg' | 'xl';
</script>

<script lang="ts">
	import { tick, type Snippet } from 'svelte';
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

	let panel = $state<HTMLDivElement>();

	function focusable(container: HTMLElement): HTMLElement[] {
		return Array.from(container.querySelectorAll<HTMLElement>(
			'a[href], button, input, select, textarea, [tabindex], [contenteditable="true"]'
		)).filter((el) => el.tabIndex >= 0 && !el.matches(':disabled') &&
			!el.closest('[inert], [hidden]') && el.getClientRects().length > 0 &&
			getComputedStyle(el).visibility !== 'hidden');
	}

	function handleKeydown(e: KeyboardEvent): void {
		if (!panel || panels.at(-1) !== panel || e.defaultPrevented) return;
		if (e.key === 'Escape' && closeOnBackdrop) {
			e.preventDefault();
			handleClose();
		} else if (e.key === 'Tab') {
			const items = focusable(panel);
			const current = items.indexOf(document.activeElement as HTMLElement);
			if (current === -1 || (e.shiftKey ? current === 0 : current === items.length - 1)) {
				e.preventDefault();
				(e.shiftKey ? items.at(-1) ?? panel : items[0] ?? panel).focus();
			}
		}
	}

	$effect(() => {
		if (!open || !panel) return;
		const currentPanel = panel;
		const previous = document.activeElement;
		const unlock = lockBodyScroll();
		panels.push(currentPanel);
		void tick().then(() => {
			if (panels.at(-1) === currentPanel && !currentPanel.contains(document.activeElement)) {
				currentPanel.focus({ preventScroll: true });
			}
		});
		return () => {
			const top = panels.at(-1) === currentPanel;
			const index = panels.indexOf(currentPanel);
			if (index !== -1) panels.splice(index, 1);
			unlock();
			if (!top) return;
			void tick().then(() => {
				const next = panels.at(-1);
				if (previous instanceof HTMLElement && previous.isConnected && (!next || next.contains(previous))) {
					previous.focus({ preventScroll: true });
				} else if (next && !next.contains(document.activeElement)) {
					next.focus({ preventScroll: true });
				}
			});
		};
	});
</script>

<svelte:window onkeydown={handleKeydown} />

{#if open}
	<div
		class="fixed inset-0 z-50 flex items-center justify-center p-2 max-sm:has-[input:not([type=radio])]:items-start sm:p-4"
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
			class="fixed inset-0 bg-black/55 transition-opacity duration-200 ease-[var(--ease-out)] starting:opacity-0"
		></button>

		<!-- Panel -->
		<div
			bind:this={panel}
			tabindex="-1"
			class="relative z-10 max-h-[calc(100dvh-1rem)] w-full overscroll-contain overflow-y-auto outline-none sm:max-h-[calc(100dvh-2rem)] rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface)] shadow-[var(--shadow-elevated)] transition-[opacity,scale] duration-200 ease-[var(--ease-out)] starting:scale-[0.97] starting:opacity-0 {widths[size]}"
		>
			<div class="flex items-center justify-between gap-3 border-b border-[var(--border-default)] px-4 py-3 sm:px-6 sm:py-4">
				<h2 class="t-body font-semibold text-[var(--text-primary)]">{title}</h2>
				{#if closeOnBackdrop}
					<button
						type="button"
						onclick={handleClose}
						aria-label="Tutup"
						class="ui-transition inline-flex h-10 w-10 pointer-coarse:h-11 pointer-coarse:w-11 -my-1.5 -mr-2 shrink-0 items-center justify-center rounded-lg text-[var(--text-muted)] hover:bg-[var(--bg-subtle)] hover:text-[var(--text-primary)]"
					>
						<Icon name="x" size={18} />
					</button>
				{/if}
			</div>

			<div class="px-4 py-4 sm:px-6 sm:py-5">
				{@render children()}
			</div>

			{#if footer}
				<div class="flex flex-wrap items-center justify-end gap-2.5 border-t border-[var(--border-default)] px-4 py-3 sm:px-6">
					{@render footer()}
				</div>
			{/if}
		</div>
	</div>
{/if}
