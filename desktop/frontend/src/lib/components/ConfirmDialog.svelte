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

	let dialog: HTMLDialogElement;
	const id = $props.id();

	$effect(() => {
		if (open && !dialog.open) dialog.showModal();
		else if (!open && dialog.open) dialog.close();
	});
</script>

<dialog bind:this={dialog}
	aria-labelledby={id + '-title'} aria-describedby={id + '-detail'}
	oncancel={(event) => { event.preventDefault(); if (!loading) oncancel(); }}
	class="m-auto max-h-[90vh] w-[min(92vw,28rem)] overflow-y-auto rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface)] p-6 text-[var(--text-primary)] shadow-[var(--shadow-overlay)] backdrop:bg-[#0B1020]/55"
>
	<h3 id={id + '-title'} class="text-[17px] font-semibold">{title}</h3>
	<p id={id + '-detail'} class="mt-2.5 t-body text-[var(--text-secondary)]">{message}</p>
	<div class="mt-6 flex flex-wrap items-center justify-end gap-2.5">
		<Button variant="secondary" disabled={loading} onclick={oncancel}>{cancelLabel}</Button>
		<Button variant={danger ? 'danger' : 'primary'} {loading} onclick={onconfirm}>{confirmLabel}</Button>
	</div>
</dialog>
