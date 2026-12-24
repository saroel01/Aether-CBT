<script lang="ts">
	import LoadIssue from '#lib/components/admin/LoadIssue.svelte';
	import PageWindow from '#lib/components/admin/PageWindow.svelte';
	import { onMount } from 'svelte';
	import { apiRequest } from '#lib/api/client.js';
	import { toastState } from '#lib/stores/toast.svelte.js';
	import type { ClassRoom, Student, Subject } from '#lib/types/api.js';
	import { getErrorMessage } from '#lib/utils/errors.js';
	import Button from '#lib/components/ui/Button.svelte';
	import ConfirmDialog from '#lib/components/ui/ConfirmDialog.svelte';
	import EmptyState from '#lib/components/ui/EmptyState.svelte';
	import Icon from '#lib/components/ui/Icon.svelte';
	import Input from '#lib/components/ui/Input.svelte';
	import LinkButton from '#lib/components/ui/LinkButton.svelte';
	import Modal from '#lib/components/ui/Modal.svelte';
	import Select, { type SelectOption } from '#lib/components/ui/Select.svelte';
	import PageHead from '#lib/components/ui/PageHead.svelte';
	import RowMenu from '#lib/components/ui/RowMenu.svelte';
	import SubjectMark from '#lib/components/ui/SubjectMark.svelte';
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
	let adding = $state(false);
	let students = $state<Student[]>([]);
	const sizes = $derived(students.reduce((map, s) => map.set(s.kelas_id, (map.get(s.kelas_id) ?? 0) + 1), new Map<number, number>()));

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
			const [clRes, mpRes, stRes] = await Promise.all([
				apiRequest<ClassRoom[]>('/classes'),
				apiRequest<Subject[]>('/mapel'),
				apiRequest<Student[]>('/students')
			]);
			classes = Array.isArray(clRes.data) ? clRes.data : [];
			students = Array.isArray(stRes.data) ? stRes.data : [];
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
			adding = false;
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
			if (selectedClass?.id === c.id) curriculumError = getErrorMessage(err, 'Mata pelajaran kelas belum dapat dimuat.');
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
			toastState.error(getErrorMessage(err, 'Mata pelajaran kelas belum tersimpan.'));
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
	<title>Kelas | Aether CBT</title>
</svelte:head>

<div class="flex flex-col gap-6">
	<PageHead title="Kelas">
		<Button onclick={() => (adding = true)}><Icon name="plus" size={16} /> Tambah kelas</Button>
	</PageHead>

	<section class="card overflow-hidden">
		{#if loading}
			<Spinner label="Memuat kelas…" />
		{:else if loadError}
			<LoadIssue message={loadError} retry={loadData} />
		{:else if classes.length === 0}
			<EmptyState icon="classroom" title="Belum ada kelas" />
		{:else}
			<PageWindow items={classes} unit="kelas" placeholder="Cari kelas"
				searchText={(row) => [row.nama_kelas, row.tingkat].join(' ')}>
				{#snippet children(visible)}
						<table aria-label="Daftar kelas" class="w-full border-collapse text-left">
							<thead><tr class="border-b border-[var(--border-default)]">
								<th scope="col" class="py-2.5">Kelas</th>
								<th scope="col" class="py-2.5">Tingkat</th>
								<th scope="col" class="py-2.5">Siswa</th>
								<th scope="col" class="py-2.5">Mata pelajaran</th>
								<th scope="col" class="w-14 py-2.5"><span class="sr-only">Tindakan</span></th>
							</tr></thead>
							<tbody class="divide-y divide-[var(--border-default)]">
								{#each visible as c (c.id)}
									<tr class="ui-transition hover:bg-[var(--bg-canvas)]">
										<td class="t-body py-3 font-medium">{c.nama_kelas}</td>
										<td data-label="Tingkat" class="t-sm py-3 text-[var(--text-secondary)]">{c.tingkat || 'Belum diatur'}</td>
										<td data-label="Siswa" class="t-sm tabular py-3 text-[var(--text-secondary)]">{sizes.get(c.id) ?? 0}</td>
										<td class="py-2" data-label="Mata pelajaran"><Button variant="secondary" size="sm" onclick={() => void selectClass(c)}>Atur mapel</Button></td>
										<td class="row-menu py-2 text-right">
											<RowMenu label={c.nama_kelas} actions={[
												{ label: 'Ubah kelas', icon: 'edit', onselect: () => openEdit(c) },
												{ label: 'Nonaktifkan', icon: 'ban', danger: true, onselect: () => (classToDelete = c) }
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

<Modal bind:open={adding} title="Tambah kelas" size="sm">
	<form id="add-class-form" onsubmit={handleCreate}>
		<Input label="Nama kelas" bind:value={newClassName} placeholder="Contoh: XII IPA 1" required />
	</form>
	{#snippet footer()}
		<Button variant="secondary" onclick={() => (adding = false)}>Batal</Button>
		<Button type="submit" form="add-class-form" loading={creating} disabled={!newClassName.trim()}>Simpan kelas</Button>
	{/snippet}
</Modal>

<Modal open={selectedClass !== null} onclose={() => (selectedClass = null)}
	title={`Mata pelajaran ${selectedClass?.nama_kelas ?? ''}`} size="md">
	{#if loadingLinks}
		<Spinner label="Memuat mata pelajaran…" />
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
				<label class="flex cursor-pointer items-center justify-between gap-3 py-2.5">
					<span class="flex min-w-0 items-center gap-3">
						<SubjectMark name={m.nama_mapel} />
						<span class="t-body min-w-0">{m.nama_mapel}</span>
					</span>
					<input
						type="checkbox"
						checked={linked}
						disabled={togglingMapelId !== null}
						onchange={(event) => { event.currentTarget.checked = linked; void toggleSubject(m); }}
						class="size-5 shrink-0 accent-[var(--accent)]"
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
