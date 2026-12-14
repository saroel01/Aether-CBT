<script lang="ts">
	import { tick } from 'svelte';
	import ConfirmDialog from '../lib/components/ConfirmDialog.svelte';
	import Button from '../lib/components/Button.svelte';
	import Icon from '../lib/components/Icon.svelte';
	import Input from '../lib/components/Input.svelte';
	import SegmentedControl, { type SegmentOption } from '../lib/components/SegmentedControl.svelte';
	import Switch from '../lib/components/Switch.svelte';
	import { toastState } from '../lib/stores/toast.svelte';
	import type { LogEntry } from '../lib/types';
	import { copyToClipboard } from '../lib/utils/format';

	interface Props {
		logs: LogEntry[];
		onClear: () => Promise<void>;
	}

	let { logs, onClear }: Props = $props();

	type FilterLevel = 'all' | 'info' | 'warn' | 'error' | 'http';
	let filter = $state<FilterLevel>('all');
	let query = $state('');
	let confirmClear = $state(false);
	let autoScroll = $state(true);
	let scrollContainer = $state<HTMLDivElement | null>(null);

	const levelOptions: ReadonlyArray<SegmentOption<FilterLevel>> = [
		{ value: 'all', label: 'Semua' },
		{ value: 'info', label: 'Info' },
		{ value: 'warn', label: 'Peringatan' },
		{ value: 'error', label: 'Error' },
		{ value: 'http', label: 'HTTP' }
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
			toastState.warning('Belum ada baris log untuk disalin.');
			return;
		}
		const text = filteredLogs
			.map((it) => `[${it.timestamp}] [${it.level.toUpperCase()}] [${it.source}] ${it.message}`)
			.join('\n');
		const ok = await copyToClipboard(text);
		if (ok) {
			toastState.success(`${filteredLogs.length} baris log berhasil disalin.`);
		} else {
			toastState.error('Gagal menyalin log.');
		}
	}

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
	<header class="flex flex-wrap items-end justify-between gap-4">
		<div class="max-w-xl">
			<h2 class="t-section text-[var(--text-primary)]">Log server</h2>
			<p class="mt-1 t-body text-[var(--text-secondary)]">
				Menyimpan hingga 500 baris terakhir.
			</p>
		</div>
		<div class="flex items-center gap-2">
			<Button variant="secondary" size="sm" disabled={!filteredLogs.length} onclick={handleCopyLogs}>
				<Icon name="copy" size={15} />
				<span>Salin hasil</span>
			</Button>
			<Button variant="secondary" size="sm" disabled={!logs.length} onclick={() => (confirmClear = true)}>
				<Icon name="trash" size={15} />
				<span>Hapus semua</span>
			</Button>
		</div>
	</header>

	<section
		class="flex h-[calc(100dvh-10rem)] min-h-[380px] flex-col overflow-hidden rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface)] shadow-[var(--shadow-card)]"
	>
		<!-- Toolbar -->
		<div
			class="flex flex-wrap items-center justify-between gap-3 border-b border-[var(--border-default)] px-5 py-3.5"
		>
			<SegmentedControl
				options={levelOptions}
				value={filter}
				onchange={(next) => (filter = next)}
				ariaLabel="Filter level log"
				compact
			/>

			<div class="flex flex-wrap items-center gap-4">
				<Input
					aria-label="Cari isi log"
					bind:value={query}
					placeholder="Cari pesan atau IP..."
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
				<div class="flex h-full min-h-[260px] items-center justify-center px-6 py-10 t-body text-[var(--text-muted)]">
					Belum ada entri log yang sesuai dengan filter saat ini.
				</div>
			{:else}
				{#each filteredLogs as entry (entry.id)}
					<div class="grid grid-cols-1 gap-1 px-5 py-2.5 t-sm sm:grid-cols-[76px_76px_92px_minmax(0,1fr)] sm:items-baseline sm:gap-3">
						<span class="tabular text-[var(--text-muted)]">{entry.timestamp}</span>
						<span class="uppercase t-dense {levelTone(entry.level)}">{entry.level}</span>
						<span class="truncate t-dense text-[var(--text-muted)]">{entry.source}</span>
						<span class="break-words text-[var(--text-primary)]">{entry.message}</span>
					</div>
				{/each}
			{/if}
		</div>

		<div class="border-t border-[var(--border-default)] bg-[var(--bg-subtle)] px-5 py-2 t-dense tabular text-[var(--text-muted)]">
			Menampilkan {filteredLogs.length} dari {logs.length} entri tersimpan
		</div>
	</section>
</div>

<ConfirmDialog
	open={confirmClear}
	title="Hapus semua log?"
	message={`Semua ${logs.length} baris di panel akan dihapus, termasuk yang tidak tampil karena filter.`}
	confirmLabel="Hapus semua" danger
	oncancel={() => (confirmClear = false)}
	onconfirm={() => { confirmClear = false; void onClear(); }}
/>
