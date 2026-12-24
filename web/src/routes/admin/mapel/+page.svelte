<script lang="ts">
	import LoadIssue from '#lib/components/admin/LoadIssue.svelte';
	import PageWindow from '#lib/components/admin/PageWindow.svelte';
	import { onMount } from 'svelte';
	import { apiRequest } from '#lib/api/client.js';
	import { toastState } from '#lib/stores/toast.svelte.js';
	import type { Subject } from '#lib/types/api.js';
	import { getErrorMessage } from '#lib/utils/errors.js';
	import Button from '#lib/components/ui/Button.svelte';
	import ConfirmDialog from '#lib/components/ui/ConfirmDialog.svelte';
	import EmptyState from '#lib/components/ui/EmptyState.svelte';
	import Icon from '#lib/components/ui/Icon.svelte';
	import Input from '#lib/components/ui/Input.svelte';
	import Modal from '#lib/components/ui/Modal.svelte';
	import PageHead from '#lib/components/ui/PageHead.svelte';
	import RowMenu from '#lib/components/ui/RowMenu.svelte';
	import SubjectMark from '#lib/components/ui/SubjectMark.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';

	let loading = $state(true);
	let loadError = $state('');
	let subjects = $state<Subject[]>([]);
	let kode = $state('');
	let nama = $state('');
	let creating = $state(false);
	let adding = $state(false);

	let editing = $state<Subject | null>(null);
	let editKode = $state('');
	let editNama = $state('');
	let savingEdit = $state(false);

	let toDelete = $state<Subject | null>(null);
	let deleting = $state(false);

	async function loadSubjects(): Promise<void> {
		loading = true;
		loadError = '';
		try {
			const res = await apiRequest<Subject[]>('/mapel');
			subjects = Array.isArray(res.data) ? res.data : [];
		} catch (err: unknown) {
			loadError = getErrorMessage(err, 'Gagal memuat mata pelajaran.');
		} finally {
			loading = false;
		}
	}

	async function handleCreate(e: SubmitEvent): Promise<void> {
		e.preventDefault();
		if (!kode.trim() || !nama.trim()) return;
		creating = true;
		try {
			await apiRequest('/mapel', {
				method: 'POST',
				body: { kode_mapel: kode.trim().toUpperCase(), nama_mapel: nama.trim() }
			});
			toastState.success(`Mata pelajaran ${nama.trim()} ditambahkan.`);
			kode = '';
			nama = '';
			adding = false;
			await loadSubjects();
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Gagal menambahkan mata pelajaran.'));
		} finally {
			creating = false;
		}
	}

	function openEdit(m: Subject): void {
		editing = m;
		editKode = m.kode_mapel;
		editNama = m.nama_mapel;
	}

	async function handleEdit(e: SubmitEvent): Promise<void> {
		e.preventDefault();
		if (!editing || !editKode.trim() || !editNama.trim()) return;
		savingEdit = true;
		try {
			await apiRequest(`/mapel/${editing.id}`, {
				method: 'PUT',
				body: { kode_mapel: editKode.trim().toUpperCase(), nama_mapel: editNama.trim() }
			});
			toastState.success(`Mata pelajaran ${editNama.trim()} diperbarui.`);
			editing = null;
			await loadSubjects();
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Gagal memperbarui mata pelajaran.'));
		} finally {
			savingEdit = false;
		}
	}

	async function confirmDelete(): Promise<void> {
		if (!toDelete) return;
		deleting = true;
		try {
			await apiRequest(`/mapel/${toDelete.id}`, { method: 'DELETE' });
			toastState.success(`Mata pelajaran ${toDelete.nama_mapel} dinonaktifkan.`);
			toDelete = null;
			await loadSubjects();
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Gagal menonaktifkan mata pelajaran.'));
		} finally {
			deleting = false;
		}
	}

	onMount(() => {
		void loadSubjects();
	});
</script>

<svelte:head>
	<title>Mata pelajaran | Aether CBT</title>
</svelte:head>

