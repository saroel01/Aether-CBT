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
	import LinkButton from '#lib/components/ui/LinkButton.svelte';
	import Modal from '#lib/components/ui/Modal.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';

	let loading = $state(true);
	let loadError = $state('');
	let subjects = $state<Subject[]>([]);
	let kode = $state('');
	let nama = $state('');
	let creating = $state(false);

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
	<title>Mata Pelajaran | Aether CBT</title>
</svelte:head>

<div class="flex flex-col gap-6">
	<div class="flex flex-wrap items-end justify-between gap-4">
		<div>
			<h1 class="t-section text-[var(--text-primary)]">Mata pelajaran</h1>
		</div>
		<LinkButton href="/admin/classes" variant="secondary" size="sm">
			<span>Atur kurikulum</span>
			<Icon name="arrow-right" size={15} />
		</LinkButton>
	</div>

	<form
		onsubmit={handleCreate}
		class="grid grid-cols-1 gap-4 rounded-xl border border-[var(--border-default)] bg-[var(--bg-surface)] p-5 sm:grid-cols-12 sm:items-end"
	>
		<div class="sm:col-span-3">
			<Input label="Kode" bind:value={kode} placeholder="Contoh: MTK" required />
		</div>
		<div class="sm:col-span-6">
			<Input label="Nama mata pelajaran" bind:value={nama} placeholder="Contoh: Matematika Wajib" required />
		</div>
		<div class="sm:col-span-3">
			<Button type="submit" variant="primary" fullWidth loading={creating}>
				<Icon name="plus" size={16} />
				<span>Tambah mapel</span>
			</Button>
		</div>
	</form>

	<section class="overflow-hidden rounded-xl border border-[var(--border-default)] bg-[var(--bg-surface)]">
		{#if loading}
			<Spinner label="Memuat mata pelajaran..." />
		{:else if loadError}
			<LoadIssue message={loadError} retry={loadSubjects} />
		{:else if subjects.length === 0}
			<EmptyState icon="book" title="Belum ada mata pelajaran" description="Tambahkan mata pelajaran pertama di atas." />
		{:else}
			<PageWindow items={subjects} unit="mata pelajaran"
				placeholder="Cari kode atau mata pelajaran"
				searchText={(row) => [row.kode_mapel, row.nama_mapel].join(' ')}>
				{#snippet children(visible)}
					<div class="overflow-x-auto">
						<table aria-label="Daftar mata pelajaran" class="w-full border-collapse text-left">
							<thead>
								<tr class="border-b border-[var(--border-default)] bg-[var(--bg-subtle)]/50 text-[var(--text-muted)]">
									<th scope="col" class="t-sm px-5 py-2.5 font-medium">Kode</th>
									<th scope="col" class="t-sm px-4 py-2.5 font-medium">Nama mata pelajaran</th>
									<th scope="col" class="t-sm px-4 py-2.5 font-medium">Pemetaan kelas</th>
									<th scope="col" class="t-sm px-5 py-2.5 text-right font-medium">Tindakan</th>
								</tr>
							</thead>
							<tbody class="divide-y divide-[var(--border-default)]">
								{#each visible as m (m.id)}
									<tr class="ui-transition hover:bg-[var(--bg-subtle)]/45">
										<td data-label="Kode" class="t-dense px-5 py-2.5 font-semibold text-[var(--accent)]">{m.kode_mapel}</td>
										<td data-label="Nama mata pelajaran" class="t-dense px-4 py-2.5 text-[var(--text-primary)]">{m.nama_mapel}</td>
										<td data-label="Pemetaan kelas" class="t-dense px-4 py-2.5">
											{#if m.unlinked_class_count == null}
												<a href="/admin/classes" class="text-[var(--accent)] hover:underline">Lihat kurikulum</a>
											{:else if m.unlinked_class_count > 0}
												<a href="/admin/classes" class="text-[var(--accent)] hover:underline">
													Belum dipilih di {m.unlinked_class_count} kelas
												</a>
											{:else}
												<span class="text-[var(--text-muted)]">Tidak ada kelas tertunda</span>
											{/if}
										</td>
										<td class="px-5 py-2.5 text-right">
											<div class="inline-flex items-center gap-1.5">
												<Button variant="ghost" size="sm" onclick={() => openEdit(m)}>Ubah</Button>
												<Button variant="ghost" size="sm" onclick={() => (toDelete = m)}>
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
