<script lang="ts">
	import { onMount } from 'svelte';
	import { apiRequest, apiUploadWithProgress } from '#lib/api/client.js';
	import { toastState } from '#lib/stores/toast.svelte.js';
	import type { AnswerKeyStatus, ClientKeyExposure, SoalPackage } from '#lib/types/api.js';
	import { getErrorMessage } from '#lib/utils/errors.js';
	import { formatBytes, formatDateTime } from '#lib/utils/format.js';
	import Button from '#lib/components/ui/Button.svelte';
	import ConfirmDialog from '#lib/components/ui/ConfirmDialog.svelte';
	import EmptyState from '#lib/components/ui/EmptyState.svelte';
	import Icon from '#lib/components/ui/Icon.svelte';
	import Input from '#lib/components/ui/Input.svelte';
	import LinkButton from '#lib/components/ui/LinkButton.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';
	import StatusBadge, { type StatusTone } from '#lib/components/ui/StatusBadge.svelte';

	let loading = $state(true);
	let packages = $state<SoalPackage[]>([]);
	let displayName = $state('');
	let zipFile = $state<File | null>(null);
	let uploading = $state(false);
	let uploadPercent = $state(0);
	let justUploadedName = $state('');

	let toDelete = $state<SoalPackage | null>(null);
	let deleting = $state(false);

	function keyLabel(status?: AnswerKeyStatus): string {
		if (status === 'full') return 'Nilai server penuh';
		if (status === 'partial') return 'Sebagian dari klien';
		return 'Dilaporkan klien';
	}

	function keyTone(status?: AnswerKeyStatus): StatusTone {
		if (status === 'full') return 'success';
		if (status === 'partial') return 'warning';
		return 'neutral';
	}

	function exposureLabel(exposure?: ClientKeyExposure): string {
		if (exposure === 'server_only') return 'Kunci khusus server';
		return 'Kunci di paket klien (legacy)';
	}

	function exposureTone(exposure?: ClientKeyExposure): StatusTone {
		if (exposure === 'server_only') return 'success';
		return 'warning';
	}

	async function loadPackages(): Promise<void> {
		loading = true;
		try {
			const res = await apiRequest<SoalPackage[]>('/admin/soal-packages');
			packages = Array.isArray(res.data) ? res.data : [];
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Gagal memuat daftar paket soal.'));
		} finally {
			loading = false;
		}
	}

	function onFileChange(e: Event): void {
		const input = e.currentTarget as HTMLInputElement;
		zipFile = input.files?.[0] ?? null;
	}

	async function handleUpload(e: SubmitEvent): Promise<void> {
		e.preventDefault();
		if (!zipFile) {
			toastState.error('Pilih berkas ZIP paket soal terlebih dahulu.');
			return;
		}
		uploading = true;
		uploadPercent = 0;
		const uploadedLabel = displayName.trim() || zipFile.name;
		try {
			const fd = new FormData();
			fd.append('file', zipFile);
			if (displayName.trim()) {
				fd.append('nama', displayName.trim());
			}
			await apiUploadWithProgress<SoalPackage>('/admin/soal-packages/upload', fd, (p) => {
				uploadPercent = p;
			});
			toastState.success('Paket soal berhasil diunggah dan diekstrak.');
			justUploadedName = uploadedLabel;
			displayName = '';
			zipFile = null;
			await loadPackages();
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Gagal mengunggah paket soal.'));
		} finally {
			uploading = false;
			uploadPercent = 0;
		}
	}

	async function confirmDelete(): Promise<void> {
		if (!toDelete) return;
		deleting = true;
		try {
			await apiRequest(`/admin/soal-packages/${toDelete.id}`, { method: 'DELETE' });
			toastState.success(`Paket ${toDelete.nama} berhasil dihapus.`);
			toDelete = null;
			await loadPackages();
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Gagal menghapus paket soal (pastikan tidak sedang dipakai ujian).'));
		} finally {
			deleting = false;
		}
	}

	onMount(() => {
		void loadPackages();
	});
</script>

<svelte:head>
	<title>Paket Soal | Aether CBT</title>
</svelte:head>

