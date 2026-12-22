<script lang="ts">
	import BlueprintDialog from '#lib/components/admin/BlueprintDialog.svelte';
	import LoadIssue from '#lib/components/admin/LoadIssue.svelte';
	import PageWindow from '#lib/components/admin/PageWindow.svelte';
	import { onMount } from 'svelte';
	import { apiRequest, apiUploadWithProgress } from '#lib/api/client.js';
	import { toastState } from '#lib/stores/toast.svelte.js';
	import type { AnswerKeyStatus, ClientKeyExposure, SoalPackage } from '#lib/types/api.js';
	import CheckReport from '#lib/components/teaching/CheckReport.svelte';
	import UploadSteps from '#lib/components/teaching/UploadSteps.svelte';
	import PackageInspection from '#lib/components/teaching/PackageInspection.svelte';
	import Modal from '#lib/components/ui/Modal.svelte';
	import { checkStatus, isPackageCheck, zipIssue, type PackageCheck } from '#lib/utils/packageCheck.js';
	import { ApiError, getErrorMessage } from '#lib/utils/errors.js';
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
	let generalUpload = $state(false);

	let loadError = $state('');
	let packages = $state<SoalPackage[]>([]);
	let displayName = $state('');
	let zipFile = $state<File | null>(null);
	let zipInput = $state<HTMLInputElement>();
	let uploading = $state(false);
	let uploadPercent = $state(0);
	let justUploadedId = $state(0);
	let justUploadedName = $state('');

	let target = $state<SoalPackage | null>(null);
	let inspecting = $state.raw<SoalPackage | null>(null);
	let rejected = $state.raw<{ report: PackageCheck; name: string } | null>(null);
	let toDelete = $state<SoalPackage | null>(null);
	let deleting = $state(false);

	function keyLabel(status?: AnswerKeyStatus): string {
		if (status === 'full') return 'Seluruhnya di server';
		if (status === 'partial') return 'Sebagian dari perangkat peserta';
		return status === 'none' ? 'Dari perangkat peserta' : 'Belum diketahui';
	}

	function keyTone(status?: AnswerKeyStatus): StatusTone {
		if (status === 'full') return 'success';
		if (status === 'partial') return 'warning';
		return 'neutral';
	}

	function exposureLabel(exposure?: ClientKeyExposure): string {
		if (exposure === 'server_only') return 'Kunci khusus server';
		return exposure === 'embedded_in_package' ? 'Tersimpan di paket peserta' : 'Belum diketahui';
	}

	function exposureTone(exposure?: ClientKeyExposure): StatusTone {
		if (exposure === 'server_only') return 'success';
		return 'warning';
	}

	async function loadPackages(quiet = false): Promise<void> {
		loading = !quiet;
		loadError = '';
		try {
			const res = await apiRequest<SoalPackage[]>('/admin/soal-packages');
			packages = Array.isArray(res.data) ? res.data : [];
		} catch (err: unknown) {
			loadError = getErrorMessage(err, 'Gagal memuat daftar paket soal.');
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
		if (!generalUpload || uploading) return;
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
			const uploaded = await apiUploadWithProgress<SoalPackage>('/admin/soal-packages/upload', fd, (p) => {
				uploadPercent = p;
			});
			justUploadedName = uploaded.data.nama || uploadedLabel;
			justUploadedId = uploaded.data.id;
			generalUpload = false;
			displayName = '';
			zipFile = null;
			(e.target as HTMLFormElement).reset();
			await loadPackages();
			inspecting = uploaded.data;
		} catch (err: unknown) {
			if (err instanceof ApiError && err.status === 422 && isPackageCheck(err.data)) {
				rejected = { report: err.data, name: uploadedLabel };
				// Let the repaired ZIP be picked again, also under the same file name.
				zipFile = null;
				if (zipInput) zipInput.value = '';
			} else toastState.error((err instanceof ApiError && zipIssue(err.status, err.message)) || getErrorMessage(err, 'Gagal mengunggah paket soal.'));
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
			if (toDelete.id === justUploadedId) justUploadedName = '';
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
	<div class="flex flex-wrap items-center justify-between gap-3">
		<div>
			<h1 class="t-section text-[var(--text-primary)]">Paket soal</h1>
			<p class="t-sm prose-measure mt-1 text-[var(--text-muted)]">Gunakan berkas ZIP hasil ekspor HTML5 dari iSpring.</p>
		</div>
	</div>
	<section class="grid gap-related" aria-label="Jenis paket yang akan diunggah">
		<h2 class="t-body font-semibold">Unggah paket soal</h2>
		<div class="flex flex-wrap gap-related">
			<LinkButton href="/admin/teaching" variant="secondary"><Icon name="users" size={16} />Paket guru</LinkButton>
			<Button variant="secondary" aria-expanded={generalUpload} disabled={uploading} onclick={() => { generalUpload = !generalUpload; if (!generalUpload) { zipFile = null; displayName = ''; } }}>Paket umum</Button>
		</div>
	</section>

	{#if generalUpload}
	<form
		onsubmit={handleUpload}
		class="flex flex-col gap-4 rounded-xl border border-[var(--border-default)] bg-[var(--bg-surface)] p-5"
	>
		<p class="t-sm text-[var(--text-secondary)]">Paket umum tidak ditautkan ke tugas mengajar atau analisis guru.</p>
		<div class="grid grid-cols-1 gap-4 md:grid-cols-[minmax(0,2fr)_minmax(0,3fr)_auto] md:items-end">
			<div class="min-w-0">
				<Input
					label="Nama paket (opsional)"
					bind:value={displayName}
					placeholder="Contoh: UAS Kimia XII 2026"
				/>
			</div>
			<div class="min-w-0">
				<span class="t-sm mb-1.5 block font-medium text-[var(--text-secondary)]">
					Berkas ZIP
				</span>
				<label
					for="soal-zip"
					class="ui-transition flex h-11 cursor-pointer items-center justify-between gap-3 rounded-lg border border-[var(--border-default)] bg-[var(--bg-canvas)] px-3 hover:border-[var(--accent)]"
				>
					<span class="t-sm truncate text-[var(--text-secondary)]">
						{zipFile ? zipFile.name : 'Belum dipilih'}
					</span>
					<span class="t-sm shrink-0 rounded-md bg-[var(--accent)] px-3 py-1 font-medium text-[var(--accent-fg)]">
						Pilih berkas ZIP
					</span>
					<input
						id="soal-zip"
						bind:this={zipInput}
						type="file"
						accept=".zip,application/zip"
						onchange={onFileChange}
						required
						class="sr-only"
					/>
				</label>
			</div>
			<div>
				<Button type="submit" variant="primary" fullWidth loading={uploading}>
					<Icon name="upload" size={16} />
					<span>Unggah paket umum</span>
				</Button>
			</div>
		</div>

		{#if uploading}
			<UploadSteps percent={uploadPercent} />
		{/if}
	</form>
	{/if}

	{#if justUploadedName}
		<div class="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-[var(--status-success)]/35 bg-[var(--status-success-soft)] px-4 py-3 text-[var(--status-success)]">
			<p class="t-sm">
				Paket <strong>{justUploadedName}</strong> tersimpan.
			</p>
			<LinkButton href={`/admin/exams?package_id=${justUploadedId}`} variant="primary" size="sm">
				<span>Buat ujian dengan paket ini</span>
				<Icon name="arrow-right" size={14} />
			</LinkButton>
		</div>
	{/if}

	<section class="overflow-hidden rounded-xl border border-[var(--border-default)] bg-[var(--bg-surface)]">
		{#if loading}
			<Spinner label="Memuat paket soal..." />
		{:else if loadError}
			<LoadIssue message={loadError} retry={() => void loadPackages()} />
		{:else if packages.length === 0}
			<EmptyState icon="archive" title="Belum ada paket soal" description="Pilih Paket guru atau Paket umum untuk mengunggah soal." />
		{:else}
			<PageWindow items={packages} unit="paket"
				placeholder="Cari nama atau versi paket"
				searchText={(row) => [row.nama, row.ispring_version].join(' ')}>
				{#snippet children(visible)}
					<div class="overflow-x-auto">
						<table aria-label="Daftar paket" class="w-full border-collapse text-left">
							<thead>
								<tr class="border-b border-[var(--border-default)] bg-[var(--bg-subtle)]/50 text-[var(--text-muted)]">
									<th scope="col" class="t-sm px-5 py-2.5 font-medium">Nama paket</th>
									<th scope="col" class="t-sm px-4 py-2.5 font-medium">Pengecekan</th>
									<th scope="col" class="t-sm px-4 py-2.5 font-medium">Versi paket</th>
									<th scope="col" class="t-sm px-4 py-2.5 font-medium">Ukuran</th>
									<th scope="col" class="t-sm px-4 py-2.5 font-medium">Penilaian server</th>
									<th scope="col" class="t-sm px-4 py-2.5 font-medium">Kerahasiaan kunci</th>
									<th scope="col" class="t-sm px-4 py-2.5 font-medium">Diunggah</th>
									<th scope="col" class="t-sm px-5 py-2.5 text-right font-medium">Tindakan</th>
								</tr>
							</thead>
							<tbody class="divide-y divide-[var(--border-default)]">
								{#each visible as pkg (pkg.id)}
									{@const check = checkStatus(pkg)}
									<tr class="ui-transition hover:bg-[var(--bg-subtle)]/45">
										<td data-label="Nama paket" class="t-dense px-5 py-2.5 font-medium text-[var(--text-primary)]">{pkg.nama}</td>
										<td data-label="Pengecekan" class="px-4 py-2.5"><StatusBadge tone={check.tone}>{check.label}</StatusBadge></td>
										<td data-label="Versi paket" class="t-dense tabular px-4 py-2.5 text-[var(--text-secondary)]">{pkg.ispring_version ?? '-'}</td>
										<td data-label="Ukuran" class="t-dense tabular px-4 py-2.5 text-[var(--text-secondary)]">{formatBytes(pkg.total_size)}</td>
										<td data-label="Penilaian server" class="px-4 py-2.5">
											<StatusBadge tone={keyTone(pkg.answer_key_status)}>{keyLabel(pkg.answer_key_status)}</StatusBadge>
										</td>
										<td data-label="Kerahasiaan kunci" class="px-4 py-2.5">
											<StatusBadge tone={exposureTone(pkg.client_key_exposure)}>{exposureLabel(pkg.client_key_exposure)}</StatusBadge>
										</td>
										<td data-label="Diunggah" class="t-dense tabular px-4 py-2.5 text-[var(--text-muted)]">{formatDateTime(pkg.created_at)}</td>
										<td class="px-5 py-2.5 text-right">
											<div class="flex flex-wrap justify-end gap-2">
												<Button variant="secondary" size="sm" onclick={() => (inspecting = pkg)}>Periksa</Button>
												<Button variant="secondary" size="sm" onclick={() => (target = pkg)}>Kisi-kisi</Button>
												<Button variant="ghost" size="sm" onclick={() => (toDelete = pkg)}>
													<span class="text-[var(--status-danger)]">Hapus</span>
												</Button>
											</div>
										</td>
									</tr>
								{/each}
							</tbody>
						</table>
					</div>
				{/snippet}
			</PageWindow>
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

{#if rejected}
	<Modal open title="Hasil pemeriksaan" size="lg" onclose={() => (rejected = null)}>
		<CheckReport report={rejected.report} name={rejected.name} refused />
		{#snippet footer()}
			<Button variant="secondary" size="sm" onclick={() => (rejected = null)}>Tutup</Button>
		{/snippet}
	</Modal>
{/if}

{#if inspecting}
	<PackageInspection path={`/admin/soal-packages/${inspecting.id}`} name={inspecting.nama}
		onchecked={() => void loadPackages(true)} onclose={() => (inspecting = null)} />
{/if}

{#if target}
	<BlueprintDialog packageId={target.id} name={target.nama} onclose={() => (target = null)} />
{/if}
