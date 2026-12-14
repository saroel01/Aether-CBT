<script lang="ts">
	import LoadIssue from '#lib/components/admin/LoadIssue.svelte';
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { apiRequest } from '#lib/api/client.js';
	import { authState } from '#lib/stores/auth.svelte.js';
	import { toastState } from '#lib/stores/toast.svelte.js';
	import type { ExamSettings } from '#lib/types/api.js';
	import { getErrorMessage } from '#lib/utils/errors.js';
	import Button from '#lib/components/ui/Button.svelte';
	import ConfirmDialog from '#lib/components/ui/ConfirmDialog.svelte';
	import Input from '#lib/components/ui/Input.svelte';
	import PasswordField from '#lib/components/ui/PasswordField.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';
	import Switch from '#lib/components/ui/Switch.svelte';

	let loading = $state(true);
	let loadError = $state('');
	let examTitle = $state('');
	let proctorName = $state('');
	let footerText = $state('');
	let isExamActive = $state(true);
	let savedAccess = $state(false);
	let confirmAccess = $state(false);
	let savingSettings = $state(false);

	let newUsername = $state('');
	let currentPassword = $state('');
	let newPassword = $state('');
	let showProfileConfirm = $state(false);
	let savingProfile = $state(false);

	async function loadSettings(): Promise<void> {
		loading = true;
		loadError = '';
		try {
			const res = await apiRequest<ExamSettings>('/admin/settings');
			const s = res.data;
			examTitle = s.exam_title ?? '';
			proctorName = s.proctor_name ?? '';
			footerText = s.footer_text ?? '';
			isExamActive = savedAccess = Boolean(s.is_exam_active);
			newUsername = authState.user?.username ?? '';
		} catch (err: unknown) {
			loadError = getErrorMessage(err, 'Gagal memuat pengaturan.');
		} finally {
			loading = false;
		}
	}

	function handleSaveSettings(e: SubmitEvent) {
		e.preventDefault();
		if (savedAccess !== isExamActive) confirmAccess = true;
		else void persistSettings();
	}

	async function persistSettings(): Promise<void> {
		const requestedAccess = isExamActive;
		savingSettings = true;
		try {
			await apiRequest('/admin/settings', {
				method: 'POST',
				body: {
					exam_title: examTitle.trim(),
					proctor_name: proctorName.trim(),
					footer_text: footerText.trim(),
					is_exam_active: isExamActive
				}
			});
			savedAccess = requestedAccess;
			confirmAccess = false;
			toastState.success('Pengaturan ujian berhasil disimpan.');
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Gagal menyimpan pengaturan ujian.'));
		} finally {
			savingSettings = false;
		}
	}

	function promptProfileUpdate(e: SubmitEvent): void {
		e.preventDefault();
		if (!currentPassword) {
			toastState.error('Masukkan kata sandi saat ini untuk konfirmasi.');
			return;
		}
		if (newPassword && newPassword.length < 8) {
			toastState.error('Kata sandi baru minimal 8 karakter.');
			return;
		}
		showProfileConfirm = true;
	}

	async function executeProfileUpdate(): Promise<void> {
		savingProfile = true;
		try {
			await apiRequest('/me', {
				method: 'PUT',
				body: {
					username: newUsername.trim(),
					current_password: currentPassword,
					new_password: newPassword
				}
			});
			toastState.success('Akun diperbarui. Silakan masuk kembali.');
			showProfileConfirm = false;
			authState.logout();
			await goto('/admin', { replaceState: true });
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Gagal memperbarui akun.', 'password'));
		} finally {
			savingProfile = false;
		}
	}

	onMount(() => {
		void loadSettings();
	});
</script>

<svelte:head>
	<title>Pengaturan dan Akun | Aether CBT</title>
</svelte:head>

<div class="flex flex-col gap-6">
	<div>
		<h1 class="t-section text-[var(--text-primary)]">Pengaturan dan akun</h1>
	</div>

	{#if loading}
		<Spinner label="Memuat pengaturan..." />
	{:else if loadError}
		<LoadIssue message={loadError} retry={loadSettings} />
	{:else}
		<div class="grid grid-cols-1 gap-6 lg:grid-cols-12">
			<form
				onsubmit={handleSaveSettings}
				class="flex flex-col gap-4 rounded-xl border border-[var(--border-default)] bg-[var(--bg-surface)] p-6 lg:col-span-6"
			>
				<h2 class="text-lg font-semibold text-[var(--text-primary)]">Identitas ujian</h2>

				<Input label="Judul ujian" bind:value={examTitle} placeholder="Ujian Akhir Semester 2026" required />
				<Input label="Nama proktor utama" bind:value={proctorName} placeholder="Proktor Utama" />
				<Input label="Catatan kaki kartu peserta" bind:value={footerText} placeholder="Aether CBT" />

				<div class="border-t border-[var(--border-default)] pt-4">
					<Switch
						bind:checked={isExamActive}
						label="Izinkan peserta masuk"
						description="Jika ditutup, peserta yang sudah masuk tetap bisa menyelesaikan ujian."
					/>
				</div>

				<div class="mt-auto pt-2">
					<Button type="submit" variant="primary" loading={savingSettings}>Simpan pengaturan</Button>
				</div>
			</form>

			<form
				onsubmit={promptProfileUpdate}
				class="flex flex-col gap-4 rounded-xl border border-[var(--border-default)] bg-[var(--bg-surface)] p-6 lg:col-span-6"
			>
				<h2 class="text-lg font-semibold text-[var(--text-primary)]">Akun saya</h2>
				<p class="t-sm text-[var(--text-muted)]">
					Sesudah disimpan, Anda perlu masuk kembali.
				</p>

				<Input label="Nama pengguna" bind:value={newUsername} required />
				<PasswordField
					label="Kata sandi saat ini"
					bind:value={currentPassword}
					placeholder="Masukkan kata sandi saat ini"
					allowGenerate={false}
					required
				/>
				<PasswordField
					label="Kata sandi baru (opsional)"
					bind:value={newPassword}
					placeholder="Minimal 8 karakter"
					minlength={8}
					hint="Kosongkan jika hanya mengganti nama pengguna."
				/>

				<div class="mt-auto pt-2">
					<Button type="submit" variant="secondary">Simpan akun</Button>
				</div>
			</form>
		</div>
	{/if}
</div>

<ConfirmDialog
	bind:open={showProfileConfirm}
	title="Simpan perubahan akun?"
	message="Anda akan otomatis keluar setelah perubahan tersimpan dan perlu masuk kembali dengan akun yang diperbarui."
	confirmLabel="Simpan dan keluar"
	variant="warning"
	loading={savingProfile}
	onconfirm={executeProfileUpdate}
/>

<ConfirmDialog
	bind:open={confirmAccess}
	title={isExamActive ? 'Buka akses masuk peserta?' : 'Tutup akses masuk peserta?'}
	message={isExamActive ? 'Peserta dapat masuk sesuai jadwal ujian.' : 'Peserta baru tidak dapat masuk. Ujian yang sedang berjalan tetap berlanjut.'}
	confirmLabel={isExamActive ? 'Simpan dan buka' : 'Simpan dan tutup'}
	variant="warning"
	loading={savingSettings}
	onconfirm={persistSettings}
/>
