<script lang="ts">
	import { toastState, type ToastTone } from '#lib/stores/toast.svelte.js';
	import Icon, { type IconName } from './Icon.svelte';

	const toneAccent: Record<ToastTone, string> = {
		success: 'border-l-[var(--status-success)] text-[var(--status-success)]',
		error: 'border-l-[var(--status-danger)] text-[var(--status-danger)]',
		warning: 'border-l-[var(--status-warning)] text-[var(--status-warning)]',
		info: 'border-l-[var(--accent)] text-[var(--accent)]'
	};

	const toneIcon: Record<ToastTone, IconName> = {
		success: 'check',
		error: 'alert',
		warning: 'alert',
		info: 'shield'
	};
</script>

{#if toastState.items.length > 0}
	<div
		class="no-print pointer-events-none fixed right-4 bottom-4 left-4 z-[100] flex max-w-sm flex-col gap-2 sm:left-auto sm:w-full"
		aria-live="polite"
	>
		{#each toastState.items as item (item.id)}
			<div
				role="alert"
				class="pointer-events-auto flex items-start gap-3 rounded-lg border border-[var(--border-default)] border-l-4 bg-[var(--bg-surface)] px-4 py-3 shadow-[var(--shadow-overlay)] {toneAccent[item.tone]}"
			>
				<Icon name={toneIcon[item.tone]} size={18} class="mt-0.5 shrink-0" />
				<p class="t-sm flex-1 text-[var(--text-primary)]">{item.message}</p>
				<button
					type="button"
					aria-label="Tutup notifikasi"
					onclick={() => toastState.dismiss(item.id)}
					class="ui-transition inline-flex h-6 w-6 shrink-0 items-center justify-center rounded text-[var(--text-muted)] hover:bg-[var(--bg-subtle)] hover:text-[var(--text-primary)]"
				>
					<Icon name="x" size={14} />
				</button>
			</div>
		{/each}
	</div>
{/if}
