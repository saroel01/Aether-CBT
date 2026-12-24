<script lang="ts">
	import Button from '../lib/components/Button.svelte';
	import ConfirmDialog from '../lib/components/ConfirmDialog.svelte';
	import Icon from '../lib/components/Icon.svelte';
	import PageHead from '../lib/components/PageHead.svelte';
	import StatusBadge from '../lib/components/StatusBadge.svelte';
	import Input from '../lib/components/Input.svelte';
	import Switch from '../lib/components/Switch.svelte';
	import { desktopApi } from '../lib/bridge';
	import { toastState } from '../lib/stores/toast.svelte';
	import type {
		SafetyStatus,
		AdminStatus,
		ServerStatus,
		ArchiveBackupResult,
		ArchiveRestoreResult,
		DoctorCheck,
		PublicConfig
	} from '../lib/types';
	import { formatBytes, getErrorMessage } from '../lib/utils/format';

	interface Props {
		safety: SafetyStatus | null;
		doctorChecks: DoctorCheck[];
		adminStatus: AdminStatus | null;
		status: ServerStatus;
		config: PublicConfig;
		onConfig: (next: PublicConfig) => void;
		onRefreshMaintenance: () => Promise<void>;
	}

	let { safety, doctorChecks, adminStatus, status, config, onConfig, onRefreshMaintenance }: Props = $props();

	let checkingDoctor = $state(false);

	// Admin creation/reset form
	let adminUsername = $state('admin');
	let adminFullName = $state('Administrator Sekolah');
	let adminPassword = $state('');
	let adminPasswordConfirm = $state('');
	let adminForce = $state(false);
	let adminBusy = $state(false);

	// Backup & Restore state
	let backupBusy = $state(false);
	let restoreBusy = $state(false);
	let copyBusy = $state(false);
	const copyText = {
		'': '', ok: 'Cadangan terbaru sudah disalin.', waiting: 'Cadangan berikutnya akan disalin ke sini.',
		missing: 'Folder ini tidak ditemukan. Pasang lagi flashdisknya, lalu cadangan disalin sendiri.',
		failed: 'Cadangan terbaru belum bisa disalin. Periksa sisa ruang di folder ini.'
	};
	let confirmRestoreOpen = $state(false);
	let lastBackup = $state<ArchiveBackupResult | null>(null);
	let lastRestore = $state<ArchiveRestoreResult | null>(null);

	let confirmAccount = $state(false);
	const maintenanceBusy = $derived(backupBusy || restoreBusy || adminBusy);
	const problems = $derived(doctorChecks.filter(it => !it.ok || it.severity === 'warn' || it.severity === 'error').length);
	async function refresh() {
		try { await onRefreshMaintenance(); }
		catch (error) { toastState.error(getErrorMessage(error, 'Status pemeliharaan belum dapat diperbarui.')); }
	}

	async function handleRecheck(): Promise<void> {
		checkingDoctor = true;
		try {
			await onRefreshMaintenance();
			toastState.success('Pemeriksaan sistem selesai.');
		} catch (error) {
			toastState.error(getErrorMessage(error, 'Pemeriksaan gagal.'));
		} finally {
			checkingDoctor = false;
		}
	}

	async function handleSaveAdmin(e: SubmitEvent): Promise<void> {
		e.preventDefault();
		if (adminPassword.length < 8) {
			toastState.error('Kata sandi admin minimal 8 karakter.');
			return;
		}
		if (adminPassword !== adminPasswordConfirm) {
			toastState.error('Konfirmasi kata sandi tidak cocok.');
			return;
		}
		if (adminForce) {
			confirmAccount = true;
			return;
		}
		await saveAccount();
	}

	async function saveAccount() {
		confirmAccount = false;
		adminBusy = true;
		try {
			const res = await desktopApi.saveAdminAccount({
				username: adminUsername.trim(),
				password: adminPassword,
				fullName: adminFullName.trim(),
				role: '',
				tenantId: 1,
				force: adminForce
			});
			adminPassword = '';
			adminPasswordConfirm = '';
			adminForce = false;
			toastState.success(
				res.updated
					? `Akun ${res.username} berhasil diperbarui.`
					: `Akun admin ${res.username} berhasil dibuat.`
			);
			await refresh();
		} catch (err) {
			toastState.error(getErrorMessage(err, 'Gagal menyimpan akun admin.'));
		} finally {
			adminBusy = false;
		}
	}

	function backupTime(value: string): string {
		return new Intl.DateTimeFormat('id-ID', { weekday: 'long', day: 'numeric', month: 'long', hour: '2-digit', minute: '2-digit' }).format(new Date(value));
	}

	const isGood = (check: DoctorCheck) => check.ok && check.severity !== 'warn' && check.severity !== 'error';

	async function handleBackup(): Promise<void> {
		backupBusy = true;
		try {
			const res = await desktopApi.backupArchiveDialog();
			if (res) {
				lastBackup = res;
				toastState.success(`Cadangan dibuat (${formatBytes(res.sizeBytes)}).`);
			}
		} catch (err) {
			toastState.error(getErrorMessage(err, 'Cadangan belum dibuat.'));
		} finally {
			backupBusy = false;
		}
	}

	async function chooseCopyDir(): Promise<void> {
		copyBusy = true;
		try {
			const dir = await desktopApi.pickDirectory('Pilih flashdisk atau folder lain', config.backupCopyDir);
			if (dir) await setCopyDir(dir, 'Cadangan akan disalin ke folder itu.');
		} catch (err) {
			toastState.error(getErrorMessage(err, 'Folder belum dipilih.'));
		} finally {
			copyBusy = false;
		}
	}

	async function setCopyDir(dir: string, done: string): Promise<void> {
		try {
			onConfig(await desktopApi.setBackupCopyDir(dir));
			toastState.success(done);
			await refresh();
		} catch (err) {
			toastState.error(getErrorMessage(err, 'Folder belum diganti.'));
		}
	}

	async function executeRestore(): Promise<void> {
		confirmRestoreOpen = false;
		restoreBusy = true;
		try {
			const res = await desktopApi.restoreArchiveDialog();
			if (res) {
				lastRestore = res;
				toastState.success('Data sudah dipulihkan.');
				await refresh();
			}
		} catch (err) {
			toastState.error(getErrorMessage(err, 'Data belum dipulihkan.'));
		} finally {
			restoreBusy = false;
		}
	}
