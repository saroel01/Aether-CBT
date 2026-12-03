<script lang="ts">
	import { toastState, type ToastKind } from '../stores/toast.svelte';
	import Icon, { type IconName } from './Icon.svelte';

	const iconByKind: Record<ToastKind, IconName> = {
		info: 'activity',
		success: 'check-circle',
		warning: 'alert',
		error: 'x-circle'
	};

	const accentByKind: Record<ToastKind, string> = {
		info: 'text-[var(--accent)]',
		success: 'text-[var(--status-success)]',
		warning: 'text-[var(--status-warning)]',
		error: 'text-[var(--status-danger)]'
	};
</script>

<div
	aria-live="polite"
	class="pointer-events-none fixed right-5 bottom-5 z-[90] flex max-w-sm flex-col gap-2"
>
	{#each toastState.items as item (item.id)}
		<div
			class="pointer-events-auto flex items-start gap-3 rounded-xl border border-[var(--border-default)] bg-[var(--bg-surface)] px-4 py-3 shadow-[var(--shadow-elevated)]"
		>
			<Icon name={iconByKind[item.kind]} size={18} class="mt-0.5 shrink-0 {accentByKind[item.kind]}" />
			<p class="t-sm flex-1 text-[var(--text-primary)]">{item.message}</p>
			<button
				type="button"
				aria-label="Tutup notifikasi"
				onclick={() => toastState.dismiss(item.id)}
				class="ui-transition rounded-md p-0.5 text-[var(--text-muted)] hover:bg-[var(--bg-subtle)] hover:text-[var(--text-primary)]"
			>
				<Icon name="x" size={14} />
			</button>
		</div>
	{/each}
</div>
