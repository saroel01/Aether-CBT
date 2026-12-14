<script lang="ts">
	import LoadIssue from '#lib/components/admin/LoadIssue.svelte';
	import PageWindow from '#lib/components/admin/PageWindow.svelte';
	import { onMount } from 'svelte';
	import { apiRequest } from '#lib/api/client.js';
	import { toastState } from '#lib/stores/toast.svelte.js';
	import type { ExamRoom } from '#lib/types/api.js';
	import { getErrorMessage } from '#lib/utils/errors.js';
	import Button from '#lib/components/ui/Button.svelte';
	import ConfirmDialog from '#lib/components/ui/ConfirmDialog.svelte';
	import EmptyState from '#lib/components/ui/EmptyState.svelte';
	import Icon from '#lib/components/ui/Icon.svelte';
	import Input from '#lib/components/ui/Input.svelte';
	import LinkButton from '#lib/components/ui/LinkButton.svelte';
	import Modal from '#lib/components/ui/Modal.svelte';
	import PasswordField from '#lib/components/ui/PasswordField.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';

	let loading = $state(true);
	let loadError = $state('');
	let rooms = $state<ExamRoom[]>([]);

	let namaRuang = $state('');
	let username = $state('');
	let password = $state('');
	let creating = $state(false);
	let lastCreatedHint = $state('');

	let editingRoom = $state<ExamRoom | null>(null);
	let editNamaRuang = $state('');
	let editUsername = $state('');
	let editPassword = $state('');
	let savingEdit = $state(false);

	let roomToDelete = $state<ExamRoom | null>(null);
	let deleting = $state(false);


	async function loadRooms(): Promise<void> {
		loading = true;
		loadError = '';
		try {
			const res = await apiRequest<ExamRoom[]>('/rooms');
			rooms = Array.isArray(res.data) ? res.data : [];
		} catch (err: unknown) {
			loadError = getErrorMessage(err, 'Gagal memuat daftar ruang.');
		} finally {
			loading = false;
		}
	}

	async function handleCreate(e: SubmitEvent): Promise<void> {
		e.preventDefault();
		if (!namaRuang.trim() || !username.trim() || password.length < 8) {
			toastState.error('Nama ruang, nama pengguna pengawas, dan kata sandi minimal 8 karakter wajib diisi.');
			return;
		}
		creating = true;
		const createdName = namaRuang.trim();
		const createdUser = username.trim();
		try {
			await apiRequest('/rooms', {
				method: 'POST',
				body: {
					nama_ruang: createdName,
					username: createdUser,
					password
				}
			});
			lastCreatedHint = `Ruang ${createdName} siap. Pengawas masuk melalui kartu login yang sama, pilih tab Pengawas, dengan username "${createdUser}".`;
			toastState.success(`Ruang ${createdName} berhasil dibuat (username: ${createdUser}).`);
			namaRuang = '';
			username = '';
			password = '';
			await loadRooms();
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Gagal membuat ruang ujian.'));
		} finally {
			creating = false;
		}
	}

	function openEdit(r: ExamRoom): void {
		editingRoom = r;
		editNamaRuang = r.nama_ruang;
		editUsername = r.username;
		editPassword = '';
	}

	async function handleEdit(e: SubmitEvent): Promise<void> {
		e.preventDefault();
		if (!editingRoom || !editNamaRuang.trim() || !editUsername.trim()) return;
		if (editPassword && editPassword.length < 8) {
			toastState.error('Kata sandi baru pengawas minimal 8 karakter.');
			return;
		}
		savingEdit = true;
		try {
			await apiRequest(`/rooms/${editingRoom.id}`, {
				method: 'PUT',
				body: {
					nama_ruang: editNamaRuang.trim(),
					username: editUsername.trim(),
					password: editPassword
				}
			});
			toastState.success(
				editPassword
					? `Ruang ${editNamaRuang.trim()} dan kata sandi pengawas berhasil diperbarui.`
					: `Ruang ${editNamaRuang.trim()} berhasil diperbarui.`
			);
			editingRoom = null;
			await loadRooms();
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Gagal memperbarui ruang ujian.', 'password'));
		} finally {
			savingEdit = false;
		}
	}

	async function confirmDelete(): Promise<void> {
		if (!roomToDelete) return;
		deleting = true;
		try {
			await apiRequest(`/rooms/${roomToDelete.id}`, { method: 'DELETE' });
			toastState.success(`Ruang ${roomToDelete.nama_ruang} dinonaktifkan.`);
			roomToDelete = null;
			await loadRooms();
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Gagal menonaktifkan ruang.'));
		} finally {
			deleting = false;
		}
	}

	onMount(() => {
		void loadRooms();
	});
</script>

<svelte:head>
	<title>Ruang dan Pengawas | Aether CBT</title>
</svelte:head>

