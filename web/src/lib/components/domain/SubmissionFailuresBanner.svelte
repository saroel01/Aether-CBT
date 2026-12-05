<script lang="ts">
	import { onMount } from 'svelte';
	import { apiRequest } from '#lib/api/client.js';
	import { toastState } from '#lib/stores/toast.svelte.js';
	import type { SubmissionFailure, SubmissionReviewItem } from '#lib/types/api.js';
	import { getErrorMessage } from '#lib/utils/errors.js';
	import { formatDateTime } from '#lib/utils/format.js';
	import Button from '#lib/components/ui/Button.svelte';
	import Icon from '#lib/components/ui/Icon.svelte';
	import Input from '#lib/components/ui/Input.svelte';
	import Modal from '#lib/components/ui/Modal.svelte';
	import StatusBadge from '#lib/components/ui/StatusBadge.svelte';

	interface Props {
		alwaysShow?: boolean;
		ondecided?: () => void;
	}

	let { alwaysShow = false, ondecided }: Props = $props();

	let failures = $state<SubmissionFailure[]>([]);
	let reviews = $state<SubmissionReviewItem[]>([]);
	let expanded = $state(false);
	let loading = $state(false);

	let activeDecision = $state<{ item: SubmissionReviewItem; action: 'approve' | 'reject' } | null>(null);
	let decisionReason = $state('');
	let submittingDecision = $state(false);

	const totalAttentionCount = $derived(reviews.length + failures.length);

	export async function refresh(): Promise<void> {
		loading = true;
		try {
			const [failRes, revRes] = await Promise.all([
				apiRequest<SubmissionFailure[]>('/supervisor/submission-failures').catch(() => ({ data: [] as SubmissionFailure[] })),
				apiRequest<SubmissionReviewItem[]>('/supervisor/submission-reviews').catch(() => ({ data: [] as SubmissionReviewItem[] }))
			]);
			failures = Array.isArray(failRes.data) ? failRes.data : [];
			reviews = Array.isArray(revRes.data) ? revRes.data : [];
			if (alwaysShow && (failures.length > 0 || reviews.length > 0)) {
				expanded = true;
			}
		} catch {
			// Silent when endpoint unavailable or unauthorized.
		} finally {
			loading = false;
		}
	}

	function openDecision(item: SubmissionReviewItem, action: 'approve' | 'reject'): void {
		activeDecision = { item, action };
		decisionReason = '';
	}

	async function submitDecision(): Promise<void> {
		if (!activeDecision) return;
		const reason = decisionReason.trim();
		if (!reason) {
			toastState.error('Alasan keputusan wajib diisi untuk catatan audit.');
			return;
		}
		submittingDecision = true;
		try {
			await apiRequest(`/supervisor/submission-reviews/${encodeURIComponent(activeDecision.item.receipt_id)}/decision`, {
				method: 'POST',
				body: {
					action: activeDecision.action,
					reason
				}
			});
			toastState.success(
				activeDecision.action === 'approve'
					? `Kiriman ${activeDecision.item.no_id} disetujui dan dinilai.`
					: `Kiriman ${activeDecision.item.no_id} ditolak dan dicatat di audit.`
			);
			activeDecision = null;
			decisionReason = '';
			await refresh();
			ondecided?.();
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Gagal menyimpan keputusan pemeriksaan.'));
		} finally {
			submittingDecision = false;
		}
	}

	onMount(() => {
		void refresh();
	});
</script>

