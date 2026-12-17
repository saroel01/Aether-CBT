<script lang="ts">
	import LoadIssue from '#lib/components/admin/LoadIssue.svelte';
	import PageWindow from '#lib/components/admin/PageWindow.svelte';
	import { onMount } from 'svelte';
	import { apiDownloadBlob, apiRequest } from '#lib/api/client.js';
	import { toastState } from '#lib/stores/toast.svelte.js';
	import type { ClassRoom, CSVImportResult, CSVImportRowError, ExamRoom, Student } from '#lib/types/api.js';
	import { ApiError, getErrorMessage } from '#lib/utils/errors.js';
	import Button from '#lib/components/ui/Button.svelte';
	import ConfirmDialog from '#lib/components/ui/ConfirmDialog.svelte';
	import EmptyState from '#lib/components/ui/EmptyState.svelte';
	import Icon from '#lib/components/ui/Icon.svelte';
	import Input from '#lib/components/ui/Input.svelte';
	import LinkButton from '#lib/components/ui/LinkButton.svelte';
	import Modal from '#lib/components/ui/Modal.svelte';
	import PasswordField from '#lib/components/ui/PasswordField.svelte';
	import Select, { type SelectOption } from '#lib/components/ui/Select.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';

	let loading = $state(true);
	let loadError = $state('');
	let showInactive = $state(false);
	let studentToRestore = $state<Student | null>(null);
	let restoring = $state(false);
	let students = $state<Student[]>([]);
	let classes = $state<ClassRoom[]>([]);
	let rooms = $state<ExamRoom[]>([]);

	let showAddModal = $state(false);
	let newNoId = $state('');
	let newName = $state('');
	let newPassword = $state('');
	let newKelasId = $state<number>(0);
	let newRuangId = $state<number>(0);
	let newGender = $state<'L' | 'P'>('L');
	let createLoading = $state(false);

	let editingStudent = $state<Student | null>(null);
	let editNoId = $state('');
	let editName = $state('');
	let editPassword = $state('');
	let editKelasId = $state<number>(0);
	let editRuangId = $state<number>(0);
	let editGender = $state<'' | 'L' | 'P'>('');
	let editLoading = $state(false);

	let showCsvModal = $state(false);
	let csvFile = $state<File | null>(null);
	let importLoading = $state(false);
	let downloadingTemplate = $state(false);
	let csvErrors = $state<CSVImportRowError[]>([]);

	let studentToDelete = $state<Student | null>(null);
	let deleteLoading = $state(false);

	const classMap = $derived(new Map(classes.map((c) => [c.id, c.nama_kelas])));
	const roomMap = $derived(new Map(rooms.map((r) => [r.id, r.nama_ruang])));

	const genderOptions: ReadonlyArray<SelectOption<'L' | 'P'>> = [
		{ value: 'L', label: 'Laki-laki' },
		{ value: 'P', label: 'Perempuan' }
	];

	const editGenderOptions: ReadonlyArray<SelectOption<'' | 'L' | 'P'>> = [
		{ value: '', label: 'Tetap seperti sebelumnya' },
		{ value: 'L', label: 'Laki-laki' },
		{ value: 'P', label: 'Perempuan' }
	];

	const classOptions = $derived<ReadonlyArray<SelectOption<number>>>([
		{ value: 0, label: 'Belum ditentukan' },
		...classes.map((c) => ({ value: c.id, label: c.nama_kelas }))
	]);

	const roomOptions = $derived<ReadonlyArray<SelectOption<number>>>([
		{ value: 0, label: 'Belum ditentukan' },
		...rooms.map((r) => ({ value: r.id, label: r.nama_ruang }))
	]);


	async function loadAll(): Promise<void> {
		loading = true;
		loadError = '';
		try {
			const [stRes, clRes, rmRes] = await Promise.all([
				apiRequest<Student[]>(showInactive ? '/students?status=nonaktif' : '/students'),
				apiRequest<ClassRoom[]>('/classes'),
				apiRequest<ExamRoom[]>('/rooms')
			]);
			students = Array.isArray(stRes.data) ? stRes.data : [];
			classes = Array.isArray(clRes.data) ? clRes.data : [];
			rooms = Array.isArray(rmRes.data) ? rmRes.data : [];
			if (newKelasId === 0 && classes[0]) newKelasId = classes[0].id;
			if (newRuangId === 0 && rooms[0]) newRuangId = rooms[0].id;
		} catch (err: unknown) {
			loadError = getErrorMessage(err, 'Gagal memuat data peserta.');
		} finally {
			loading = false;
		}
	}

	async function handleCreate(e: SubmitEvent): Promise<void> {
		e.preventDefault();
		if (!newNoId.trim() || !newName.trim() || newPassword.length < 6) {
			toastState.error('Nomor peserta, nama lengkap, dan kata sandi minimal 6 karakter wajib diisi.');
			return;
		}
		createLoading = true;
		try {
			await apiRequest('/students', {
				method: 'POST',
				body: {
					no_id: newNoId.trim(),
					nama_peserta: newName.trim(),
					password: newPassword,
					kelas_id: newKelasId > 0 ? newKelasId : null,
					ruang_id: newRuangId > 0 ? newRuangId : null,
					jenis_kelamin: newGender
				}
			});
			toastState.success(`Peserta ${newName.trim()} berhasil ditambahkan.`);
			showAddModal = false;
			newNoId = '';
			newName = '';
			newPassword = '';
			await loadAll();
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Gagal menambahkan peserta.'));
		} finally {
			createLoading = false;
		}
	}

	function openEdit(s: Student): void {
		editingStudent = s;
		editNoId = s.no_id;
		editName = s.nama_peserta;
		editPassword = '';
		editKelasId = s.kelas_id ?? 0;
		editRuangId = s.ruang_id ?? 0;
		editGender = s.jenis_kelamin ?? '';
	}

	async function handleEdit(e: SubmitEvent): Promise<void> {
		e.preventDefault();
		if (!editingStudent || !editNoId.trim() || !editName.trim()) return;
		if (editPassword && editPassword.length < 6) {
			toastState.error('Kata sandi baru peserta minimal 6 karakter.');
			return;
		}
		editLoading = true;
		try {
			await apiRequest(`/students/${editingStudent.id}`, {
				method: 'PUT',
				body: {
					no_id: editNoId.trim(),
					nama_peserta: editName.trim(),
					password: editPassword,
					kelas_id: editKelasId > 0 ? editKelasId : null,
					ruang_id: editRuangId > 0 ? editRuangId : null,
					jenis_kelamin: editGender
				}
			});
			toastState.success(`Data peserta ${editName.trim()} berhasil diperbarui.`);
			editingStudent = null;
			await loadAll();
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Gagal memperbarui data peserta.'));
		} finally {
			editLoading = false;
		}
	}

	function onCsvSelect(e: Event): void {
		const input = e.currentTarget as HTMLInputElement;
		csvFile = input.files?.[0] ?? null;
		csvErrors = [];
	}

	async function downloadTemplate(): Promise<void> {
		downloadingTemplate = true;
		try {
			await apiDownloadBlob('/admin/students/import-template', 'contoh_impor_peserta.csv');
			toastState.success('Berkas contoh CSV berhasil diunduh.');
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Gagal mengunduh berkas contoh CSV.'));
		} finally {
			downloadingTemplate = false;
		}
	}

	async function handleImportCsv(e: SubmitEvent): Promise<void> {
		e.preventDefault();
		if (!csvFile) {
			toastState.error('Pilih berkas CSV terlebih dahulu.');
			return;
		}
		importLoading = true;
		csvErrors = [];
		try {
			const fd = new FormData();
			fd.append('file', csvFile);
			const res = await apiRequest<CSVImportResult>('/admin/students/import-csv', {
				method: 'POST',
				body: fd,
				timeoutMs: 60_000
			});
			toastState.success(`Berhasil mengimpor ${res.data.imported} data peserta.`);
			showCsvModal = false;
			csvFile = null;
			await loadAll();
		} catch (err: unknown) {
			if (err instanceof ApiError && typeof err.data === 'object' && err.data !== null) {
				const payload = err.data as { errors?: unknown };
				if (Array.isArray(payload.errors)) {
					csvErrors = payload.errors as CSVImportRowError[];
				}
			}
			toastState.error(getErrorMessage(err, 'Gagal mengimpor berkas CSV.'));
		} finally {
			importLoading = false;
		}
	}

	async function chooseVisibility(inactive: boolean): Promise<void> {
		showInactive = inactive;
		await loadAll();
	}

	async function confirmRestore(): Promise<void> {
		if (!studentToRestore || restoring) return;
		restoring = true;
		try {
			await apiRequest(`/students/${studentToRestore.id}/restore`, { method: 'POST' });
			toastState.success(`Peserta ${studentToRestore.nama_peserta} dipulihkan.`);
			studentToRestore = null;
			await loadAll();
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Peserta belum dapat dipulihkan.'));
		} finally {
			restoring = false;
		}
	}

	async function confirmDelete(): Promise<void> {
		if (!studentToDelete) return;
		deleteLoading = true;
		try {
			await apiRequest(`/students/${studentToDelete.id}`, { method: 'DELETE' });
			toastState.success(`Peserta ${studentToDelete.nama_peserta} telah dinonaktifkan.`);
			studentToDelete = null;
			await loadAll();
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Gagal menonaktifkan peserta.'));
		} finally {
			deleteLoading = false;
		}
	}

	onMount(() => {
		void loadAll();
	});
