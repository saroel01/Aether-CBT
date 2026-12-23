<script lang="ts">
	import { toastState } from '#lib/stores/toast.svelte.js';
	import { copyText, generateSecurePassword } from '#lib/utils/clipboard.js';
	import Button from './Button.svelte';
	import Icon from './Icon.svelte';

	interface Props {
		label?: string;
		value?: string;
		placeholder?: string;
		required?: boolean;
		minlength?: number;
		allowGenerate?: boolean;
		hint?: string;
	}

	let {
		label = 'Kata sandi',
		value = $bindable(''),
		placeholder = 'Masukkan kata sandi',
		required = false,
		minlength,
		allowGenerate = true,
		hint = ''
	}: Props = $props();

	let visible = $state(false);
	const fieldId = `pw-${Math.random().toString(36).slice(2, 9)}`;

	function handleGenerate(): void {
		value = generateSecurePassword(12);
		visible = true;
	}

	async function handleCopy(): Promise<void> {
		if (!value) return;
		const ok = await copyText(value);
		if (ok) {
			toastState.success('Kata sandi disalin ke papan klip.');
		} else {
			toastState.warning('Gagal menyalin otomatis. Silakan salin manual.');
		}
	}
</script>

<div class="flex flex-col gap-1.5">
	<label for={fieldId} class="t-sm font-medium text-[var(--text-secondary)]">{label}</label>
	<div class="flex items-center gap-2">
		<div class="relative flex-1">
			<input
				id={fieldId}
				type={visible ? 'text' : 'password'}
				bind:value
				{placeholder}
				{required}
				{minlength}
				autocomplete="new-password"
				class="ui-transition h-11 w-full rounded-lg border border-[var(--border-control)] bg-[var(--bg-surface)] pr-12 pl-3.5 t-body text-[var(--text-primary)] placeholder:text-[var(--text-muted)] hover:border-[var(--text-secondary)] focus:border-[var(--accent)]"
			/>
			<button
				type="button"
				onclick={() => (visible = !visible)}
				aria-label={visible ? 'Sembunyikan kata sandi' : 'Tampilkan kata sandi'}
				class="ui-transition absolute top-1/2 right-0.5 inline-flex h-10 w-10 -translate-y-1/2 items-center justify-center rounded-lg text-[var(--text-muted)] hover:bg-[var(--bg-subtle)] hover:text-[var(--text-primary)]"
			>
				<Icon name={visible ? 'eye-off' : 'eye'} size={16} />
			</button>
		</div>

		{#if allowGenerate}
			<Button variant="secondary" size="md" onclick={handleGenerate} title="Buat kata sandi acak">
				<Icon name="key" size={16} />
				<span class="hidden sm:inline">Buat acak</span>
			</Button>
		{/if}

		{#if value}
			<Button variant="secondary" size="md" onclick={handleCopy} title="Salin kata sandi">
				<Icon name="copy" size={16} />
			</Button>
		{/if}
	</div>
	{#if hint}
		<p class="t-sm text-[var(--text-muted)]">{hint}</p>
	{/if}
</div>
