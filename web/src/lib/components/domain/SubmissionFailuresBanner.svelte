<script lang="ts">
	import { onMount } from 'svelte';
	import { apiRequest } from '#lib/api/client.js';
	import { toastState } from '#lib/stores/toast.svelte.js';
	import type { SubmissionFailure, SubmissionReviewItem } from '#lib/types/api.js';
	import { getErrorMessage } from '#lib/utils/errors.js';
	import { formatDateTime, type SchoolTimezone } from '#lib/utils/format.js';
	import { LATER_ANSWERS } from '#lib/exam/studentReceipt.js';
	import { reviewReason } from '#lib/exam/unsentAnswers.js';
	import Button from '#lib/components/ui/Button.svelte';
	import Icon from '#lib/components/ui/Icon.svelte';
	import Input from '#lib/components/ui/Input.svelte';
	import Modal from '#lib/components/ui/Modal.svelte';
	import StatusBadge from '#lib/components/ui/StatusBadge.svelte';

	interface Props {
		alwaysShow?: boolean;
		zone?: SchoolTimezone;
		/** Where the queues are read: the supervisor's room, or the quiz of a teacher. */
		base?: string;
		ondecided?: () => void;
	}

	let { alwaysShow = false, zone, base = '/supervisor', ondecided }: Props = $props();

	let failures = $state<SubmissionFailure[]>([]);
	let reviews = $state<SubmissionReviewItem[]>([]);
	let expanded = $state(false);
	let loading = $state(false);

	let activeDecision = $state<{ item: SubmissionReviewItem; action: 'approve' | 'reject' } | null>(null);
	let decisionReason = $state('');
	let submittingDecision = $state(false);

	const totalAttentionCount = $derived(reviews.length + failures.length);

	let reviewUnavailable = $state(false);
	let failureUnavailable = $state(false);
	let checked = $state(false);
	let refreshNumber = 0;

	export async function refresh(): Promise<void> {
		const requestId = ++refreshNumber;
		loading = true;
		const [failRes, revRes] = await Promise.allSettled([
			apiRequest<SubmissionFailure[]>(base + '/submission-failures'),
			apiRequest<SubmissionReviewItem[]>(base + '/submission-reviews')
		]);
		if (refreshNumber !== requestId) return;

		// Do not turn an unavailable queue into an empty state.
		failureUnavailable = failRes.status === 'rejected';
		reviewUnavailable = revRes.status === 'rejected';
		if (failRes.status === 'fulfilled') failures = Array.isArray(failRes.value.data) ? failRes.value.data : [];
		if (revRes.status === 'fulfilled') reviews = Array.isArray(revRes.value.data) ? revRes.value.data : [];
		if (!checked && alwaysShow && totalAttentionCount > 0) expanded = true;
		checked = true;
		loading = false;
	}

	function openDecision(item: SubmissionReviewItem, action: 'approve' | 'reject'): void {
		activeDecision = { item, action };
		decisionReason = '';
	}

	async function submitDecision(): Promise<void> {
		if (!activeDecision || submittingDecision || reviewUnavailable) return;
		const reason = decisionReason.trim();
		if (!reason) {
			toastState.error('Masukkan alasan keputusan.');
			return;
		}
		submittingDecision = true;
		try {
			await apiRequest(`${base}/submission-reviews/${encodeURIComponent(activeDecision.item.receipt_id)}/decision`, {
				method: 'POST',
				body: {
					action: activeDecision.action,
					reason
				}
			});
			toastState.success(
				activeDecision.action === 'approve'
					? `Jawaban ${activeDecision.item.no_id} disetujui untuk dinilai.`
					: `Jawaban ${activeDecision.item.no_id} ditolak.`
			);
			reviews = reviews.filter((item) => item.receipt_id !== activeDecision?.item.receipt_id);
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

{#if reviewUnavailable || failureUnavailable}
	<div role="alert" class="flex flex-wrap items-center justify-between gap-2 rounded-xl bg-[var(--status-warning-soft)] p-3 text-[var(--status-warning)]">
		Status jawaban belum dapat diperbarui.
		<Button variant="secondary" size="sm" onclick={() => void refresh()} disabled={loading}>Periksa ulang</Button>
	</div>
{/if}
{#if totalAttentionCount > 0}
	<section
		aria-label="Jawaban yang perlu diperiksa"
		class="rounded-xl bg-[var(--status-warning-soft)] px-4 py-3"
	>
		<div class="flex flex-wrap items-center justify-between gap-3">
			<div class="flex items-start gap-3">
				<Icon name="alert" size={18} class="mt-0.5 shrink-0 text-[var(--status-warning)]" />
				<div>
					<h3 class="t-body font-semibold text-[var(--status-warning)]">
						{#if reviews.length > 0}
							<span class="tabular">{reviews.length}</span> jawaban menunggu diperiksa
							{#if failures.length > 0}
								· <span class="tabular">{failures.length}</span> pengiriman jawaban bermasalah
							{/if}
						{:else}
							<span class="tabular">{failures.length}</span> pengiriman jawaban bermasalah
						{/if}
					</h3>
					{#if reviews.some((item) => item.status === 'pending_review' && item.quarantine_reason !== LATER_ANSWERS)}
						<p class="t-sm text-[var(--text-secondary)]">Jawaban ini belum dinilai sebelum disetujui.</p>
					{:else if reviews.some((item) => item.quarantine_reason === LATER_ANSWERS)}
						<p class="t-sm text-[var(--text-secondary)]">Nilai siswa ini sudah ada dari jawaban di server. Periksa apakah kiriman yang baru boleh menggantikannya.</p>
					{/if}
				</div>
			</div>
			<div class="flex flex-wrap items-center gap-3">
				{#if alwaysShow}
					<button
						type="button"
						onclick={() => void refresh()}
						disabled={loading}
						class="t-sm min-h-11 font-medium text-[var(--text-secondary)] underline-offset-4 hover:underline disabled:opacity-50"
					>
						Muat ulang
					</button>
				{/if}
				<button
					type="button"
					aria-expanded={expanded}
					onclick={() => (expanded = !expanded)}
					class="t-sm min-h-11 font-medium text-[var(--status-warning)] underline-offset-4 hover:underline"
				>
					{expanded ? 'Sembunyikan rincian' : 'Lihat rincian'}
				</button>
			</div>
		</div>

		{#if expanded}
			{#if reviews.length > 0}
				<div class="mt-3 max-h-96 overflow-auto border-t border-[var(--status-warning)]/20 pt-3">
					<p class="t-sm mb-2 font-semibold text-[var(--text-primary)]">Menunggu diperiksa</p>
					<table class="w-full border-collapse text-left">
						<thead>
							<tr class="border-b border-[var(--border-default)] text-[var(--text-muted)]">
								<th class="t-sm py-2 pr-4 font-medium">Siswa</th>
								<th class="t-sm py-2 pr-4 font-medium">Status</th>
								<th class="t-sm py-2 pr-4 font-medium">Alasan</th>
								<th class="t-sm py-2 pr-4 font-medium">Waktu kirim</th>
								<th class="t-sm py-2 text-right font-medium">Keputusan</th>
							</tr>
						</thead>
						<tbody class="divide-y divide-[var(--border-default)]">
							{#each reviews as item (item.receipt_id)}
								<tr>
									<td class="t-sm py-2 pr-4">
										<span class="tabular font-medium text-[var(--text-primary)]">{item.no_id}</span>
										{#if item.nama}
											<span class="block text-[var(--text-muted)]">{item.nama}</span>
										{/if}
									</td>
									<td class="t-sm py-2 pr-4">
										<StatusBadge tone={item.status === 'pending_review' ? 'warning' : 'danger'}>
											{item.status === 'pending_review' ? 'Menunggu pemeriksaan' : 'Gagal dinilai'}
										</StatusBadge>
									</td>
									<td class="t-sm py-2 pr-4 text-[var(--text-secondary)]">
										{reviewReason(item.quarantine_reason || item.last_error)}
									</td>
									<td class="t-sm tabular py-2 pr-4 text-[var(--text-muted)]">{formatDateTime(item.submitted_at, zone)}</td>
									<td class="t-sm py-2 text-right">
										{#if item.status === 'pending_review'}
											<div class="inline-flex flex-wrap items-center gap-2">
												<Button variant="primary" size="sm" disabled={reviewUnavailable} onclick={() => openDecision(item, 'approve')}>
													Setujui dan nilai
												</Button>
												<Button variant="secondary" size="sm" disabled={reviewUnavailable} onclick={() => openDecision(item, 'reject')}>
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
				<div class="mt-3 max-h-96 overflow-auto border-t border-[var(--status-warning)]/20 pt-3">
					<p class="t-sm mb-2 font-semibold text-[var(--text-primary)]">Pengiriman jawaban bermasalah</p>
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
									<td class="t-sm tabular py-2 pr-4 font-medium text-[var(--text-primary)]">{item.no_id}</td>
									<td class="t-sm py-2 pr-4 text-[var(--status-warning)]">{reviewReason(item.error_message)}</td>
									<td class="t-sm tabular py-2 text-[var(--text-muted)]">{formatDateTime(item.submitted_at, zone)}</td>
								</tr>
							{/each}
						</tbody>
					</table>
				</div>
			{/if}
		{/if}
	</section>
{:else if alwaysShow && checked && !reviewUnavailable && !failureUnavailable}
	<section
		aria-label="Pengiriman jawaban"
		class="rounded-xl border border-[var(--border-default)] px-4 py-3"
	>
		<div class="flex flex-wrap items-center justify-between gap-3">
			<div class="flex flex-wrap items-center gap-3">
				<span class="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg bg-[var(--status-success-soft)] text-[var(--status-success)]">
					<Icon name="check" size={16} />
				</span>
				<div>
					<h3 class="t-body font-semibold text-[var(--text-primary)]">Pengiriman jawaban</h3>
					<p class="t-sm text-[var(--text-muted)]">Tidak ada jawaban yang perlu diperiksa.</p>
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
	closeOnBackdrop={!submittingDecision}
	title={activeDecision?.action === 'approve' ? 'Setujui jawaban?' : 'Tolak jawaban?'}
	size="sm"
	onclose={() => (activeDecision = null)}
>
	{#if activeDecision}
		<div class="flex flex-col gap-3">
			<p class="t-body text-[var(--text-secondary)]">
				Siswa <span class="tabular font-semibold text-[var(--text-primary)]">{activeDecision.item.no_id}</span>
				{#if activeDecision.item.nama} ({activeDecision.item.nama}){/if}
				· Tanda terima <span class="tabular font-medium [overflow-wrap:anywhere]">{activeDecision.item.receipt_id}</span>.
			</p>
			{#if activeDecision.item.quarantine_reason === LATER_ANSWERS}
				<p class="t-body text-[var(--text-secondary)]">{activeDecision.action === 'approve' ? 'Jawaban ini menggantikan jawaban dari server yang sekarang dinilai.' : 'Nilai dari jawaban di server tetap dipakai.'}</p>
			{/if}
			{#if reviewUnavailable}<p role="alert">Daftar belum dapat diperbarui. Coba lagi nanti.</p>{/if}
			<Input
				id="decision-reason"
				label="Alasan keputusan"
				placeholder={activeDecision.action === 'approve' ? 'Mis. Wi-Fi ruang terputus saat pengiriman akhir' : 'Mis. Siswa terlambat tanpa kendala teknis'}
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
			disabled={reviewUnavailable || !decisionReason.trim()}
			onclick={() => void submitDecision()}
		>
			{activeDecision?.action === 'approve' ? 'Setujui dan nilai' : 'Tolak jawaban'}
		</Button>
	{/snippet}
</Modal>

<style>
	@media (max-width: 53rem) {
		table, tbody { display: block; }
		thead { position: absolute; clip-path: inset(50%); width: 1px; height: 1px; overflow: hidden; }
		tbody tr { display: grid; padding-block: .75rem; gap: .35rem; }
		tbody td { text-align: left; padding: 0; overflow-wrap: anywhere; }
	}
</style>
