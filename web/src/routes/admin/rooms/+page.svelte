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
	import Spinner from '#lib/components/ui/Spinner.svelte';

	let loading = $state(true);
	let loadError = $state('');
	let rooms = $state<ExamRoom[]>([]);

	let namaRuang = $state('');
	let creating = $state(false);

	let editingRoom = $state<ExamRoom | null>(null);
	let editNamaRuang = $state('');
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
		const name = namaRuang.trim();
		if (!name || creating) return;
		creating = true;
		try {
			await apiRequest('/rooms', { method: 'POST', body: { nama_ruang: name } });
			toastState.success(`${name} berhasil ditambahkan.`);
			namaRuang = '';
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
	}

	async function handleEdit(e: SubmitEvent): Promise<void> {
		e.preventDefault();
		const name = editNamaRuang.trim();
		if (!editingRoom || !name || savingEdit) return;
		savingEdit = true;
		try {
			await apiRequest(`/rooms/${editingRoom.id}`, {
				method: 'PUT',
				body: { nama_ruang: name }
			});
			toastState.success('Nama ruang diperbarui.');
			editingRoom = null;
			await loadRooms();
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Gagal memperbarui ruang ujian.'));
		} finally {
			savingEdit = false;
		}
	}

	async function confirmDelete(): Promise<void> {
		if (!roomToDelete) return;
		deleting = true;
		try {
			await apiRequest(`/rooms/${roomToDelete.id}`, { method: 'DELETE' });
			toastState.success(`${roomToDelete.nama_ruang} dinonaktifkan.`);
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
	<title>Ruang ujian | Aether CBT</title>
</svelte:head>

<div class="flex flex-col gap-6">
	<div class="flex flex-wrap items-center justify-between gap-related">
		<h1 class="t-section text-[var(--text-primary)]">Ruang ujian</h1>
		<LinkButton href="/admin/staffing" variant="secondary" size="sm">
			<Icon name="calendar" size={16} /> Jadwal pengawas
		</LinkButton>
	</div>

	<form
		onsubmit={handleCreate}
		class="grid grid-cols-1 items-end gap-field rounded-xl border border-[var(--border-default)] bg-[var(--bg-surface)] p-field sm:grid-cols-[minmax(0,1fr)_auto] sm:p-group"
	>
		<Input label="Nama ruang" bind:value={namaRuang} placeholder="Contoh: Lab Komputer 1" required disabled={creating} />
		<Button type="submit" variant="primary" class="h-11" disabled={!namaRuang.trim()} loading={creating}>
			<Icon name="plus" size={16} />
			<span>Tambah ruang</span>
		</Button>
	</form>

	<section class="overflow-hidden rounded-xl border border-[var(--border-default)] bg-[var(--bg-surface)]">
		{#if loading}
			<Spinner label="Memuat ruang ujian..." />
		{:else if loadError}
			<LoadIssue message={loadError} retry={loadRooms} />
		{:else if rooms.length === 0}
			<EmptyState icon="building" title="Belum ada ruang ujian" description="Buat ruang ujian pertama di atas." />
		{:else}
			<PageWindow items={rooms} unit="ruang"
				placeholder="Cari nama ruang"
				searchText={(row) => row.nama_ruang}>
				{#snippet children(visible)}
					<div class="overflow-x-auto">
						<table aria-label="Daftar ruang" class="w-full border-collapse text-left">
							<thead>
								<tr class="border-b border-[var(--border-default)] bg-[var(--bg-subtle)]/50 text-[var(--text-muted)]">
									<th scope="col" class="t-sm px-5 py-2.5 font-medium">Nama ruang</th>
									<th scope="col" class="t-sm px-4 py-2.5 font-medium">Dokumen cetak</th>
									<th scope="col" class="t-sm px-5 py-2.5 text-right font-medium">Tindakan</th>
								</tr>
							</thead>
							<tbody class="divide-y divide-[var(--border-default)]">
								{#each visible as r (r.id)}
									<tr class="ui-transition hover:bg-[var(--bg-subtle)]/45">
										<td class="t-sm px-5 py-3 font-medium [overflow-wrap:anywhere] text-[var(--text-primary)]">{r.nama_ruang}</td>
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
											<div class="inline-flex flex-wrap items-center gap-1 sm:justify-end">
												<Button variant="ghost" size="sm" onclick={() => openEdit(r)}>Ubah nama</Button>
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

<Modal open={editingRoom !== null} onclose={() => (editingRoom = null)} title="Ubah nama ruang" size="sm">
	<form id="edit-room-form" onsubmit={handleEdit} class="flex flex-col gap-4">
		<Input label="Nama ruang" bind:value={editNamaRuang} required />
	</form>
	{#snippet footer()}
		<Button variant="secondary" onclick={() => (editingRoom = null)}>Batal</Button>
		<Button type="submit" form="edit-room-form" variant="primary" loading={savingEdit} disabled={!editNamaRuang.trim()}>Simpan perubahan</Button>
	{/snippet}
</Modal>

<ConfirmDialog
	open={roomToDelete !== null}
	title="Nonaktifkan ruang ujian?"
	message={`${roomToDelete?.nama_ruang ?? ''} akan dinonaktifkan.`}
	confirmLabel="Nonaktifkan"
	loading={deleting}
	onconfirm={confirmDelete}
	oncancel={() => (roomToDelete = null)}
/>
