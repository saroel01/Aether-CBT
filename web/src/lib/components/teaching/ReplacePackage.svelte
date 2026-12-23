<script module lang="ts">
	interface Change {
		status: 'same' | 'changed' | 'new' | 'removed';
		question_id?: string; bank_position?: number; old_question_id?: string; old_bank_position?: number; question_text: string;
	}
	interface Replacement {
		id: number; nama: string; check_warnings: number;
		summary: { same: number; changed: number; new: number; removed: number; carried: number; suggested: number; exams: number };
		questions: Change[];
	}
</script>

<script lang="ts">
	import { onMount } from 'svelte';
	import { apiRequest, apiUploadWithProgress } from '#lib/api/client.js';
	import PageWindow from '#lib/components/admin/PageWindow.svelte';
	import Button from '#lib/components/ui/Button.svelte';
	import Modal from '#lib/components/ui/Modal.svelte';
	import StatusBadge from '#lib/components/ui/StatusBadge.svelte';
	import { ApiError, getErrorMessage } from '#lib/utils/errors.js';
	import { isPackageCheck, zipIssue, type PackageCheck } from '#lib/utils/packageCheck.js';
	import CheckReport from './CheckReport.svelte';
	import UploadSteps from './UploadSteps.svelte';

	const { path, name, onclose }: { path: string; name: string; onclose: (current?: { id: number; suggested: number }) => void } = $props();
	const labels = {
		same: { text: 'Tetap', tone: 'neutral' }, changed: { text: 'Berubah', tone: 'warning' },
		new: { text: 'Baru', tone: 'success' }, removed: { text: 'Dihapus', tone: 'danger' }
	} as const;
	const order = ['same', 'changed', 'new', 'removed'] as const;
	let zip = $state<File>();
	let busy = $state<'' | 'upload' | 'save'>('');
	let percent = $state(0);
	let issue = $state('');
	let rejected = $state.raw<PackageCheck>();
	let result = $state.raw<Replacement>();
	let controller: AbortController | undefined;
	const invalid = $derived(zip && (!/\.zip$/i.test(zip.name) || !zip.size) ? 'Pilih berkas ZIP dari iSpring yang tidak kosong.' : '');
	const edits = $derived(result?.questions.filter(q => q.status !== 'same') ?? []);

	async function upload(e: SubmitEvent) {
		e.preventDefault();
		if (!zip || invalid || busy) return;
		busy = 'upload';
		percent = 0;
		issue = '';
		controller = new AbortController();
		const body = new FormData();
		body.set('file', zip);
		try {
			const { data } = await apiUploadWithProgress<Replacement>(path + '/replace', body, p => percent = p, { signal: controller.signal, idleMs: 120_000 });
			result = data;
		} catch (e) {
			if (e instanceof ApiError && e.status === 422 && isPackageCheck(e.data)) {
				rejected = e.data;
				zip = undefined;
			} else issue = (e instanceof ApiError && zipIssue(e.status, e.message)) || getErrorMessage(e);
		} finally { busy = ''; controller = undefined; }
	}

	async function confirm() {
		if (!result) return;
		busy = 'save';
		issue = '';
		try {
			const { data } = await apiRequest<{ id: number }>(path + '/replace/' + result.id + '/confirm', { method: 'POST', timeoutMs: 60_000 });
			const suggested = result.summary.suggested;
			result = undefined;
			onclose({ id: data.id, suggested });
		} catch (e) { issue = getErrorMessage(e); }
		finally { busy = ''; }
	}

	function discard() {
		if (!result) return;
		// The server also clears an upload that nobody confirms.
		void apiRequest(path + '/replace/' + result.id, { method: 'DELETE' }).catch(() => undefined);
		result = undefined;
	}

	function cancel() {
		discard();
		onclose();
	}
	onMount(() => () => controller?.abort());
</script>

