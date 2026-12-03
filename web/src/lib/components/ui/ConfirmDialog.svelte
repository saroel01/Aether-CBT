<script lang="ts">
	import Button, { type ButtonVariant } from './Button.svelte';
	import Modal from './Modal.svelte';

	interface Props {
		open: boolean;
		title: string;
		message: string;
		confirmLabel?: string;
		cancelLabel?: string;
		variant?: Extract<ButtonVariant, 'danger' | 'warning' | 'primary'>;
		loading?: boolean;
		onconfirm: () => void | Promise<void>;
		oncancel?: () => void;
	}

	let {
		open = $bindable(false),
		title,
		message,
		confirmLabel = 'Konfirmasi',
		cancelLabel = 'Batal',
		variant = 'danger',
		loading = false,
		onconfirm,
		oncancel
	}: Props = $props();

	function handleCancel(): void {
		if (loading) return;
		open = false;
		oncancel?.();
	}
</script>

<Modal bind:open {title} size="sm" closeOnBackdrop={!loading} onclose={oncancel}>
	<p class="t-body prose-measure text-[var(--text-secondary)]">{message}</p>

	{#snippet footer()}
		<Button variant="secondary" disabled={loading} onclick={handleCancel}>{cancelLabel}</Button>
		<Button {variant} {loading} onclick={onconfirm}>{confirmLabel}</Button>
	{/snippet}
</Modal>
