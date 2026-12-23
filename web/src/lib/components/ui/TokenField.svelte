<script lang="ts">
	import { toastState } from '#lib/stores/toast.svelte.js';
	import { copyText, generateSessionToken, type ExamTokenMode } from '#lib/utils/clipboard.js';
	import Button from './Button.svelte';
	import Icon from './Icon.svelte';
	import SegmentedControl, { type SegmentOption } from './SegmentedControl.svelte';

	interface Props {
		label?: string;
		value?: string;
		required?: boolean;
	}

	let { label = 'Token ujian', value = $bindable(''), required = true }: Props = $props();

	let mode = $state<ExamTokenMode>('mixed');
	let lenStr = $state<'6' | '7'>('6');
	const inputId = `token-${Math.random().toString(36).slice(2, 9)}`;

	const modeOptions: ReadonlyArray<SegmentOption<ExamTokenMode>> = [
		{ value: 'mixed', label: 'Campuran' },
		{ value: 'letters', label: 'Huruf' },
		{ value: 'digits', label: 'Angka' }
	];

	const lenOptions: ReadonlyArray<SegmentOption<'6' | '7'>> = [
		{ value: '6', label: '6 karakter' },
		{ value: '7', label: '7 karakter' }
	];

	function handleGenerate(): void {
		const len: 6 | 7 = lenStr === '7' ? 7 : 6;
		value = generateSessionToken(len, mode);
	}

	function handleInput(e: Event): void {
		const el = e.currentTarget as HTMLInputElement;
		// Strip O, 0, I, 1 and keep max 7 uppercase alphanumeric characters.
		const cleaned = el.value
			.toUpperCase()
			.replace(/[^A-Z0-9]/g, '')
			.replace(/[O0I1]/g, '')
			.slice(0, 7);
		value = cleaned;
		if (el.value !== cleaned) el.value = cleaned;
	}

	async function handleCopy(): Promise<void> {
		if (!value) return;
		if (await copyText(value)) {
			toastState.success('Token disalin ke papan klip.');
		}
	}
</script>

<div class="flex flex-col gap-related">
	<div class="flex flex-col gap-label">
		<label for={inputId} class="t-sm font-medium text-[var(--text-secondary)]">{label}</label>

		<div class="flex flex-wrap items-center gap-related">
			<input
				id={inputId}
				type="text"
				{value}
				oninput={handleInput}
				maxlength={7}
				{required}
				placeholder="Contoh: K7M4P9"
				autocomplete="off"
				class="ui-transition t-body tabular h-11 min-w-0 grow basis-full min-[24rem]:basis-0 rounded-lg border border-[var(--border-control)] bg-[var(--bg-surface)] px-compact font-semibold tracking-[0.2em] text-[var(--text-primary)] uppercase placeholder:font-normal placeholder:tracking-normal placeholder:normal-case placeholder:text-[var(--text-muted)] hover:border-[var(--border-strong)] focus:border-[var(--accent)]"
			/>
			<Button variant="secondary" class="min-h-11 max-[24rem]:grow" onclick={handleGenerate} title="Buat token acak">
				<Icon name="refresh" size={15} />
				<span>Acak</span>
			</Button>
			{#if value}
				<Button variant="secondary" class="min-h-11" onclick={handleCopy} title="Salin token">
					<Icon name="copy" size={15} />
				</Button>
			{/if}
		</div>
	</div>

	<div class="flex flex-wrap items-center gap-related">
		<SegmentedControl
			options={modeOptions}
			bind:value={mode}
			onchange={() => handleGenerate()}
			ariaLabel="Jenis karakter token"
			compact
		/>
		<SegmentedControl
			options={lenOptions}
			bind:value={lenStr}
			onchange={() => handleGenerate()}
			ariaLabel="Panjang token"
			compact
		/>
	</div>

	<p class="t-sm text-[var(--text-muted)]">
		Maksimal 7 karakter tanpa huruf O, I dan angka 0, 1 agar mudah dibaca di ruang ujian.
	</p>
</div>