{#if rejected}
	<Modal open title="Hasil pemeriksaan" size="lg" onclose={cancel}>
		<CheckReport report={rejected} {name} refused />
		{#snippet footer()}
			<Button variant="secondary" onclick={cancel}>Tutup</Button>
			<Button onclick={() => rejected = undefined}>Unggah hasil perbaikan</Button>
		{/snippet}
	</Modal>
{:else if result}
	{@const s = result.summary}
	<Modal open title="Periksa perubahan" size="lg" onclose={cancel} closeOnBackdrop={!busy}>
		<div class="grid min-w-0 gap-field [overflow-wrap:anywhere]">
			<p class="t-body font-semibold">{name}</p>
			<dl class="counts">
				{#each order as key (key)}
					<div><dt class="t-sm text-[var(--text-secondary)]">{labels[key].text}</dt><dd class="tabular">{s[key]}</dd></div>
				{/each}
			</dl>
			<ul class="t-body grid list-disc gap-label pl-5">
				{#if s.exams}<li>{s.exams} ujian yang memakai soal ini langsung memakai soal baru.</li>{/if}
				{#if s.carried}<li>Kisi-kisi {s.carried} soal ikut pindah.</li>{/if}
				{#if s.suggested}<li>Kisi-kisi {s.suggested} soal perlu Anda tinjau karena soalnya berubah.</li>{/if}
				{#if s.new}<li>{s.new} soal baru belum punya kisi-kisi.</li>{/if}
				{#if !edits.length}<li>Isi soal sama persis dengan yang lama.</li>{/if}
			</ul>
			{#if edits.length}
				<div class="overflow-hidden rounded-xl border border-[var(--border-default)]">
					<PageWindow items={edits} unit="perubahan" size={6}>
						{#snippet children(visible)}
							<ul class="divide-y divide-[var(--border-default)]">
								{#each visible as q (q.status + (q.question_id || q.old_question_id))}
									<li class="grid gap-label p-3">
										<p class="t-sm flex flex-wrap items-center gap-2">
											<StatusBadge tone={labels[q.status].tone}>{labels[q.status].text}</StatusBadge>
											<span class="text-[var(--text-secondary)]">Soal {q.bank_position || q.old_bank_position}{q.old_bank_position && q.bank_position && q.old_bank_position !== q.bank_position ? ', sebelumnya nomor ' + q.old_bank_position : ''}</span>
										</p>
										<p class="t-sm">{q.question_text || 'Soal tanpa teks'}</p>
									</li>
								{/each}
							</ul>
						{/snippet}
					</PageWindow>
				</div>
			{/if}
			{#if issue}<p role="alert" class="t-sm text-[var(--status-danger)]">{issue}</p>{/if}
		</div>
		{#snippet footer()}
			<Button variant="secondary" disabled={!!busy} onclick={cancel}>Batal</Button>
			<Button loading={busy === 'save'} onclick={confirm}>Ganti soal</Button>
		{/snippet}
	</Modal>
{:else}
	<Modal open title="Ganti soal" onclose={cancel} closeOnBackdrop={!busy}>
		<form onsubmit={upload} class="grid min-w-0 gap-field">
			<p class="t-body font-semibold">{name}</p>
			<label class="file t-sm font-medium text-[var(--text-secondary)]">Soal pengganti (.zip)
				<span class="pick"><span>Pilih ZIP</span><span>{zip?.name || 'Belum dipilih'}</span></span>
				<input class="sr-only" type="file" accept=".zip" required disabled={!!busy} onchange={e => { zip = e.currentTarget.files?.[0]; issue = ''; }} />
			</label>
			<p class="t-sm text-[var(--text-secondary)]">Anda akan melihat perubahannya dulu. Soal lama tetap dipakai sampai Anda menyetujui.</p>
			{#if invalid || issue}<p role="alert" class="t-sm text-[var(--status-danger)]">{invalid || issue}</p>{/if}
			{#if busy}<UploadSteps {percent} />{/if}
			<div class="flex flex-wrap justify-end gap-related">
				<Button variant="secondary" onclick={() => busy ? controller?.abort() : cancel()}>{busy ? 'Batalkan unggahan' : 'Batal'}</Button>
				<Button type="submit" loading={!!busy} disabled={!zip || !!invalid}>Unggah dan bandingkan</Button>
			</div>
		</form>
	</Modal>
{/if}

<style>
	.counts { display: grid; grid-template-columns: repeat(4, minmax(0,1fr)); gap: var(--spacing-related); }
	.counts div { border-radius: .75rem; background: var(--bg-subtle); padding: var(--spacing-compact); }
	.counts dd { font-size: 1.5rem; font-weight: 600; line-height: 1.3; }
	.file { display: grid; gap: var(--spacing-label); }
	.pick { display: grid; grid-template-columns: auto minmax(0,1fr); align-items: center; overflow: hidden; border: 1px solid var(--border-control); border-radius: .75rem; font-weight: 400; cursor: pointer; }
	.pick span:first-child { padding: var(--spacing-compact); background: var(--bg-subtle); color: var(--accent); font-weight: 600; }
	.pick span:last-child { padding: var(--spacing-related) var(--spacing-compact); overflow-wrap: anywhere; }
	.file:has(:focus-visible) .pick { outline: 2px solid var(--accent); }
	@media (max-width: 30rem) { .counts { grid-template-columns: 1fr 1fr; } }
</style>
