<script lang="ts">
	import Button from '../lib/components/Button.svelte';
	import ConfirmDialog from '../lib/components/ConfirmDialog.svelte';
	import Icon from '../lib/components/Icon.svelte';
	import Input from '../lib/components/Input.svelte';
	import Select, { type SelectOption } from '../lib/components/Select.svelte';
	import Switch from '../lib/components/Switch.svelte';
	import { desktopApi } from '../lib/bridge';
	import { toastState } from '../lib/stores/toast.svelte';
	import type {
		AdminStatus,
		ServerStatus,
		ArchiveBackupResult,
		ArchiveRestoreResult,
		DoctorCheck
	} from '../lib/types';
	import { formatBytes, getErrorMessage } from '../lib/utils/format';

	interface Props {
		doctorChecks: DoctorCheck[];
		adminStatus: AdminStatus | null;
		status: ServerStatus;
		onRefreshMaintenance: () => Promise<void>;
	}

	let { doctorChecks, adminStatus, status, onRefreshMaintenance }: Props = $props();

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

	async function handleBackup(): Promise<void> {
		backupBusy = true;
		try {
			const res = await desktopApi.backupArchiveDialog();
			if (res) {
				lastBackup = res;
				toastState.success(`Backup selesai (${formatBytes(res.sizeBytes)}, ${res.soalFileCount} file soal).`);
			}
		} catch (err) {
			toastState.error(getErrorMessage(err, 'Backup arsip gagal.'));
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
				toastState.success('Pemulihan data selesai dan terverifikasi.');
				await refresh();
			}
		} catch (err) {
			toastState.error(getErrorMessage(err, 'Pemulihan arsip gagal.'));
		} finally {
			restoreBusy = false;
		}
	}
</script>

