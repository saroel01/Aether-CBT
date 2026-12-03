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
		ArchiveBackupResult,
		ArchiveRestoreResult,
		DoctorCheck
	} from '../lib/types';
	import { formatBytes, getErrorMessage } from '../lib/utils/format';

	interface Props {
		doctorChecks: DoctorCheck[];
		adminStatus: AdminStatus | null;
		onRefreshMaintenance: () => Promise<void>;
	}

	let { doctorChecks, adminStatus, onRefreshMaintenance }: Props = $props();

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

	$effect(() => {
		if (adminStatus?.hasAdmin && !adminForce && adminStatus.usernames.includes(adminUsername)) {
			adminForce = true;
		}
	});

	async function handleRecheck(): Promise<void> {
		checkingDoctor = true;
		try {
			await onRefreshMaintenance();
			toastState.success('Pemeriksaan sistem selesai.');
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
			toastState.success(
				res.updated
					? `Kata sandi akun ${res.username} berhasil diperbarui.`
					: `Akun admin ${res.username} berhasil dibuat.`
			);
			await onRefreshMaintenance();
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
				await onRefreshMaintenance();
			}
		} catch (err) {
			toastState.error(getErrorMessage(err, 'Pemulihan arsip gagal.'));
		} finally {
			restoreBusy = false;
		}
	}
</script>

<div class="flex flex-col gap-6">
	<header class="flex flex-wrap items-end justify-between gap-4">
		<div>
			<h2 class="t-section text-[var(--text-primary)]">Pemeliharaan dan diagnostik</h2>
			<p class="mt-1 t-body text-[var(--text-secondary)]">
				Periksa kesehatan lingkungan ujian, kelola akun admin pertama, serta lakukan pencadangan dan pemulihan arsip.
			</p>
		</div>
		<Button variant="secondary" size="sm" loading={checkingDoctor} onclick={handleRecheck}>
			<Icon name="refresh" size={15} />
			<span>Periksa ulang</span>
		</Button>
	</header>

	<!-- System Doctor -->
	<section class="rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface)] shadow-[var(--shadow-card)]">
		<div class="border-b border-[var(--border-default)] px-6 py-4">
			<h3 class="font-display text-[17px] font-bold text-[var(--text-primary)]">
				Diagnostik sistem
			</h3>
		</div>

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
	</section>

	<div class="grid grid-cols-1 gap-6 lg:grid-cols-12">
		<!-- Admin Account Setup / Reset -->
		<section
			class="rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface)] p-6 shadow-[var(--shadow-card)] lg:col-span-7"
		>
			<h3 class="font-display text-[17px] font-bold text-[var(--text-primary)]">
				Akun admin dan reset kata sandi
			</h3>
			<p class="mt-1 t-sm text-[var(--text-secondary)]">
				{#if adminStatus?.hasAdmin}
					Akun admin aktif saat ini: <strong class="text-[var(--text-primary)]">{adminStatus.usernames.join(', ')}</strong>.
				{:else}
					Belum ada akun admin di basis data. Isi formulir di bawah untuk membuat akun admin pertama.
				{/if}
			</p>

			<form class="mt-5 grid grid-cols-1 gap-4 sm:grid-cols-2" onsubmit={handleSaveAdmin}>
				<Input label="Username" bind:value={adminUsername} placeholder="admin" required />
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
						label="Reset kata sandi jika username sudah ada"
						description="Centang untuk memperbarui kata sandi akun admin yang lupa sandi."
						onchange={(next) => (adminForce = next)}
					/>
				</div>
				<div class="flex justify-end pt-2 sm:col-span-2">
					<Button type="submit" variant="primary" loading={adminBusy}>
						<Icon name="key" size={16} />
						<span>{adminForce ? 'Simpan / Reset admin' : 'Buat akun admin'}</span>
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
					Backup dan restore arsip (.tar.gz)
				</h3>
				<p class="mt-1 t-sm text-[var(--text-secondary)]">
					Cadangkan basis data SQLite terverifikasi beserta seluruh paket soal dalam satu arsip portabel.
				</p>

				<div class="mt-5 flex flex-col gap-3">
					<Button variant="primary" fullWidth loading={backupBusy} onclick={handleBackup}>
						<Icon name="download" size={16} />
						<span>Buat backup lengkap (.tar.gz)</span>
					</Button>
					<Button
						variant="secondary"
						fullWidth
						loading={restoreBusy}
						onclick={() => (confirmRestoreOpen = true)}
					>
						<Icon name="upload" size={16} />
						<span>Pulihkan dari arsip backup</span>
					</Button>
				</div>

				{#if lastBackup}
					<div class="mt-4 rounded-xl border border-[var(--border-default)] bg-[var(--bg-subtle)] p-3.5">
						<div class="t-sm font-semibold text-[var(--status-success)]">Backup terakhir berhasil</div>
						<p class="mt-1 t-dense break-all text-[var(--text-primary)]">{lastBackup.archivePath}</p>
						<p class="mt-1 t-dense tabular text-[var(--text-muted)]">
							Ukuran arsip {formatBytes(lastBackup.sizeBytes)} · {lastBackup.soalFileCount} file paket soal
						</p>
					</div>
				{/if}

				{#if lastRestore}
					<div class="mt-4 rounded-xl border border-[var(--border-default)] bg-[var(--bg-subtle)] p-3.5">
						<div class="t-sm font-semibold text-[var(--status-success)]">Restore terakhir berhasil</div>
						<p class="mt-1 t-dense break-all text-[var(--text-primary)]">
							Sumber: {lastRestore.restoredFrom}
						</p>
						{#if lastRestore.safetyBackup}
							<p class="mt-1 t-dense break-all text-[var(--text-muted)]">
								Backup pengaman pra-restore: {lastRestore.safetyBackup}
							</p>
						{/if}
					</div>
				{/if}
			</div>

			<p class="t-sm text-[var(--text-muted)]">
				Saat proses pemulihan berlangsung, server akan dijeda sementara secara otomatis dan salinan pengaman data lama selalu disimpan terlebih dahulu.
			</p>
		</section>
	</div>
</div>

<ConfirmDialog
	open={confirmRestoreOpen}
	title="Pulihkan data dari arsip backup?"
	message="Server Aether CBT akan dihentikan sementara, salinan pengaman data saat ini akan dibuat otomatis, lalu database dan paket soal akan dipulihkan dari file backup yang Anda pilih."
	confirmLabel="Pilih file & pulihkan"
	danger
	loading={restoreBusy}
	onconfirm={executeRestore}
	oncancel={() => (confirmRestoreOpen = false)}
/>