</script>

<svelte:head>
	<title>Peserta Ujian | Aether CBT</title>
</svelte:head>

<div class="flex flex-col gap-6">
	<div class="flex flex-wrap items-end justify-between gap-4">
		<div>
			<h1 class="t-section text-[var(--text-primary)]">Peserta ujian</h1>
		</div>
		<div class="flex flex-wrap items-center gap-2">
			{#if students.length > 0 && !showInactive}
				<LinkButton href="/admin/students/print-cards" target="_blank" variant="secondary" size="sm">
					<Icon name="printer" size={15} />
					<span>Cetak semua kartu</span>
				</LinkButton>
			{:else}
				<Button variant="secondary" size="sm" disabled title="Tambahkan peserta terlebih dahulu">
					<Icon name="printer" size={15} />
					<span>Cetak semua kartu</span>
				</Button>
			{/if}
			<Button variant="secondary" size="sm" onclick={() => { csvErrors = []; csvFile = null; showCsvModal = true; }}>
				<Icon name="upload" size={15} />
				<span>Impor CSV</span>
			</Button>
			<Button variant="primary" size="sm" disabled={loading || Boolean(loadError)} onclick={() => (showAddModal = true)}>
				<Icon name="plus" size={15} />
				<span>Tambah peserta</span>
			</Button>
		</div>
	</div>

	<div role="group" aria-label="Status peserta" class="flex flex-wrap gap-2">
		<Button size="sm" variant={!showInactive ? 'primary' : 'secondary'} aria-pressed={!showInactive}
			disabled={loading} onclick={() => void chooseVisibility(false)}>Aktif</Button>
		<Button size="sm" variant={showInactive ? 'primary' : 'secondary'} aria-pressed={showInactive}
			disabled={loading} onclick={() => void chooseVisibility(true)}>Nonaktif</Button>
	</div>
	<section class="overflow-hidden rounded-xl border border-[var(--border-default)] bg-[var(--bg-surface)]">
		{#if loading}
			<Spinner label="Memuat data peserta..." />
		{:else if loadError}
			<LoadIssue message={loadError} retry={loadAll} />
		{:else if students.length === 0}
			<EmptyState
				icon="users"
				title={showInactive ? "Tidak ada peserta nonaktif" : "Belum ada peserta"}
			/>
		{:else}
			<PageWindow items={students} unit="peserta"
				placeholder="Cari nomor, nama, kelas, atau ruang"
				searchText={(row) => [row.no_id, row.nama_peserta, classMap.get(row.kelas_id), roomMap.get(row.ruang_id)].join(' ')}>
				{#snippet children(visible)}
					<div class="overflow-x-auto">
						<table aria-label="Daftar peserta" class="w-full border-collapse text-left">
							<thead>
								<tr class="border-b border-[var(--border-default)] bg-[var(--bg-subtle)]/50 text-[var(--text-muted)]">
									<th scope="col" class="t-sm px-5 py-2.5 font-medium">No. peserta</th>
									<th scope="col" class="t-sm px-4 py-2.5 font-medium">Nama lengkap</th>
									<th scope="col" class="t-sm px-4 py-2.5 font-medium">Kelas</th>
									<th scope="col" class="t-sm px-4 py-2.5 font-medium">Ruang</th>
									<th scope="col" class="t-sm px-5 py-2.5 text-right font-medium">Tindakan</th>
								</tr>
							</thead>
							<tbody class="divide-y divide-[var(--border-default)]">
								{#each visible as s (s.id)}
									<tr class="ui-transition hover:bg-[var(--bg-subtle)]/45">
										<td data-label="No. peserta" class="t-dense tabular px-5 py-2.5 font-medium text-[var(--text-primary)]">{s.no_id}</td>
										<td data-label="Nama lengkap" class="t-dense px-4 py-2.5 text-[var(--text-primary)]">{s.nama_peserta}</td>
										<td data-label="Kelas" class="t-dense px-4 py-2.5 text-[var(--text-secondary)]">{classMap.get(s.kelas_id) ?? 'Belum diatur'}</td>
										<td data-label="Ruang" class="t-dense px-4 py-2.5 text-[var(--text-secondary)]">{roomMap.get(s.ruang_id) ?? 'Belum diatur'}</td>
										<td class="px-5 py-2.5 text-right">
											<div class="inline-flex items-center gap-1.5">
												{#if showInactive}
													<Button variant="secondary" size="sm" onclick={() => (studentToRestore = s)}>Pulihkan</Button>
												{:else}
													<Button variant="ghost" size="sm" onclick={() => openEdit(s)}>Ubah</Button>
													<Button variant="ghost" size="sm" onclick={() => (studentToDelete = s)}>
														<span class="text-[var(--status-danger)]">Nonaktifkan</span>
													</Button>
												{/if}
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

<Modal bind:open={showAddModal} title="Tambah peserta ujian" size="md">
	<form id="create-student-form" onsubmit={handleCreate} class="flex flex-col gap-4">
		<div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
			<Input label="Nomor peserta" bind:value={newNoId} placeholder="Contoh: 2026001" required />
			<Select label="Jenis kelamin" options={genderOptions} bind:value={newGender} />
		</div>

		<Input label="Nama lengkap" bind:value={newName} placeholder="Nama sesuai daftar hadir" required />

		<PasswordField
			label="Kata sandi peserta"
			bind:value={newPassword}
			placeholder="Minimal 6 karakter"
			minlength={6}
			required
		/>

		<div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
			<Select label="Kelas" options={classOptions} bind:value={newKelasId} />
			<Select label="Ruang ujian" options={roomOptions} bind:value={newRuangId} />
		</div>
	</form>
	{#snippet footer()}
		<Button variant="secondary" onclick={() => (showAddModal = false)}>Batal</Button>
		<Button type="submit" form="create-student-form" variant="primary" loading={createLoading}>
			Simpan peserta
		</Button>
	{/snippet}
</Modal>

<Modal open={editingStudent !== null} onclose={() => (editingStudent = null)} title="Ubah data peserta" size="md">
	<form id="edit-student-form" onsubmit={handleEdit} class="flex flex-col gap-4">
		<div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
			<Input label="Nomor peserta" bind:value={editNoId} required />
			<Select label="Jenis kelamin" options={editGenderOptions} bind:value={editGender} />
		</div>

		<Input label="Nama lengkap" bind:value={editName} required />

		<PasswordField
			label="Kata sandi baru (opsional)"
			bind:value={editPassword}
			placeholder="Minimal 6 karakter"
			minlength={6}
			hint="Kosongkan jika tidak ingin mengganti kata sandi peserta."
		/>

		<div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
			<Select label="Kelas" options={classOptions} bind:value={editKelasId} />
			<Select label="Ruang ujian" options={roomOptions} bind:value={editRuangId} />
		</div>
	</form>
	{#snippet footer()}
		<Button variant="secondary" onclick={() => (editingStudent = null)}>Batal</Button>
		<Button type="submit" form="edit-student-form" variant="primary" loading={editLoading}>
			Simpan perubahan
		</Button>
	{/snippet}
</Modal>

<Modal bind:open={showCsvModal} title="Impor peserta dari CSV" size="md">
	<form id="import-csv-form" onsubmit={handleImportCsv} class="flex flex-col gap-4">
		<div class="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-[var(--border-default)] bg-[var(--bg-subtle)]/50 px-4 py-3">
			<div class="min-w-0 flex-1">
				<p class="t-sm font-medium text-[var(--text-primary)]">Format kolom CSV</p>
				<p class="t-sm mt-0.5 text-[var(--text-secondary)]">
					Urutan: <code class="text-[var(--text-primary)]">no_id, nama_peserta, kelas, ruang, jenis_kelamin, password</code>.
					Gunakan <strong>nama kelas</strong> dan <strong>nama ruang</strong> yang sudah terdaftar (jenis kelamin: L atau P).
				</p>
			</div>
			<Button variant="secondary" size="sm" loading={downloadingTemplate} onclick={downloadTemplate}>
				<Icon name="download" size={14} />
				<span>Unduh contoh CSV</span>
			</Button>
		</div>

		<label class="flex cursor-pointer items-center justify-between gap-3 rounded-xl border border-dashed border-[var(--border-strong)] bg-[var(--bg-canvas)] px-4 py-3 hover:border-[var(--accent)]">
			<span class="t-sm truncate text-[var(--text-secondary)]">
				{csvFile ? csvFile.name : 'Belum ada berkas CSV dipilih'}
			</span>
			<span class="t-sm shrink-0 rounded-lg bg-[var(--accent)] px-3 py-1.5 font-medium text-[var(--accent-fg)]">
				Pilih berkas CSV
			</span>
			<input type="file" accept=".csv,text/csv" onchange={onCsvSelect} aria-label="Berkas peserta CSV" required class="sr-only" />
		</label>

		{#if csvErrors.length > 0}
			<div class="max-h-48 overflow-y-auto rounded-xl border border-[var(--status-danger)]/35 bg-[var(--status-danger-soft)] p-3.5">
				<p class="t-sm font-semibold text-[var(--status-danger)]">
					Impor dibatalkan. Perbaiki {csvErrors.length} baris berikut:
				</p>
				<ul class="mt-2 space-y-1">
					{#each csvErrors as err, index (index)}
						<li class="t-sm text-[var(--status-danger)]">
							Baris {err.row}{err.no_id ? ` (${err.no_id})` : ''}: {err.reason}
						</li>
					{/each}
				</ul>
			</div>
		{/if}
	</form>
	{#snippet footer()}
		<Button variant="secondary" onclick={() => (showCsvModal = false)}>Batal</Button>
		<Button type="submit" form="import-csv-form" variant="primary" loading={importLoading}>
			Mulai impor
		</Button>
	{/snippet}
</Modal>

<ConfirmDialog
	open={studentToDelete !== null}
	title="Nonaktifkan peserta?"
	message={`Peserta ${studentToDelete?.nama_peserta ?? ''} (${studentToDelete?.no_id ?? ''}) akan dinonaktifkan dari daftar ujian.`}
	confirmLabel="Nonaktifkan"
	loading={deleteLoading}
	onconfirm={confirmDelete}
	oncancel={() => (studentToDelete = null)}
/>

<ConfirmDialog
	open={studentToRestore !== null}
	title="Pulihkan peserta?"
	message={`${studentToRestore?.nama_peserta ?? ''} akan kembali ke daftar peserta aktif.`}
	confirmLabel="Pulihkan"
	variant="primary"
	loading={restoring}
	onconfirm={confirmRestore}
	oncancel={() => (studentToRestore = null)}
/>