<div class="flex flex-col gap-6">
	<PageHead title="Mata pelajaran">
		<Button onclick={() => (adding = true)}><Icon name="plus" size={16} /> Tambah mata pelajaran</Button>
	</PageHead>

	<section class="card overflow-hidden">
		{#if loading}
			<Spinner label="Memuat mata pelajaran…" />
		{:else if loadError}
			<LoadIssue message={loadError} retry={loadSubjects} />
		{:else if subjects.length === 0}
			<EmptyState icon="book" title="Belum ada mata pelajaran" />
		{:else}
			<PageWindow items={subjects} unit="mata pelajaran" placeholder="Cari mata pelajaran"
				searchText={(row) => [row.kode_mapel, row.nama_mapel].join(' ')}>
				{#snippet children(visible)}
						<table aria-label="Daftar mata pelajaran" class="w-full border-collapse text-left">
							<thead><tr class="border-b border-[var(--border-default)]">
								<th scope="col" class="py-2.5">Mata pelajaran</th>
								<th scope="col" class="py-2.5">Kode</th>
								<th scope="col" class="py-2.5">Kelas</th>
								<th scope="col" class="w-14 py-2.5"><span class="sr-only">Tindakan</span></th>
							</tr></thead>
							<tbody class="divide-y divide-[var(--border-default)]">
								{#each visible as m (m.id)}
									<tr class="ui-transition hover:bg-[var(--bg-canvas)]">
										<td class="py-2.5">
											<div class="keep flex items-center gap-3">
												<SubjectMark name={m.nama_mapel} />
												<span class="t-body min-w-0 font-medium">{m.nama_mapel}</span>
											</div>
										</td>
										<td data-label="Kode" class="t-sm py-3 text-[var(--text-secondary)]">{m.kode_mapel || 'Belum diisi'}</td>
										<td data-label="Kelas" class="t-sm py-3">
											{#if m.unlinked_class_count === 0}
												<span class="text-[var(--text-secondary)]">Sudah di semua kelas</span>
											{:else}
												<a href="/admin/classes" class="font-medium text-[var(--accent)] hover:underline">
													{m.unlinked_class_count == null ? 'Lihat kelas' : `${m.unlinked_class_count} kelas belum memakai`}
												</a>
											{/if}
										</td>
										<td class="row-menu py-2 text-right">
											<RowMenu label={m.nama_mapel} actions={[
												{ label: 'Ubah', icon: 'edit', onselect: () => openEdit(m) },
												{ label: 'Nonaktifkan', icon: 'ban', danger: true, onselect: () => (toDelete = m) }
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

<Modal bind:open={adding} title="Tambah mata pelajaran" size="sm">
	<form id="add-mapel-form" onsubmit={handleCreate} class="flex flex-col gap-4">
		<Input label="Nama mata pelajaran" bind:value={nama} placeholder="Contoh: Matematika Wajib" required />
		<Input label="Kode" bind:value={kode} placeholder="Contoh: MTK" required />
	</form>
	{#snippet footer()}
		<Button variant="secondary" onclick={() => (adding = false)}>Batal</Button>
		<Button type="submit" form="add-mapel-form" loading={creating}>Simpan mata pelajaran</Button>
	{/snippet}
</Modal>

<Modal open={editing !== null} onclose={() => (editing = null)} title="Ubah mata pelajaran" size="sm">
	<form id="edit-mapel-form" onsubmit={handleEdit} class="flex flex-col gap-4">
		<Input label="Kode" bind:value={editKode} required />
		<Input label="Nama mata pelajaran" bind:value={editNama} required />
	</form>
	{#snippet footer()}
		<Button variant="secondary" onclick={() => (editing = null)}>Batal</Button>
		<Button type="submit" form="edit-mapel-form" variant="primary" loading={savingEdit}>Simpan perubahan</Button>
	{/snippet}
</Modal>

<ConfirmDialog
	open={toDelete !== null}
	title="Nonaktifkan mata pelajaran?"
	message={`Mata pelajaran ${toDelete?.nama_mapel ?? ''} akan dinonaktifkan dari daftar aktif.`}
	confirmLabel="Nonaktifkan"
	loading={deleting}
	onconfirm={confirmDelete}
	oncancel={() => (toDelete = null)}
/>