<div class="flex flex-col gap-4">
	<header class="flex flex-wrap items-end justify-between gap-4">
		<div>
			<h2 class="t-section text-[var(--text-primary)]">Pemeliharaan</h2>
			<p class="mt-1 t-body text-[var(--text-secondary)]">
				{doctorChecks.length === 0 ? 'Status sistem belum tersedia.' : problems ? problems + ' pemeriksaan perlu ditinjau.' : 'Semua pemeriksaan sistem lulus.'}
			</p>
		</div>
		<Button variant="secondary" size="sm" loading={checkingDoctor} onclick={handleRecheck}>
			<Icon name="refresh" size={15} />
			<span>Periksa ulang</span>
		</Button>
	</header>

	<!-- System Doctor -->
	<details open={problems > 0} class="rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface)] shadow-[var(--shadow-card)]">
		<summary class="cursor-pointer px-5 py-3">
			<span class="font-display text-[17px] font-bold text-[var(--text-primary)]">
				Diagnostik sistem ({doctorChecks.length})
			</span>
		</summary>

		<div class="divide-y divide-[var(--border-default)]">
			{#each doctorChecks as check (check.name)}
				<div class="flex items-start justify-between gap-4 px-6 py-3.5">
					<div class="flex items-start gap-3">
						{#if !check.ok || check.severity === 'error'}
							<Icon name="x-circle" size={18} class="mt-0.5 shrink-0 text-[var(--status-danger)]" />
						{:else if check.severity === 'warn'}
							<Icon name="alert" size={18} class="mt-0.5 shrink-0 text-[var(--status-warning)]" />
						{:else}
							<Icon name="check-circle" size={18} class="mt-0.5 shrink-0 text-[var(--status-success)]" />
						{/if}
						<div class="min-w-0">
							<div class="t-body font-medium text-[var(--text-primary)]">{check.name}</div>
							<div class="t-sm break-all text-[var(--text-secondary)]">{check.detail}</div>
						</div>
					</div>
					<span
						class="shrink-0 t-sm font-medium {!check.ok || check.severity === 'error'
							? 'text-[var(--status-danger)]'
							: check.severity === 'warn'
								? 'text-[var(--status-warning)]'
								: 'text-[var(--status-success)]'}"
					>
						{!check.ok || check.severity === 'error'
							? 'Perlu perbaikan'
							: check.severity === 'warn'
								? 'Perhatian'
								: 'Baik'}
					</span>
				</div>
			{/each}
		</div>
	</details>

	<div class="grid grid-cols-1 gap-4 lg:grid-cols-12">
		<!-- Admin Account Setup / Reset -->
		<section
			class="rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface)] p-6 shadow-[var(--shadow-card)] lg:col-span-7"
		>
			<h3 class="font-display text-[17px] font-bold text-[var(--text-primary)]">
				Akun admin
			</h3>
			<p class="mt-1 t-sm text-[var(--text-secondary)]">
				{#if adminStatus?.hasAdmin}
					Akun aktif: <strong class="text-[var(--text-primary)]">{adminStatus.usernames.join(', ')}</strong>.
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
					placeholder="Minimal 8 karakter kuat"
					required
				/>
				<Input
					label="Konfirmasi kata sandi"
					type="password"
					bind:value={adminPasswordConfirm}
					placeholder="Ulangi kata sandi"
					required
				/>
				<div class="sm:col-span-2">
					<Switch
						checked={adminForce}
						label="Perbarui akun jika nama pengguna sudah ada"
						description="Nama lengkap, peran, dan kata sandi akan diganti. Akun akan diaktifkan kembali."
						onchange={(next) => (adminForce = next)}
					/>
				</div>
				<div class="flex justify-end pt-2 sm:col-span-2">
					<Button type="submit" variant="primary" disabled={maintenanceBusy} loading={adminBusy}>
						<Icon name="key" size={16} />
						<span>{adminForce ? 'Tinjau perubahan' : 'Buat akun admin'}</span>
					</Button>
				</div>
			</form>
		</section>

		<!-- Backup & Restore .tar.gz -->
		<section
			class="flex flex-col justify-between gap-5 rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface)] p-6 shadow-[var(--shadow-card)] lg:col-span-5"
		>
			<div>
				<h3 class="font-display text-[17px] font-bold text-[var(--text-primary)]">
					Cadangkan atau pulihkan data
				</h3>
				<p class="mt-1 t-sm text-[var(--text-secondary)]">
					Cadangan mencakup basis data dan berkas soal. Simpan di tempat yang aman.
				</p>

				<div class="mt-5 flex flex-col gap-3">
					<Button variant="primary" fullWidth disabled={maintenanceBusy} loading={backupBusy} onclick={handleBackup}>
						<Icon name="download" size={16} />
						<span>Buat cadangan (.tar.gz)</span>
					</Button>
					<Button
						variant="secondary"
						fullWidth
						disabled={maintenanceBusy} loading={restoreBusy}
						onclick={() => (confirmRestoreOpen = true)}
					>
						<Icon name="upload" size={16} />
						<span>Pulihkan data</span>
					</Button>
				</div>

				{#if lastBackup}
					<div class="mt-4 rounded-xl border border-[var(--border-default)] bg-[var(--bg-subtle)] p-3.5">
						<div class="t-sm font-semibold text-[var(--status-success)]">Cadangan terakhir</div>
						<p class="mt-1 t-dense break-all text-[var(--text-primary)]">{lastBackup.archivePath}</p>
						<p class="mt-1 t-dense tabular text-[var(--text-muted)]">
							Ukuran arsip {formatBytes(lastBackup.sizeBytes)} · {lastBackup.soalFileCount} file paket soal
						</p>
					</div>
				{/if}

				{#if lastRestore}
					<div class="mt-4 rounded-xl border border-[var(--border-default)] bg-[var(--bg-subtle)] p-3.5">
						<div class="t-sm font-semibold text-[var(--status-success)]">Pemulihan terakhir</div>
						<p class="mt-1 t-dense break-all text-[var(--text-primary)]">
							Sumber: {lastRestore.restoredFrom}
						</p>
						{#if lastRestore.safetyBackup}
							<p class="mt-1 t-dense break-all text-[var(--text-muted)]">
								Salinan basis data sebelumnya: {lastRestore.safetyBackup}
							</p>
						{/if}
					</div>
				{/if}
			</div>

			<p class="t-sm text-[var(--text-muted)]">
				Berkas .db hanya memulihkan basis data. Arsip .tar.gz yang berisi soal juga mengganti folder soal.
			</p>
		</section>
	</div>
</div>

<ConfirmDialog
	open={confirmRestoreOpen}
	title="Pulihkan data dari cadangan?"
	message={`${status.activeStudents ? status.activeStudents + " peserta aktif. " : ""}Server akan berhenti sementara. Berkas yang dipilih langsung mengganti basis data dan, bila disertakan, berkas soal. Buat cadangan lengkap terlebih dahulu.`}
	confirmLabel="Pilih file & pulihkan"
	danger
	loading={restoreBusy}
	onconfirm={executeRestore}
	oncancel={() => (confirmRestoreOpen = false)}
/>

<ConfirmDialog
	open={confirmAccount}
	title="Perbarui akun yang sudah ada?"
	message={`Jika akun "${adminUsername.trim()}" sudah ada, nama, peran, dan kata sandi akan diganti. Akun akan aktif sebagai ${adminRole} dan sesi sebelumnya berakhir. Jika belum ada, akun baru akan dibuat.`}
	confirmLabel="Simpan akun" danger
	onconfirm={saveAccount}
	oncancel={() => (confirmAccount = false)}
/>