<div class="flex flex-col gap-6">
	<div>
		<h1 class="t-section text-[var(--text-primary)]">Ruang dan pengawas</h1>
	</div>

	<form
		onsubmit={handleCreate}
		class="grid grid-cols-1 gap-4 rounded-xl border border-[var(--border-default)] bg-[var(--bg-surface)] p-5 md:grid-cols-2 md:items-start xl:grid-cols-12 xl:items-end"
	>
		<div class="xl:col-span-3">
			<Input label="Nama ruang" bind:value={namaRuang} placeholder="Contoh: Lab Komputer 1" required />
		</div>
		<div class="xl:col-span-3">
			<Input label="Akun pengawas" bind:value={username} placeholder="Contoh: ruang_1" required />
		</div>
		<div class="xl:col-span-4">
			<PasswordField
				label="Kata sandi pengawas"
				bind:value={password}
				placeholder="Minimal 8 karakter"
				minlength={8}
				required
			/>
		</div>
		<div class="self-end xl:col-span-2">
			<Button type="submit" variant="primary" fullWidth loading={creating}>
				<Icon name="plus" size={16} />
				<span>Tambah ruang</span>
			</Button>
		</div>
	</form>

	{#if lastCreatedHint}
		<div class="flex items-start justify-between gap-3 rounded-xl border border-[var(--status-success)]/35 bg-[var(--status-success-soft)] px-4 py-3 text-[var(--status-success)]">
			<p class="t-sm">{lastCreatedHint}</p>
			<button type="button" onclick={() => (lastCreatedHint = '')} class="t-sm shrink-0 font-medium underline">
				Tutup
			</button>
		</div>
	{/if}

	<section class="overflow-hidden rounded-xl border border-[var(--border-default)] bg-[var(--bg-surface)]">
		{#if loading}
			<Spinner label="Memuat ruang ujian..." />
		{:else if loadError}
			<LoadIssue message={loadError} retry={loadRooms} />
		{:else if rooms.length === 0}
			<EmptyState icon="building" title="Belum ada ruang ujian" description="Buat ruang ujian pertama di atas." />
		{:else}
			<PageWindow items={rooms} unit="ruang"
				placeholder="Cari ruang atau akun pengawas"
				searchText={(row) => [row.nama_ruang, row.username].join(' ')}>
				{#snippet children(visible)}
					<div class="overflow-x-auto">
						<table aria-label="Daftar ruang" class="w-full border-collapse text-left">
							<thead>
								<tr class="border-b border-[var(--border-default)] bg-[var(--bg-subtle)]/50 text-[var(--text-muted)]">
									<th scope="col" class="t-sm px-5 py-2.5 font-medium">Nama ruang</th>
									<th scope="col" class="t-sm px-4 py-2.5 font-medium">Akun pengawas</th>
									<th scope="col" class="t-sm px-4 py-2.5 font-medium">Dokumen cetak</th>
									<th scope="col" class="t-sm px-5 py-2.5 text-right font-medium">Tindakan</th>
								</tr>
							</thead>
							<tbody class="divide-y divide-[var(--border-default)]">
								{#each visible as r (r.id)}
									<tr class="ui-transition hover:bg-[var(--bg-subtle)]/45">
										<td data-label="Nama ruang" class="t-dense px-5 py-2.5 font-medium text-[var(--text-primary)]">{r.nama_ruang}</td>
										<td data-label="Akun pengawas" class="t-dense px-4 py-2.5 text-[var(--text-secondary)]">{r.username}</td>
										<td class="px-4 py-2.5">
											<div class="flex flex-wrap items-center gap-2">
												<LinkButton
													href={`/admin/rooms/print-attendance?room_id=${r.id}`}
													target="_blank"
													variant="secondary"
													size="sm"
												>
													<Icon name="printer" size={14} />
													<span>Daftar hadir</span>
												</LinkButton>
												<LinkButton
													href={`/admin/rooms/print-report?room_id=${r.id}`}
													target="_blank"
													variant="secondary"
													size="sm"
												>
													<Icon name="file-text" size={14} />
													<span>Berita acara</span>
												</LinkButton>
											</div>
										</td>
										<td class="px-5 py-2.5 text-right">
											<div class="inline-flex items-center gap-1.5">
												<Button variant="ghost" size="sm" onclick={() => openEdit(r)}>Ubah ruang atau sandi</Button>
												<Button variant="ghost" size="sm" onclick={() => (roomToDelete = r)}>
													<span class="text-[var(--status-danger)]">Nonaktifkan</span>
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

<Modal open={editingRoom !== null} onclose={() => (editingRoom = null)} title="Ubah ruang dan sandi pengawas" size="sm">
	<form id="edit-room-form" onsubmit={handleEdit} class="flex flex-col gap-4">
		<Input label="Nama ruang" bind:value={editNamaRuang} required />
		<Input label="Akun pengawas" bind:value={editUsername} required />
		<PasswordField
			label="Kata sandi baru pengawas (opsional)"
			bind:value={editPassword}
			placeholder="Minimal 8 karakter"
			minlength={8}
			hint="Kosongkan jika tidak ingin mengganti kata sandi pengawas."
		/>
	</form>
	{#snippet footer()}
		<Button variant="secondary" onclick={() => (editingRoom = null)}>Batal</Button>
		<Button type="submit" form="edit-room-form" variant="primary" loading={savingEdit}>Simpan perubahan</Button>
	{/snippet}
</Modal>

<ConfirmDialog
	open={roomToDelete !== null}
	title="Nonaktifkan ruang ujian?"
	message={`Ruang ${roomToDelete?.nama_ruang ?? ''} beserta akun pengawasnya akan dinonaktifkan.`}
	confirmLabel="Nonaktifkan"
	loading={deleting}
	onconfirm={confirmDelete}
	oncancel={() => (roomToDelete = null)}
/>
