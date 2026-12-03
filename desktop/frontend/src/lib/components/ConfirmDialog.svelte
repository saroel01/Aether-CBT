<script lang="ts">
	import Button from './Button.svelte';

	interface Props {
		open: boolean;
		title: string;
		message: string;
		confirmLabel?: string;
		cancelLabel?: string;
		danger?: boolean;
		loading?: boolean;
		onconfirm: () => void;
		oncancel: () => void;
	}

	let {
		open,
		title,
		message,
		confirmLabel = 'Lanjutkan',
		cancelLabel = 'Batal',
		danger = false,
		loading = false,
		onconfirm,
		oncancel
	}: Props = $props();

	function handleKeydown(e: KeyboardEvent): void {
		if (open && e.key === 'Escape' && !loading) {
			oncancel();
		}
	}
</script>

<svelte:window onkeydown={handleKeydown} />

{#if open}
	<div
		class="fixed inset-0 z-[80] flex items-center justify-center bg-black/45 p-4 backdrop-blur-[2px]"
		role="dialog"
		aria-modal="true"
		aria-labelledby="confirm-dialog-title"
	>
		<div
			class="w-full max-w-md rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface)] p-6 shadow-[var(--shadow-overlay)]"
		>
			<h3 id="confirm-dialog-title" class="font-display text-[18px] font-bold text-[var(--text-primary)]">
				{title}
			</h3>
			<p class="mt-2.5 t-body text-[var(--text-secondary)]">
				{message}
			</p>
			<div class="mt-6 flex items-center justify-end gap-2.5">
				<Button variant="secondary" disabled={loading} onclick={oncancel}>
					{cancelLabel}
				</Button>
				<Button variant={danger ? 'danger' : 'primary'} {loading} onclick={onconfirm}>
					{confirmLabel}
				</Button>
			</div>
		</div>
	</div>
{/if}
