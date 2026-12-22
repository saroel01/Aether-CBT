<script lang="ts">
	import type { Snippet } from 'svelte';
	import { tick } from 'svelte';
	import ConfirmDialog from '../lib/components/ConfirmDialog.svelte';
	import Button from '../lib/components/Button.svelte';
	import Icon from '../lib/components/Icon.svelte';
	import PageHead from '../lib/components/PageHead.svelte';
	import Input from '../lib/components/Input.svelte';
	import SegmentedControl, { type SegmentOption } from '../lib/components/SegmentedControl.svelte';
	import Switch from '../lib/components/Switch.svelte';
	import { toastState } from '../lib/stores/toast.svelte';
	import type { LogEntry } from '../lib/types';
	import { copyToClipboard } from '../lib/utils/format';

	interface Props {
		switcher: Snippet;
		logs: LogEntry[];
		onClear: () => Promise<void>;
	}

	let { logs, switcher, onClear }: Props = $props();

	type FilterLevel = 'all' | 'info' | 'warn' | 'error' | 'http';
	let filter = $state<FilterLevel>('all');
	let query = $state('');
	let confirmClear = $state(false);
	let autoScroll = $state(true);
	let scrollContainer = $state<HTMLDivElement | null>(null);

	const levelOptions: ReadonlyArray<SegmentOption<FilterLevel>> = [
		{ value: 'all', label: 'Semua' },
		{ value: 'info', label: 'Informasi' },
		{ value: 'warn', label: 'Peringatan' },
		{ value: 'error', label: 'Kesalahan' },
		{ value: 'http', label: 'Kunjungan' }
	];

	const filteredLogs = $derived.by(() => {
		const q = query.trim().toLowerCase();
		return logs.filter((entry) => {
			if (filter !== 'all' && entry.level !== filter) return false;
			if (q !== '') {
				const haystack = `${entry.timestamp} ${entry.source} ${entry.message}`.toLowerCase();
				if (!haystack.includes(q)) return false;
			}
			return true;
		});
	});

	$effect(() => {
		const count = filteredLogs.length;
		if (!autoScroll || count === 0) return;
		void tick().then(() => {
			if (scrollContainer) {
				scrollContainer.scrollTop = scrollContainer.scrollHeight;
			}
		});
	});

	async function handleCopyLogs(): Promise<void> {
		if (filteredLogs.length === 0) {
			toastState.warning('Belum ada catatan untuk disalin.');
			return;
		}
		const text = filteredLogs
			.map((it) => `[${it.timestamp}] [${it.level.toUpperCase()}] [${it.source}] ${it.message}`)
			.join('\n');
		const ok = await copyToClipboard(text);
		if (ok) {
			toastState.success(`${filteredLogs.length} catatan disalin.`);
		} else {
			toastState.error('Catatan belum tersalin.');
		}
	}

	const levelName = (level: string) => levelOptions.find((option) => option.value === level)?.label ?? level;

	function levelTone(level: string): string {
		switch (level) {
			case 'error':
				return 'text-[var(--status-danger)] font-semibold';
			case 'warn':
				return 'text-[var(--status-warning)] font-semibold';
			case 'http':
				return 'text-[var(--accent)] font-medium';
			default:
				return 'text-[var(--status-success)] font-medium';
		}
	}
</script>

<div class="flex h-full flex-col gap-5">
	<PageHead title="Bantuan teknis">
			<Button variant="secondary" disabled={!filteredLogs.length} onclick={handleCopyLogs}>
				<Icon name="copy" size={15} />
				<span>Salin</span>
			</Button>
			<Button variant="secondary" disabled={!logs.length} onclick={() => (confirmClear = true)}>
				<Icon name="trash" size={15} />
				<span>Hapus semua</span>
			</Button>
	</PageHead>
	{@render switcher()}

	<section
		class="flex h-[calc(100dvh-13.75rem)] min-h-[380px] flex-col card overflow-hidden"
	>
		<!-- Toolbar -->
		<div
			class="flex flex-wrap items-center justify-between gap-3 border-b border-[var(--border-default)] px-5 py-3.5"
		>
			<SegmentedControl
				options={levelOptions}
				value={filter}
				onchange={(next) => (filter = next)}
				ariaLabel="Jenis catatan"
				compact
			/>

			<div class="flex flex-wrap items-center gap-4">
				<Input
					aria-label="Cari catatan"
					bind:value={query}
					placeholder="Cari catatan"
					class="w-56"
				/>
				<div class="shrink-0">
					<Switch
						checked={autoScroll}
						label="Gulir otomatis"
						onchange={(next) => (autoScroll = next)}
					/>
				</div>
			</div>
		</div>

		<!-- Log Stream -->
		<div
			bind:this={scrollContainer}
			class="flex-1 overflow-y-auto divide-y divide-[var(--border-default)]/70"
		>
			{#if filteredLogs.length === 0}
				<div class="flex h-full min-h-[260px] items-center justify-center px-5 py-10 t-body text-[var(--text-muted)]">
					{logs.length ? 'Tidak ada catatan yang cocok.' : 'Belum ada catatan.'}
				</div>
			{:else}
				{#each filteredLogs as entry (entry.id)}
					<div class="grid grid-cols-1 gap-1 px-5 py-2.5 t-sm sm:grid-cols-[76px_76px_92px_minmax(0,1fr)] sm:items-baseline sm:gap-3">
						<span class="tabular text-[var(--text-muted)]">{entry.timestamp}</span>
						<span class="t-dense {levelTone(entry.level)}">{levelName(entry.level)}</span>
						<span class="truncate t-dense text-[var(--text-muted)]">{entry.source}</span>
						<span class="break-words text-[var(--text-primary)]">{entry.message}</span>
					</div>
				{/each}
			{/if}
		</div>

		<div class="border-t border-[var(--border-default)] bg-[var(--bg-subtle)] px-5 py-2 t-dense tabular text-[var(--text-muted)]">
			{filteredLogs.length} dari {logs.length} catatan. Hanya 500 catatan terakhir yang disimpan.
		</div>
	</section>
</div>

<ConfirmDialog
	open={confirmClear}
	title="Hapus semua catatan?"
	message={`${logs.length} catatan akan dihapus, termasuk yang sedang tidak tampil.`}
	confirmLabel="Hapus semua" danger
	oncancel={() => (confirmClear = false)}
	onconfirm={() => { confirmClear = false; void onClear(); }}
/>