{#if totalAttentionCount > 0}
	<section
		aria-label="Antrean pemeriksaan dan kegagalan pengumpulan jawaban"
		class="rounded-xl border border-[var(--status-danger)]/40 bg-[var(--status-danger-soft)] px-4 py-3.5"
	>
		<div class="flex flex-wrap items-center justify-between gap-3">
			<div class="flex items-start gap-3">
				<Icon name="alert" size={18} class="mt-0.5 shrink-0 text-[var(--status-danger)]" />
				<div>
					<h3 class="t-body font-semibold text-[var(--status-danger)]">
						{#if reviews.length > 0}
							<span class="tabular">{reviews.length}</span> kiriman menunggu pemeriksaan pengawas
							{#if failures.length > 0}
								· <span class="tabular">{failures.length}</span> catatan kegagalan
							{/if}
						{:else}
							<span class="tabular">{failures.length}</span> pengumpulan jawaban perlu ditinjau
						{/if}
					</h3>
					<p class="t-sm text-[var(--text-secondary)]">
						Kiriman terlambat atau gagal masuk penilaian otomatis tidak langsung menjadi nilai final sampai diputuskan pengawas/admin.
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
			{#if reviews.length > 0}
				<div class="mt-3 overflow-x-auto border-t border-[var(--status-danger)]/20 pt-3">
					<p class="t-sm mb-2 font-semibold text-[var(--text-primary)]">Antrean karantina pemeriksaan</p>
					<table class="w-full border-collapse text-left">
						<thead>
							<tr class="border-b border-[var(--border-default)] text-[var(--text-muted)]">
								<th class="t-sm py-2 pr-4 font-medium">Peserta</th>
								<th class="t-sm py-2 pr-4 font-medium">Status</th>
								<th class="t-sm py-2 pr-4 font-medium">Alasan karantina</th>
								<th class="t-sm py-2 pr-4 font-medium">Waktu kirim</th>
								<th class="t-sm py-2 text-right font-medium">Keputusan</th>
							</tr>
						</thead>
						<tbody class="divide-y divide-[var(--border-default)]">
							{#each reviews as item (item.receipt_id)}
								<tr>
									<td class="t-dense py-2 pr-4">
										<span class="tabular font-medium text-[var(--text-primary)]">{item.no_id}</span>
										{#if item.nama}
											<span class="block text-[var(--text-muted)]">{item.nama}</span>
										{/if}
									</td>
									<td class="t-dense py-2 pr-4">
										<StatusBadge tone={item.status === 'pending_review' ? 'warning' : 'danger'}>
											{item.status === 'pending_review' ? 'Menunggu pemeriksaan' : 'Gagal dinilai'}
										</StatusBadge>
									</td>
									<td class="t-dense py-2 pr-4 text-[var(--text-secondary)]">
										{item.quarantine_reason || item.last_error || '-'}
									</td>
									<td class="t-dense tabular py-2 pr-4 text-[var(--text-muted)]">{formatDateTime(item.submitted_at)}</td>
									<td class="t-dense py-2 text-right">
										{#if item.status === 'pending_review'}
											<div class="inline-flex items-center gap-2">
												<Button variant="primary" size="sm" onclick={() => openDecision(item, 'approve')}>
													Setujui & nilai
												</Button>
												<Button variant="secondary" size="sm" onclick={() => openDecision(item, 'reject')}>
													Tolak
												</Button>
											</div>
										{:else}
											<span class="text-[var(--text-muted)]">Kode: {item.receipt_id}</span>
										{/if}
									</td>
								</tr>
							{/each}
						</tbody>
					</table>
				</div>
			{/if}

			{#if failures.length > 0}
				<div class="mt-3 overflow-x-auto border-t border-[var(--status-danger)]/20 pt-3">
					<p class="t-sm mb-2 font-semibold text-[var(--text-primary)]">Catatan kegagalan pengiriman</p>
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
					<h3 class="t-body font-semibold text-[var(--text-primary)]">Antrean pemeriksaan & penolakan</h3>
					<p class="t-sm text-[var(--text-muted)]">Tidak ada kiriman yang menunggu pemeriksaan atau ditolak.</p>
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

<Modal
	open={activeDecision !== null}
	title={activeDecision?.action === 'approve' ? 'Setujui kiriman karantina?' : 'Tolak kiriman karantina?'}
	size="sm"
	onclose={() => (activeDecision = null)}
>
	{#if activeDecision}
		<div class="flex flex-col gap-3">
			<p class="t-body text-[var(--text-secondary)]">
				Peserta <span class="tabular font-semibold text-[var(--text-primary)]">{activeDecision.item.no_id}</span>
				{#if activeDecision.item.nama} ({activeDecision.item.nama}){/if}
				— tanda terima <span class="tabular font-medium">{activeDecision.item.receipt_id}</span>.
			</p>
			<Input
				id="decision-reason"
				label="Alasan keputusan (wajib untuk log audit)"
				placeholder={activeDecision.action === 'approve' ? 'Mis. Wi-Fi ruang terputus saat pengiriman akhir' : 'Mis. Peserta terlambat tanpa kendala teknis'}
				bind:value={decisionReason}
				required
			/>
		</div>
	{/if}
	{#snippet footer()}
		<Button variant="secondary" onclick={() => (activeDecision = null)} disabled={submittingDecision}>Batal</Button>
		<Button
			variant={activeDecision?.action === 'approve' ? 'primary' : 'danger'}
			loading={submittingDecision}
			onclick={() => void submitDecision()}
		>
			{activeDecision?.action === 'approve' ? 'Setujui & nilai' : 'Tolak kiriman'}
		</Button>
	{/snippet}
</Modal>