<div class="flex flex-col gap-6">
	<div>
		<h1 class="t-section text-[var(--text-primary)]">Paket soal</h1>
		<p class="t-sm prose-measure mt-1 text-[var(--text-muted)]">
			Unggah berkas ZIP hasil terbit HTML5 untuk dipasang pada definisi ujian.
		</p>
	</div>

	<form
		onsubmit={handleUpload}
		class="flex flex-col gap-4 rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface)] p-5 shadow-[var(--shadow-card)]"
	>
		<div class="grid grid-cols-1 gap-4 md:grid-cols-12 md:items-end">
			<div class="md:col-span-4">
				<Input
					label="Nama tampilan paket (opsional)"
					bind:value={displayName}
					placeholder="Contoh: UAS Kimia XII 2026"
				/>
			</div>
			<div class="md:col-span-6">
				<span class="t-sm mb-1.5 block font-medium text-[var(--text-secondary)]">
					Berkas paket ZIP (.zip)
				</span>
				<label
					for="soal-zip"
					class="ui-transition flex h-10 cursor-pointer items-center justify-between gap-3 rounded-lg border border-[var(--border-default)] bg-[var(--bg-canvas)] px-3 hover:border-[var(--accent)]"
				>
					<span class="t-sm truncate text-[var(--text-secondary)]">
						{zipFile ? zipFile.name : 'Belum ada berkas ZIP dipilih'}
					</span>
					<span class="t-sm shrink-0 rounded-md bg-[var(--accent)] px-3 py-1 font-medium text-[var(--accent-fg)]">
						Pilih berkas ZIP
					</span>
					<input
						id="soal-zip"
						type="file"
						accept=".zip,application/zip"
						onchange={onFileChange}
						required
						class="sr-only"
					/>
				</label>
			</div>
			<div class="md:col-span-2">
				<Button type="submit" variant="primary" fullWidth loading={uploading}>
					<Icon name="upload" size={16} />
					<span>Unggah</span>
				</Button>
			</div>
		</div>

		{#if uploading}
			<div class="flex items-center gap-3">
				<div class="h-2 flex-1 overflow-hidden rounded-full bg-[var(--bg-subtle)]">
					<div
						class="ui-transition h-full bg-[var(--accent)]"
						style="width: {uploadPercent}%"
					></div>
				</div>
				<span class="t-sm tabular text-[var(--text-muted)]">{uploadPercent}%</span>
			</div>
		{/if}
	</form>

	{#if justUploadedName}
		<div class="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-[var(--status-success)]/35 bg-[var(--status-success-soft)] px-4 py-3 text-[var(--status-success)]">
			<p class="t-sm">
				Paket <strong>{justUploadedName}</strong> siap digunakan. Langkah berikutnya: tempelkan paket ini ke definisi ujian.
			</p>
			<LinkButton href="/admin/exams" variant="primary" size="sm">
				<span>Tempelkan ke definisi ujian</span>
				<Icon name="arrow-right" size={14} />
			</LinkButton>
		</div>
	{/if}

	<section class="overflow-hidden rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface)] shadow-[var(--shadow-card)]">
		{#if loading}
			<Spinner label="Memuat paket soal..." />
		{:else if packages.length === 0}
			<EmptyState icon="archive" title="Belum ada paket soal" description="Unggah berkas ZIP paket soal pertama di atas." />
		{:else}
			<div class="overflow-x-auto">
				<table class="w-full border-collapse text-left">
					<thead>
						<tr class="border-b border-[var(--border-default)] bg-[var(--bg-subtle)]/50 text-[var(--text-muted)]">
							<th class="t-sm px-5 py-2.5 font-medium">Nama paket</th>
							<th class="t-sm px-4 py-2.5 font-medium">Versi paket</th>
							<th class="t-sm px-4 py-2.5 font-medium">Ukuran</th>
							<th class="t-sm px-4 py-2.5 font-medium">Penilaian server</th>
							<th class="t-sm px-4 py-2.5 font-medium">Kerahasiaan kunci</th>
							<th class="t-sm px-4 py-2.5 font-medium">Diunggah</th>
							<th class="t-sm px-5 py-2.5 text-right font-medium">Tindakan</th>
						</tr>
					</thead>
					<tbody class="divide-y divide-[var(--border-default)]">
						{#each packages as pkg (pkg.id)}
							<tr class="ui-transition hover:bg-[var(--bg-subtle)]/45">
								<td class="t-dense px-5 py-2.5 font-medium text-[var(--text-primary)]">{pkg.nama}</td>
								<td class="t-dense tabular px-4 py-2.5 text-[var(--text-secondary)]">{pkg.ispring_version ?? '-'}</td>
								<td class="t-dense tabular px-4 py-2.5 text-[var(--text-secondary)]">{formatBytes(pkg.total_size)}</td>
								<td class="px-4 py-2.5">
									<StatusBadge tone={keyTone(pkg.answer_key_status)}>{keyLabel(pkg.answer_key_status)}</StatusBadge>
								</td>
								<td class="px-4 py-2.5">
									<StatusBadge tone={exposureTone(pkg.client_key_exposure)}>{exposureLabel(pkg.client_key_exposure)}</StatusBadge>
								</td>
								<td class="t-dense tabular px-4 py-2.5 text-[var(--text-muted)]">{formatDateTime(pkg.created_at)}</td>
								<td class="px-5 py-2.5 text-right">
									<Button variant="ghost" size="sm" onclick={() => (toDelete = pkg)}>
										<span class="text-[var(--status-danger)]">Hapus</span>
									</Button>
								</td>
							</tr>
						{/each}
					</tbody>
				</table>
			</div>
		{/if}
	</section>
</div>

<ConfirmDialog
	open={toDelete !== null}
	title="Hapus paket soal?"
	message={`Paket ${toDelete?.nama ?? ''} dan seluruh berkas HTML5 di server akan dihapus permanen.`}
	confirmLabel="Hapus paket"
	loading={deleting}
	onconfirm={confirmDelete}
	oncancel={() => (toDelete = null)}
/>
