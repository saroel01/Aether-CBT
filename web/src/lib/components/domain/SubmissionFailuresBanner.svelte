<script lang="ts">
	import { onMount } from 'svelte';
	import { apiRequest } from '#lib/api/client.js';
	import type { SubmissionFailure } from '#lib/types/api.js';
	import { formatDateTime } from '#lib/utils/format.js';
	import Icon from '#lib/components/ui/Icon.svelte';

	interface Props {
		alwaysShow?: boolean;
	}

	let { alwaysShow = false }: Props = $props();

	let failures = $state<SubmissionFailure[]>([]);
	let expanded = $state(false);
	let loading = $state(false);

	export async function refresh(): Promise<void> {
		loading = true;
		try {
			const res = await apiRequest<SubmissionFailure[]>('/supervisor/submission-failures');
			failures = Array.isArray(res.data) ? res.data : [];
			if (alwaysShow && failures.length > 0) {
				expanded = true;
			}
		} catch {
			// Silent when endpoint unavailable or unauthorized.
		} finally {
			loading = false;
		}
	}

	onMount(() => {
		void refresh();
	});
</script>

{#if failures.length > 0}
	<section
		aria-label="Kegagalan pengumpulan jawaban"
		class="rounded-xl border border-[var(--status-danger)]/40 bg-[var(--status-danger-soft)] px-4 py-3.5"
	>
		<div class="flex flex-wrap items-center justify-between gap-3">
			<div class="flex items-start gap-3">
				<Icon name="alert" size={18} class="mt-0.5 shrink-0 text-[var(--status-danger)]" />
				<div>
					<h3 class="t-body font-semibold text-[var(--status-danger)]">
						<span class="tabular">{failures.length}</span> pengumpulan jawaban perlu ditinjau
					</h3>
					<p class="t-sm text-[var(--text-secondary)]">
						Terdapat pengiriman hasil ujian yang ditolak atau gagal masuk antrean.
					</p>
				</div>
			</div>
			<div class="flex items-center gap-3">
				{#if alwaysShow}
					<button
						type="button"
						onclick={() => void refresh()}
						disabled={loading}
						class="t-sm font-medium text-[var(--text-secondary)] underline-offset-4 hover:underline disabled:opacity-50"
					>
						Muat ulang
					</button>
				{/if}
				<button
					type="button"
					onclick={() => (expanded = !expanded)}
					class="t-sm font-medium text-[var(--status-danger)] underline-offset-4 hover:underline"
				>
					{expanded ? 'Sembunyikan rincian' : 'Lihat rincian'}
				</button>
			</div>
		</div>

		{#if expanded}
			<div class="mt-3 overflow-x-auto border-t border-[var(--status-danger)]/20 pt-3">
				<table class="w-full border-collapse text-left">
					<thead>
						<tr class="border-b border-[var(--border-default)] text-[var(--text-muted)]">
							<th class="t-sm py-2 pr-4 font-medium">No. peserta</th>
							<th class="t-sm py-2 pr-4 font-medium">Alasan</th>
							<th class="t-sm py-2 font-medium">Waktu kirim</th>
						</tr>
					</thead>
					<tbody class="divide-y divide-[var(--border-default)]">
						{#each failures as item (item.id)}
							<tr>
								<td class="t-dense tabular py-2 pr-4 font-medium text-[var(--text-primary)]">{item.no_id}</td>
								<td class="t-dense py-2 pr-4 text-[var(--status-danger)]">{item.error_message}</td>
								<td class="t-dense tabular py-2 text-[var(--text-muted)]">{formatDateTime(item.submitted_at)}</td>
							</tr>
						{/each}
					</tbody>
				</table>
			</div>
		{/if}
	</section>
{:else if alwaysShow}
	<section
		aria-label="Antrean pengiriman yang ditolak"
		class="rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface)] px-5 py-4 shadow-[var(--shadow-card)]"
	>
		<div class="flex flex-wrap items-center justify-between gap-3">
			<div class="flex items-center gap-3">
				<span class="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg bg-[var(--status-success-soft)] text-[var(--status-success)]">
					<Icon name="check" size={16} />
				</span>
				<div>
					<h3 class="t-body font-semibold text-[var(--text-primary)]">Antrean pengiriman ditolak</h3>
					<p class="t-sm text-[var(--text-muted)]">Tidak ada pengiriman yang ditolak.</p>
				</div>
			</div>
			<button
				type="button"
				onclick={() => void refresh()}
				disabled={loading}
				class="t-sm font-medium text-[var(--accent)] underline-offset-4 hover:underline disabled:opacity-50"
			>
				{loading ? 'Memeriksa...' : 'Periksa ulang'}
			</button>
		</div>
	</section>
{/if}
