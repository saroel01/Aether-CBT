<script lang="ts">
	import LoadIssue from '#lib/components/admin/LoadIssue.svelte';
	import PageWindow from '#lib/components/admin/PageWindow.svelte';
	import { onMount } from 'svelte';
	import { apiRequest } from '#lib/api/client.js';
	import { toastState } from '#lib/stores/toast.svelte.js';
	import type { ClassRoom, Subject } from '#lib/types/api.js';
	import { getErrorMessage } from '#lib/utils/errors.js';
	import Button from '#lib/components/ui/Button.svelte';
	import ConfirmDialog from '#lib/components/ui/ConfirmDialog.svelte';
	import EmptyState from '#lib/components/ui/EmptyState.svelte';
	import Icon from '#lib/components/ui/Icon.svelte';
	import Input from '#lib/components/ui/Input.svelte';
	import LinkButton from '#lib/components/ui/LinkButton.svelte';
	import Modal from '#lib/components/ui/Modal.svelte';
	import Select, { type SelectOption } from '#lib/components/ui/Select.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';

	const tingkatOptions: ReadonlyArray<SelectOption<string>> = [
		{ value: '', label: 'Belum diatur' },
		{ value: 'X', label: 'X' },
		{ value: 'XI', label: 'XI' },
		{ value: 'XII', label: 'XII' }
	];

	let loading = $state(true);
	let loadError = $state('');
	let classes = $state<ClassRoom[]>([]);
	let subjects = $state<Subject[]>([]);
	let newClassName = $state('');
	let creating = $state(false);

	let selectedClass = $state<ClassRoom | null>(null);
	let linkedMapelIds = $state<Set<number>>(new Set());
	let curriculumError = $state('');
	let loadingLinks = $state(false);
	let togglingMapelId = $state<number | null>(null);

	let editingClass = $state<ClassRoom | null>(null);
	let editClassName = $state('');
	let editClassTingkat = $state('');
	let savingEdit = $state(false);

	let classToDelete = $state<ClassRoom | null>(null);
	let deleting = $state(false);

	async function loadData(): Promise<void> {
		loading = true;
		loadError = '';
		try {
			const [clRes, mpRes] = await Promise.all([
				apiRequest<ClassRoom[]>('/classes'),
				apiRequest<Subject[]>('/mapel')
			]);
			classes = Array.isArray(clRes.data) ? clRes.data : [];
			subjects = Array.isArray(mpRes.data) ? mpRes.data : [];
		} catch (err: unknown) {
			loadError = getErrorMessage(err, 'Gagal memuat data kelas.');
		} finally {
			loading = false;
		}
	}

	async function handleCreate(e: SubmitEvent): Promise<void> {
		e.preventDefault();
		if (!newClassName.trim()) return;
		creating = true;
		try {
			await apiRequest('/classes', { method: 'POST', body: { nama_kelas: newClassName.trim() } });
			toastState.success(`Kelas ${newClassName.trim()} ditambahkan.`);
			newClassName = '';
			await loadData();
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Gagal menambahkan kelas.'));
		} finally {
			creating = false;
		}
	}

	function openEdit(c: ClassRoom): void {
		editingClass = c;
		editClassName = c.nama_kelas;
		editClassTingkat = c.tingkat ?? '';
	}

	async function handleEdit(e: SubmitEvent): Promise<void> {
		e.preventDefault();
		if (!editingClass || !editClassName.trim()) return;
		savingEdit = true;
		try {
			await apiRequest(`/classes/${editingClass.id}`, {
				method: 'PUT',
				body: {
					nama_kelas: editClassName.trim(),
					tingkat: editClassTingkat
				}
			});
			toastState.success(`Kelas ${editClassName.trim()} diperbarui.`);
			if (selectedClass?.id === editingClass.id) {
				selectedClass = { ...selectedClass, nama_kelas: editClassName.trim(), tingkat: editClassTingkat || null };
			}
			editingClass = null;
			await loadData();
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Gagal memperbarui kelas.'));
		} finally {
			savingEdit = false;
		}
	}

	async function updateTingkat(c: ClassRoom, tingkat: string): Promise<void> {
		try {
			await apiRequest(`/classes/${c.id}/tingkat`, {
				method: 'PUT',
				body: { tingkat }
			});
			classes = classes.map((item) => (item.id === c.id ? { ...item, tingkat } : item));
			toastState.success(`Tingkat kelas ${c.nama_kelas} diubah ke ${tingkat || 'Belum diatur'}.`);
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Gagal mengubah tingkat kelas.'));
		}
	}

	async function selectClass(c: ClassRoom): Promise<void> {
		selectedClass = c;
		curriculumError = '';
		linkedMapelIds = new Set();
		loadingLinks = true;
		try {
			const res = await apiRequest<Subject[]>(`/admin/curriculum/class/${c.id}`);
			if (selectedClass?.id !== c.id) return;
			const list = Array.isArray(res.data) ? res.data : [];
			linkedMapelIds = new Set(list.map((m) => m.id));
		} catch (err: unknown) {
			if (selectedClass?.id === c.id) curriculumError = getErrorMessage(err, 'Kurikulum belum dapat dimuat.');
		} finally {
			if (selectedClass?.id === c.id) loadingLinks = false;
		}
	}

	async function toggleSubject(m: Subject): Promise<void> {
		if (!selectedClass || togglingMapelId !== null) return;
		const classId = selectedClass.id;
		togglingMapelId = m.id;
		const linked = linkedMapelIds.has(m.id);
		try {
			await apiRequest(linked ? '/admin/curriculum/unlink' : '/admin/curriculum/link', {
				method: 'POST',
				body: { kelas_id: selectedClass.id, mapel_id: m.id }
			});
			if (selectedClass?.id !== classId) return;
			const next = new Set(linkedMapelIds);
			if (linked) next.delete(m.id);
			else next.add(m.id);
			linkedMapelIds = next;
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Gagal memperbarui kurikulum kelas.'));
		} finally {
			togglingMapelId = null;
		}
	}

	async function confirmDelete(): Promise<void> {
		if (!classToDelete) return;
		deleting = true;
		try {
			await apiRequest(`/classes/${classToDelete.id}`, { method: 'DELETE' });
			if (selectedClass?.id === classToDelete.id) selectedClass = null;
			toastState.success(`Kelas ${classToDelete.nama_kelas} dinonaktifkan.`);
			classToDelete = null;
			await loadData();
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Gagal menonaktifkan kelas.'));
		} finally {
			deleting = false;
		}
	}

	onMount(() => {
		void loadData();
	});
