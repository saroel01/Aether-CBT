<script lang="ts">
	import Button from '../lib/components/Button.svelte';
	import ConfirmDialog from '../lib/components/ConfirmDialog.svelte';
	import Icon from '../lib/components/Icon.svelte';
	import PageHead from '../lib/components/PageHead.svelte';
	import StatusBadge from '../lib/components/StatusBadge.svelte';
	import Input from '../lib/components/Input.svelte';
	import Select, { type SelectOption } from '../lib/components/Select.svelte';
	import Switch from '../lib/components/Switch.svelte';
	import { desktopApi } from '../lib/bridge';
	import { toastState } from '../lib/stores/toast.svelte';
	import type {
		SafetyStatus,
		AdminStatus,
		ServerStatus,
		ArchiveBackupResult,
		ArchiveRestoreResult,
		DoctorCheck
	} from '../lib/types';
	import { formatBytes, getErrorMessage } from '../lib/utils/format';

	interface Props {
		safety: SafetyStatus | null;
		doctorChecks: DoctorCheck[];
		adminStatus: AdminStatus | null;
		status: ServerStatus;
		onRefreshMaintenance: () => Promise<void>;
	}

	let { safety, doctorChecks, adminStatus, status, onRefreshMaintenance }: Props = $props();

	let checkingDoctor = $state(false);

	// Admin creation/reset form
	let adminUsername = $state('admin');
	let adminFullName = $state('Administrator Sekolah');
	let adminRole = $state<'admin' | 'superadmin'>('admin');
	let adminPassword = $state('');
	let adminPasswordConfirm = $state('');
	let adminForce = $state(false);
	let adminBusy = $state(false);

	const roleOptions: ReadonlyArray<SelectOption<'admin' | 'superadmin'>> = [
		{ value: 'admin', label: 'Admin Sekolah' },
		{ value: 'superadmin', label: 'Superadmin' }
	];

	// Backup & Restore state
	let backupBusy = $state(false);
	let restoreBusy = $state(false);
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
				role: adminRole,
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
				<Select label="Peran akun" options={roleOptions} bind:value={adminRole} />
				<Input
					label="Nama lengkap"
					bind:value={adminFullName}
					placeholder="Administrator Sekolah"
					class="sm:col-span-2"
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
						label="Ganti akun jika nama pengguna sudah ada"
						description="Nama, peran, dan kata sandinya diganti."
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
					{:else}Cadangan otomatis dibuat setiap hari saat ujian tidak dipakai.{/if}
				</p>
				{#if safety?.lastAutoBackup}<p class="mt-1 t-dense break-all text-[var(--text-muted)]">{safety.autoBackupDir}</p>{/if}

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
	message={`${status.activeStudents ? status.activeStudents + " siswa sedang mengerjakan ujian. " : ""}Semua data ujian saat ini diganti dengan isi cadangan, dan server mati sebentar. Buat cadangan terbaru lebih dulu.`}
	confirmLabel="Pilih berkas"
	danger
	loading={restoreBusy}
	onconfirm={executeRestore}
	oncancel={() => (confirmRestoreOpen = false)}
/>

<ConfirmDialog
	open={confirmAccount}
	title="Ganti akun yang sudah ada?"
	message={`Jika akun "${adminUsername.trim()}" sudah ada, nama, peran, dan kata sandi akan diganti. Pemilik akun harus masuk lagi. Jika belum ada, akun baru dibuat.`}
	confirmLabel="Simpan akun" danger
	onconfirm={saveAccount}
	oncancel={() => (confirmAccount = false)}
/>
