<script lang="ts">
	import LoadIssue from '#lib/components/admin/LoadIssue.svelte';
	import PageWindow from '#lib/components/admin/PageWindow.svelte';
	import { onMount } from 'svelte';
	import { apiRequest } from '#lib/api/client.js';
	import { toastState } from '#lib/stores/toast.svelte.js';
	import type { ExamRoom, Student } from '#lib/types/api.js';
	import { getErrorMessage } from '#lib/utils/errors.js';
	import Button from '#lib/components/ui/Button.svelte';
	import ConfirmDialog from '#lib/components/ui/ConfirmDialog.svelte';
	import EmptyState from '#lib/components/ui/EmptyState.svelte';
	import Icon from '#lib/components/ui/Icon.svelte';
	import Input from '#lib/components/ui/Input.svelte';
	import LinkButton from '#lib/components/ui/LinkButton.svelte';
	import Modal from '#lib/components/ui/Modal.svelte';
	import PageHead from '#lib/components/ui/PageHead.svelte';
	import RowMenu from '#lib/components/ui/RowMenu.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';

	let loading = $state(true);
	let loadError = $state('');
	let rooms = $state<ExamRoom[]>([]);

	let namaRuang = $state('');
	let creating = $state(false);
	let adding = $state(false);
	let students = $state<Student[]>([]);
	const sizes = $derived(students.reduce((map, s) => map.set(s.ruang_id, (map.get(s.ruang_id) ?? 0) + 1), new Map<number, number>()));

	let editingRoom = $state<ExamRoom | null>(null);
	let editNamaRuang = $state('');
	let savingEdit = $state(false);

	let roomToDelete = $state<ExamRoom | null>(null);
	let deleting = $state(false);

	async function loadRooms(): Promise<void> {
		loading = true;
		loadError = '';
		try {
			const [res, st] = await Promise.all([apiRequest<ExamRoom[]>('/rooms'), apiRequest<Student[]>('/students')]);
			students = Array.isArray(st.data) ? st.data : [];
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
			adding = false;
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
	<title>Ruang | Aether CBT</title>
</svelte:head>

<div class="flex flex-col gap-6">
	<PageHead title="Ruang">
		<Button onclick={() => (adding = true)}><Icon name="plus" size={16} /> Tambah ruang</Button>
	</PageHead>

	<section class="card overflow-hidden">
		{#if loading}
			<Spinner label="Memuat ruang…" />
		{:else if loadError}
			<LoadIssue message={loadError} retry={loadRooms} />
		{:else if rooms.length === 0}
			<EmptyState icon="door" title="Belum ada ruang" />
		{:else}
			<PageWindow items={rooms} unit="ruang" placeholder="Cari ruang" searchText={(row) => row.nama_ruang}>
				{#snippet children(visible)}
						<table aria-label="Daftar ruang" class="w-full border-collapse text-left">
							<thead><tr class="border-b border-[var(--border-default)]">
								<th scope="col" class="py-2.5">Ruang</th>
								<th scope="col" class="py-2.5">Siswa</th>
								<th scope="col" class="py-2.5">Cetak</th>
								<th scope="col" class="w-14 py-2.5"><span class="sr-only">Tindakan</span></th>
							</tr></thead>
							<tbody class="divide-y divide-[var(--border-default)]">
								{#each visible as r (r.id)}
									<tr class="ui-transition hover:bg-[var(--bg-canvas)]">
										<td class="t-body py-3 font-medium">{r.nama_ruang}</td>
										<td data-label="Siswa" class="t-sm tabular py-3 text-[var(--text-secondary)]">{sizes.get(r.id) ?? 0}</td>
										<td class="py-2" data-label="Cetak">
											<div class="flex flex-wrap gap-2">
												<LinkButton href={`/admin/rooms/print-attendance?room_id=${r.id}`} target="_blank" variant="secondary" size="sm">
													<Icon name="clipboard-check" size={14} /> Daftar hadir
												</LinkButton>
												<LinkButton href={`/admin/rooms/print-report?room_id=${r.id}`} target="_blank" variant="secondary" size="sm">
													<Icon name="file-text" size={14} /> Berita acara
												</LinkButton>
											</div>
										</td>
										<td class="row-menu py-2 text-right">
											<RowMenu label={r.nama_ruang} actions={[
												{ label: 'Ubah nama', icon: 'edit', onselect: () => openEdit(r) },
												{ label: 'Nonaktifkan', icon: 'ban', danger: true, onselect: () => (roomToDelete = r) }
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

<Modal bind:open={adding} title="Tambah ruang" size="sm">
	<form id="add-room-form" onsubmit={handleCreate}>
		<Input label="Nama ruang" bind:value={namaRuang} placeholder="Contoh: Lab Komputer 1" required />
	</form>
	{#snippet footer()}
		<Button variant="secondary" onclick={() => (adding = false)}>Batal</Button>
		<Button type="submit" form="add-room-form" loading={creating} disabled={!namaRuang.trim()}>Simpan ruang</Button>
	{/snippet}
</Modal>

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