</script>

{#snippet result(check: DoctorCheck)}
	<div class="flex items-start gap-3 border-t border-[var(--border-default)] px-5 py-3">
		<Icon name={isGood(check) ? 'check-circle' : check.ok && check.severity === 'warn' ? 'alert' : 'x-circle'} size={18}
			class="mt-0.5 shrink-0 {isGood(check) ? 'text-[var(--status-success)]' : check.ok && check.severity === 'warn' ? 'text-[var(--status-warning)]' : 'text-[var(--status-danger)]'}" />
		<div class="min-w-0"><p class="font-medium">{check.name}</p><p class="t-sm break-all text-[var(--text-secondary)]">{check.detail}</p></div>
	</div>
{/snippet}

<div class="flex flex-col gap-5">
	<PageHead title="Data dan akun" />

	<div class="grid grid-cols-1 items-start gap-5 lg:grid-cols-12">
		<!-- Admin Account Setup / Reset -->
		<section
			class="card p-5 lg:col-span-7"
		>
			<h2 class="card-title">Akun admin</h2>
			<p class="mt-1 t-sm text-[var(--text-secondary)]">
				{#if adminStatus?.hasAdmin}
					Akun yang ada: <strong class="text-[var(--text-primary)]">{adminStatus.usernames.join(', ')}</strong>.
				{:else}
					{adminStatus ? 'Buat akun admin pertama.' : 'Daftar akun belum dapat dibaca.'}
				{/if}
			</p>

			<form class="mt-5 grid grid-cols-1 gap-4 sm:grid-cols-2" onsubmit={handleSaveAdmin}>
				<Input label="Nama pengguna" oninput={() => (adminForce = false)} bind:value={adminUsername} placeholder="admin" required />
				<Input
					label="Nama lengkap"
					bind:value={adminFullName}
					placeholder="Administrator Sekolah"
				/>
				<Input
					label="Kata sandi baru"
					type="password"
					bind:value={adminPassword}
					placeholder="Minimal 8 karakter"
					required
				/>
				<Input
					label="Ulangi kata sandi"
					type="password"
					bind:value={adminPasswordConfirm}
					
					required
				/>
				<div class="sm:col-span-2">
					<Switch
						checked={adminForce}
						label="Ganti kata sandi akun yang sudah ada"
						description="Nama lengkapnya ikut diganti."
						onchange={(next) => (adminForce = next)}
					/>
				</div>
				<div class="flex justify-end pt-2 sm:col-span-2">
					<Button type="submit" variant={adminStatus?.hasAdmin ? 'secondary' : 'primary'} disabled={maintenanceBusy} loading={adminBusy}>
						<Icon name="key" size={16} />
						<span>{adminForce ? 'Simpan akun' : 'Buat akun'}</span>
					</Button>
				</div>
			</form>
		</section>

		<!-- Backup & Restore .tar.gz -->
		<section
			class="card flex flex-col gap-5 p-5 lg:col-span-5"
		>
			<div>
				<h2 class="card-title">Cadangan data</h2>
				<p class="mt-1 t-sm text-[var(--text-secondary)]">
					Berisi semua data ujian dan soal. Simpan salinannya di luar komputer ini.
				</p>

				<div class="mt-5 flex flex-col gap-3">
					<Button variant={adminStatus?.hasAdmin ? 'primary' : 'secondary'} fullWidth disabled={maintenanceBusy} loading={backupBusy} onclick={handleBackup}>
						<Icon name="download" size={16} />
						<span>Buat cadangan</span>
					</Button>
					<Button
						variant="secondary"
						fullWidth
						disabled={maintenanceBusy} loading={restoreBusy}
						onclick={() => (confirmRestoreOpen = true)}
					>
						<Icon name="upload" size={16} />
						<span>Pulihkan dari cadangan</span>
					</Button>
				</div>

				<p class="mt-4 t-sm {safety?.autoBackupFailed ? 'text-[var(--status-danger)]' : 'text-[var(--text-secondary)]'}">
					{#if safety?.autoBackupFailed}Cadangan otomatis gagal dibuat. Periksa ruang disk, lalu buat cadangan sendiri.
					{:else if safety?.lastAutoBackup}Cadangan otomatis terakhir {backupTime(safety.lastAutoBackup)}.
					{:else}Cadangan otomatis dibuat setelah data berubah dan tidak ada perangkat lain yang terhubung.{/if}
				</p>
				{#if safety?.lastAutoBackup}<p class="mt-1 t-dense break-all text-[var(--text-muted)]">{safety.autoBackupDir}</p>{/if}

				<div class="mt-5 border-t border-[var(--border-default)] pt-4">
					<h3 class="font-medium">Salinan di luar komputer</h3>
					{#if config.backupCopyDir}
						<p class="mt-1 t-dense break-all text-[var(--text-muted)]">{config.backupCopyDir}</p>
						<p class="mt-1 t-sm {['missing', 'failed'].includes(safety?.backupCopyState ?? '') ? 'text-[var(--status-warning)]' : 'text-[var(--text-secondary)]'}">{copyText[safety?.backupCopyState ?? '']}</p>
					{:else}
						<p class="mt-1 t-sm text-[var(--text-secondary)]">Cadangan otomatis bisa ikut disalin ke flashdisk, supaya data tetap ada kalau komputer ini rusak.</p>
					{/if}
					<div class="mt-3 flex flex-wrap gap-2">
						<Button variant="secondary" size="sm" loading={copyBusy} onclick={chooseCopyDir}><Icon name="folder" size={15} />{config.backupCopyDir ? 'Ganti folder' : 'Pilih folder'}</Button>
						{#if config.backupCopyDir}<Button variant="secondary" size="sm" disabled={copyBusy} onclick={() => setCopyDir('', 'Cadangan tidak lagi disalin.')}>Berhenti menyalin</Button>{/if}
					</div>
				</div>

				{#if lastBackup}
					<div class="mt-4 note-box">
						<div class="t-sm font-semibold text-[var(--status-success)]">Cadangan terakhir</div>
						<p class="mt-1 t-dense break-all text-[var(--text-primary)]">{lastBackup.archivePath}</p>
						<p class="mt-1 t-dense tabular text-[var(--text-muted)]">
							{formatBytes(lastBackup.sizeBytes)}, {lastBackup.soalFileCount} berkas soal
						</p>
					</div>
				{/if}

				{#if lastRestore}
					<div class="mt-4 note-box">
						<div class="t-sm font-semibold text-[var(--status-success)]">Pemulihan terakhir</div>
						<p class="mt-1 t-dense break-all text-[var(--text-primary)]">
							Sumber: {lastRestore.restoredFrom}
						</p>
						{#if lastRestore.safetyBackup}
							<p class="mt-1 t-dense break-all text-[var(--text-muted)]">
								Salinan data sebelumnya: {lastRestore.safetyBackup}
							</p>
						{/if}
					</div>
				{/if}
			</div>
		</section>
	</div>

	<section class="card overflow-hidden">
		<div class="flex flex-wrap items-center justify-between gap-3 px-5 py-4">
			<div class="flex flex-wrap items-center gap-3">
				<h2 class="card-title">Pemeriksaan sistem</h2>
				{#if doctorChecks.length}<StatusBadge tone={problems ? 'warning' : 'success'}>{problems ? problems + ' perlu ditinjau' : 'Semua baik'}</StatusBadge>{/if}
			</div>
			<Button variant="secondary" size="sm" loading={checkingDoctor} onclick={handleRecheck}>Periksa lagi</Button>
		</div>
		{#each doctorChecks.filter((check) => !isGood(check)) as check (check.name)}{@render result(check)}{/each}
		{#if doctorChecks.some(isGood)}
			<details class="border-t border-[var(--border-default)]">
				<summary class="text-link px-5 py-3">Lihat {doctorChecks.filter(isGood).length} pemeriksaan yang baik</summary>
				{#each doctorChecks.filter(isGood) as check (check.name)}{@render result(check)}{/each}
			</details>
		{:else if !doctorChecks.length}
			<p class="muted border-t border-[var(--border-default)] px-5 py-6">Hasil pemeriksaan belum tersedia.</p>
		{/if}
	</section>
</div>

<ConfirmDialog
	open={confirmRestoreOpen}
	title="Pulihkan data dari cadangan?"
	message={`${status.activeStudents ? status.activeStudents + " siswa masih terhubung. " : ""}Semua data ujian saat ini diganti dengan isi cadangan, dan server mati sebentar. Buat cadangan terbaru lebih dulu.`}
	confirmLabel="Pilih berkas"
	danger
	loading={restoreBusy}
	onconfirm={executeRestore}
	oncancel={() => (confirmRestoreOpen = false)}
/>

<ConfirmDialog
	open={confirmAccount}
	title="Ganti akun yang sudah ada?"
	message={`Jika akun "${adminUsername.trim()}" sudah ada, nama dan kata sandinya diganti. Pemilik akun harus masuk lagi. Jika belum ada, akun baru dibuat.`}
	confirmLabel="Simpan akun" danger
	onconfirm={saveAccount}
	oncancel={() => (confirmAccount = false)}
/>