</script>

<svelte:head>
	<title>Kelas dan Kurikulum | Aether CBT</title>
</svelte:head>

<div class="flex flex-col gap-6">
	<div>
		<h1 class="t-section text-[var(--text-primary)]">Kelas dan kurikulum</h1>
	</div>

	<form
		onsubmit={handleCreate}
		class="flex flex-col gap-3 rounded-xl border border-[var(--border-default)] bg-[var(--bg-surface)] p-5 sm:flex-row sm:items-end"
	>
		<div class="flex-1">
			<Input label="Nama kelas baru" bind:value={newClassName} placeholder="Contoh: XII IPA 1" required />
		</div>
		<Button type="submit" variant="primary" loading={creating}>
			<Icon name="plus" size={16} />
			<span>Tambah kelas</span>
		</Button>
	</form>

	<section class="overflow-hidden rounded-xl border border-[var(--border-default)] bg-[var(--bg-surface)]">
		{#if loading}
			<Spinner label="Memuat daftar kelas..." />
		{:else if loadError}
			<LoadIssue message={loadError} retry={loadData} />
		{:else if classes.length === 0}
			<EmptyState icon="layers" title="Belum ada kelas" description="Tambahkan kelas pertama menggunakan formulir di atas." />
		{:else}
			<PageWindow items={classes} unit="kelas"
				placeholder="Cari kelas"
				searchText={(row) => [row.nama_kelas, row.tingkat].join(' ')}>
				{#snippet children(visible)}
					<div class="overflow-x-auto">
						<table aria-label="Daftar kelas" class="w-full border-collapse text-left">
							<thead>
								<tr class="border-b border-[var(--border-default)] bg-[var(--bg-subtle)]/50 text-[var(--text-muted)]">
									<th scope="col" class="t-sm px-5 py-2.5 font-medium">Nama kelas</th>
									<th scope="col" class="t-sm px-4 py-2.5 font-medium">Tingkat</th>
									<th scope="col" class="t-sm px-5 py-2.5 text-right font-medium">Tindakan</th>
								</tr>
							</thead>
							<tbody class="divide-y divide-[var(--border-default)]">
								{#each visible as c (c.id)}
									{@const isSelected = selectedClass?.id === c.id}
									<tr class="ui-transition {isSelected ? 'bg-[var(--accent-soft)]/50' : 'hover:bg-[var(--bg-subtle)]/45'}">
										<td data-label="Nama kelas" class="px-5 py-2.5">
											{c.nama_kelas}
										</td>
										<td data-label="Tingkat" class="px-4 py-2.5">
											<Select
												size="sm"
												class="w-36"
												ariaLabel={`Tingkat kelas ${c.nama_kelas}`}
												options={tingkatOptions}
												value={c.tingkat ?? ''}
												onchange={(next) => void updateTingkat(c, next)}
											/>
										</td>
										<td class="px-5 py-2.5 text-right">
											<div class="inline-flex items-center gap-1">
												<Button variant="secondary" size="sm" onclick={() => void selectClass(c)}>Kurikulum</Button>
												<Button variant="ghost" size="sm" onclick={() => openEdit(c)}>Ubah</Button>
												<Button variant="ghost" size="sm" onclick={() => (classToDelete = c)}>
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

<Modal open={selectedClass !== null} onclose={() => (selectedClass = null)}
	title={`Kurikulum ${selectedClass?.nama_kelas ?? ''}`} size="md">
	{#if loadingLinks}
		<Spinner label="Memuat kurikulum..." />
	{:else if curriculumError}
		<LoadIssue message={curriculumError} retry={() => selectedClass && selectClass(selectedClass)} />
	{:else if subjects.length === 0}
		<div class="mt-3 flex flex-col items-start gap-3">
			<p class="t-sm text-[var(--text-muted)]">Belum ada mata pelajaran terdaftar.</p>
			<LinkButton href="/admin/mapel" variant="secondary" size="sm">
				<span>Tambah mata pelajaran</span>
				<Icon name="arrow-right" size={14} />
			</LinkButton>
		</div>
	{:else}
		<p class="t-sm text-[var(--text-secondary)]">{linkedMapelIds.size} mata pelajaran dipilih. Perubahan langsung tersimpan.</p>
		<div class="mt-4 divide-y divide-[var(--border-default)] border-t border-[var(--border-default)]">
			{#each subjects as m (m.id)}
				{@const linked = linkedMapelIds.has(m.id)}
				<label class="flex cursor-pointer items-center justify-between gap-3 py-3">
					<div>
						<div class="t-sm font-medium text-[var(--text-primary)]">{m.nama_mapel}</div>
						<div class="t-dense text-[var(--text-muted)]">{m.kode_mapel}</div>
					</div>
					<input
						type="checkbox"
						checked={linked}
						disabled={togglingMapelId !== null}
						onchange={(event) => { event.currentTarget.checked = linked; void toggleSubject(m); }}
						class="h-4 w-4 accent-[var(--accent)]"
					/>
				</label>
			{/each}
		</div>
	{/if}
	{#snippet footer()}
		<Button variant="secondary" disabled={togglingMapelId !== null} onclick={() => (selectedClass = null)}>Selesai</Button>
	{/snippet}
</Modal>

<Modal open={editingClass !== null} onclose={() => (editingClass = null)} title="Ubah kelas" size="sm">
	<form id="edit-class-form" onsubmit={handleEdit} class="flex flex-col gap-4">
		<Input label="Nama kelas" bind:value={editClassName} required />
		<Select label="Tingkat kelas" options={tingkatOptions} bind:value={editClassTingkat} />
	</form>
	{#snippet footer()}
		<Button variant="secondary" onclick={() => (editingClass = null)}>Batal</Button>
		<Button type="submit" form="edit-class-form" variant="primary" loading={savingEdit}>Simpan perubahan</Button>
	{/snippet}
</Modal>

<ConfirmDialog
	open={classToDelete !== null}
	title="Nonaktifkan kelas?"
	message={`Kelas ${classToDelete?.nama_kelas ?? ''} akan dinonaktifkan dari daftar aktif.`}
	confirmLabel="Nonaktifkan"
	loading={deleting}
	onconfirm={confirmDelete}
	oncancel={() => (classToDelete = null)}
/>
