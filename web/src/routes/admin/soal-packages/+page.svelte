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
	import PageHead from '#lib/components/ui/PageHead.svelte';
	import RowMenu from '#lib/components/ui/RowMenu.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';
	import StatusBadge from '#lib/components/ui/StatusBadge.svelte';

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
		if (status === 'full') return 'Otomatis';
		if (status === 'partial') return 'Sebagian otomatis';
		return status === 'none' ? 'Dari perangkat siswa' : 'Belum diketahui';
	}

	function exposureLabel(exposure?: ClientKeyExposure): string {
		if (exposure === 'server_only') return 'Hanya di sekolah';
		return exposure === 'embedded_in_package' ? 'Ikut di berkas soal' : 'Belum diketahui';
	}

	async function loadPackages(quiet = false): Promise<void> {
		loading = !quiet;
		loadError = '';
		try {
			const res = await apiRequest<SoalPackage[]>('/admin/soal-packages');
			packages = Array.isArray(res.data) ? res.data : [];
		} catch (err: unknown) {
			loadError = getErrorMessage(err, 'Gagal memuat daftar soal.');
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
			toastState.error('Pilih berkas ZIP soal terlebih dahulu.');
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
			} else toastState.error((err instanceof ApiError && zipIssue(err.status, err.message)) || getErrorMessage(err, 'Gagal mengunggah soal.'));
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
			toastState.success(`Soal ${toDelete.nama} berhasil dihapus.`);
			if (toDelete.id === justUploadedId) justUploadedName = '';
			toDelete = null;
			await loadPackages();
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Gagal menghapus soal (pastikan tidak sedang dipakai ujian).'));
		} finally {
			deleting = false;
		}
	}

	onMount(() => {
		void loadPackages();
	});
</script>

<svelte:head>
	<title>Soal | Aether CBT</title>
</svelte:head>

<div class="flex flex-col gap-6">
	<PageHead title="Soal">
		<Button variant="secondary" aria-expanded={generalUpload} disabled={uploading} onclick={() => { generalUpload = !generalUpload; if (!generalUpload) { zipFile = null; displayName = ''; } }}>Unggah soal umum</Button>
		<LinkButton href="/admin/teaching"><Icon name="upload" size={16} /> Unggah untuk guru</LinkButton>
	</PageHead>

	{#if generalUpload}
	<form
		onsubmit={handleUpload}
		class="flex flex-col gap-4 card p-5"
	>
		<p class="t-sm text-[var(--text-secondary)]">Soal umum tidak ditautkan ke tugas mengajar atau analisis guru.</p>
		<div class="grid grid-cols-1 gap-4 md:grid-cols-[minmax(0,2fr)_minmax(0,3fr)_auto] md:items-end">
			<div class="min-w-0">
				<Input
					label="Nama soal (opsional)"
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
					<span>Unggah soal umum</span>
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
				Soal <strong>{justUploadedName}</strong> tersimpan.
			</p>
			<LinkButton href={`/admin/exams?package_id=${justUploadedId}`} variant="primary" size="sm">
				<span>Buat ujian dengan soal ini</span>
				<Icon name="arrow-right" size={14} />
			</LinkButton>
		</div>
	{/if}

	<section class="card overflow-hidden">
		{#if loading}
			<Spinner label="Memuat soal…" />
		{:else if loadError}
			<LoadIssue message={loadError} retry={() => void loadPackages()} />
		{:else if packages.length === 0}
			<EmptyState icon="question" title="Belum ada soal" />
		{:else}
			<PageWindow items={packages} unit="berkas soal" placeholder="Cari soal"
				searchText={(row) => [row.nama, row.ispring_version].join(' ')}>
				{#snippet children(visible)}
						<table aria-label="Daftar soal" class="w-full border-collapse text-left">
							<thead><tr class="border-b border-[var(--border-default)]">
								<th scope="col" class="py-2.5">Soal</th>
								<th scope="col" class="py-2.5">Pengecekan</th>
								<th scope="col" class="py-2.5">Penilaian</th>
								<th scope="col" class="py-2.5">Kunci jawaban</th>
								<th scope="col" class="w-14 py-2.5"><span class="sr-only">Tindakan</span></th>
							</tr></thead>
							<tbody class="divide-y divide-[var(--border-default)]">
								{#each visible as pkg (pkg.id)}
									{@const check = checkStatus(pkg)}
									<tr class="ui-transition hover:bg-[var(--bg-canvas)]">
										<td class="py-3">
											<p class="t-body font-medium">{pkg.nama}</p>
											<p class="t-sm tabular font-normal text-[var(--text-muted)]">{formatDateTime(pkg.created_at)}, {formatBytes(pkg.total_size)}</p>
										</td>
										<td data-label="Pengecekan" class="py-3"><StatusBadge tone={check.tone}>{check.label}</StatusBadge></td>
										<td data-label="Penilaian" class="t-sm py-3 text-[var(--text-secondary)]">{keyLabel(pkg.answer_key_status)}</td>
										<td data-label="Kunci jawaban" class="t-sm py-3 text-[var(--text-secondary)]">{exposureLabel(pkg.client_key_exposure)}</td>
										<td class="row-menu py-2 text-right">
											<RowMenu label={pkg.nama} actions={[
												{ label: 'Periksa soal', icon: 'inspect', onselect: () => (inspecting = pkg) },
												{ label: 'Kisi-kisi', icon: 'blueprint', onselect: () => (target = pkg) },
												{ label: 'Hapus', icon: 'trash', danger: true, onselect: () => (toDelete = pkg) }
											]} />
										</td>
									</tr>
								{/each}
							</tbody>
						</table>
				{/snippet}
			</PageWindow>
		{/if}
	</section>
</div>

<ConfirmDialog
	open={toDelete !== null}
	title="Hapus soal?"
	message={`Soal ${toDelete?.nama ?? ''} akan dihapus permanen.`}
	confirmLabel="Hapus soal"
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
