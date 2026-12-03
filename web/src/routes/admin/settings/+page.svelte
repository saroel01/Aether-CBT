<script lang="ts">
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
	let examTitle = $state('');
	let proctorName = $state('');
	let footerText = $state('');
	let isExamActive = $state(true);
	let savingSettings = $state(false);

	let newUsername = $state('');
	let currentPassword = $state('');
	let newPassword = $state('');
	let showProfileConfirm = $state(false);
	let savingProfile = $state(false);

	async function loadSettings(): Promise<void> {
		loading = true;
		try {
			const res = await apiRequest<ExamSettings>('/admin/settings');
			const s = res.data;
			examTitle = s.exam_title ?? '';
			proctorName = s.proctor_name ?? '';
			footerText = s.footer_text ?? '';
			isExamActive = Boolean(s.is_exam_active);
			newUsername = authState.user?.username ?? '';
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Gagal memuat pengaturan.'));
		} finally {
			loading = false;
		}
	}

	async function handleSaveSettings(e: SubmitEvent): Promise<void> {
		e.preventDefault();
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
			toastState.success('Kredensial akun diperbarui. Silakan masuk kembali.');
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
		<p class="t-sm mt-1 text-[var(--text-muted)]">
			Kelola identitas ujian sekolah, status akses masuk peserta, serta kredensial akun administrator Anda. Token ujian diatur langsung pada masing-masing gelombang.
		</p>
	</div>

	{#if loading}
		<Spinner label="Memuat pengaturan..." />
	{:else}
		<div class="grid grid-cols-1 gap-6 lg:grid-cols-12">
			<form
				onsubmit={handleSaveSettings}
				class="flex flex-col gap-4 rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface)] p-6 shadow-[var(--shadow-card)] lg:col-span-7"
			>
				<h2 class="t-body font-semibold text-[var(--text-primary)]">Konfigurasi umum ujian</h2>

				<Input label="Judul ujian" bind:value={examTitle} placeholder="Ujian Akhir Semester 2026" required />
				<Input label="Nama proktor utama" bind:value={proctorName} placeholder="Proktor Utama" />
				<Input label="Teks catatan kaki dokumen" bind:value={footerText} placeholder="Aether CBT" />

				<div class="border-t border-[var(--border-default)] pt-4">
					<Switch
						bind:checked={isExamActive}
						label="Izinkan login peserta baru"
						description="Jika dimatikan, peserta baru tidak dapat masuk. Peserta yang sedang mengerjakan tetap dapat menyelesaikan dan mengirim jawaban."
					/>
				</div>

				<div class="pt-2">
					<Button type="submit" variant="primary" loading={savingSettings}>Simpan pengaturan</Button>
				</div>
			</form>

			<form
				onsubmit={promptProfileUpdate}
				class="flex flex-col gap-4 rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface)] p-6 shadow-[var(--shadow-card)] lg:col-span-5"
			>
				<h2 class="t-body font-semibold text-[var(--text-primary)]">Keamanan akun administrator</h2>
				<p class="t-sm text-[var(--text-muted)]">
					Mengubah nama pengguna atau kata sandi akan mencabut sesi lama secara otomatis.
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

				<div class="pt-2">
					<Button type="submit" variant="secondary">Perbarui kredensial</Button>
				</div>
			</form>
		</div>
	{/if}
</div>

<ConfirmDialog
	bind:open={showProfileConfirm}
	title="Simpan perubahan kredensial?"
	message="Anda akan otomatis keluar setelah perubahan tersimpan dan perlu masuk kembali memakai kredensial baru."
	confirmLabel="Simpan dan keluar"
	variant="warning"
	loading={savingProfile}
	onconfirm={executeProfileUpdate}
/>
