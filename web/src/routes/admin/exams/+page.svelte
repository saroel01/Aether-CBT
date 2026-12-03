<script lang="ts">
	import { onMount } from 'svelte';
	import { apiRequest } from '#lib/api/client.js';
	import { toastState } from '#lib/stores/toast.svelte.js';
	import type { Exam, SoalPackage, Subject } from '#lib/types/api.js';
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
	import StatusBadge from '#lib/components/ui/StatusBadge.svelte';
	import Switch from '#lib/components/ui/Switch.svelte';

	let loading = $state(true);
	let exams = $state<Exam[]>([]);
	let subjects = $state<Subject[]>([]);
	let packages = $state<SoalPackage[]>([]);

	let showModal = $state(false);
	let editingId = $state<number | null>(null);
	let formNama = $state('');
	let formMapelId = $state<number>(0);
	let formPackageId = $state<number>(0);
	let formTingkat = $state('XII');
	let formDurasi = $state('90');
	let formKkm = $state('75');
	let formShuffleQ = $state(true);
	let formShuffleA = $state(true);
	let saving = $state(false);
	let justSavedReadyExam = $state('');

	let toDelete = $state<Exam | null>(null);
	let deleting = $state(false);

	const mapelMap = $derived(new Map(subjects.map((m) => [m.id, m.nama_mapel])));
	const pkgMap = $derived(new Map(packages.map((p) => [p.id, p.nama])));

	const tingkatOptions: ReadonlyArray<SelectOption<string>> = [
		{ value: '', label: 'Tidak ditentukan' },
		{ value: 'X', label: 'Tingkat X' },
		{ value: 'XI', label: 'Tingkat XI' },
		{ value: 'XII', label: 'Tingkat XII' }
	];

	const subjectOptions = $derived<ReadonlyArray<SelectOption<number>>>([
		{ value: 0, label: 'Pilih mata pelajaran' },
		...subjects.map((s) => ({ value: s.id, label: s.nama_mapel }))
	]);

	const packageOptions = $derived<ReadonlyArray<SelectOption<number>>>([
		{ value: 0, label: 'Belum ditautkan (draf)' },
		...packages.map((p) => ({ value: p.id, label: p.nama }))
	]);

	async function loadAll(): Promise<void> {
		loading = true;
		try {
			const [exRes, mpRes, pkRes] = await Promise.all([
				apiRequest<Exam[]>('/admin/exams'),
				apiRequest<Subject[]>('/mapel'),
				apiRequest<SoalPackage[]>('/admin/soal-packages')
			]);
			exams = Array.isArray(exRes.data) ? exRes.data : [];
			subjects = Array.isArray(mpRes.data) ? mpRes.data : [];
			packages = Array.isArray(pkRes.data) ? pkRes.data : [];
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Gagal memuat definisi ujian.'));
		} finally {
			loading = false;
		}
	}

	function openCreate(): void {
		editingId = null;
		formNama = '';
		formMapelId = subjects[0]?.id ?? 0;
		formPackageId = packages[0]?.id ?? 0;
		formTingkat = 'XII';
		formDurasi = '90';
		formKkm = '75';
		formShuffleQ = true;
		formShuffleA = true;
		showModal = true;
	}

	function openEdit(ex: Exam): void {
		editingId = ex.id;
		formNama = ex.nama;
		formMapelId = ex.mapel_id;
		formPackageId = ex.soal_package_id ?? 0;
		formTingkat = ex.tingkat || '';
		formDurasi = String(ex.durasi_menit);
		formKkm = ex.kkm > 0 ? String(ex.kkm) : '';
		formShuffleQ = ex.shuffle_questions;
		formShuffleA = ex.shuffle_answers;
		showModal = true;
	}

	async function handleSave(e: SubmitEvent): Promise<void> {
		e.preventDefault();
		if (!formNama.trim() || formMapelId <= 0) {
			toastState.error('Nama ujian dan mata pelajaran wajib dipilih.');
			return;
		}
		saving = true;
		try {
			const parsedKkm = formKkm.trim() === '' ? 0 : Math.max(0, Math.min(100, Number(formKkm) || 0));
			const hasPkg = Number(formPackageId) > 0;
			const payload = {
				nama: formNama.trim(),
				mapel_id: Number(formMapelId),
				soal_package_id: hasPkg ? Number(formPackageId) : null,
				tingkat: formTingkat || null,
				durasi_menit: Math.max(1, Number(formDurasi) || 90),
				kkm: parsedKkm,
				shuffle_questions: formShuffleQ,
				shuffle_answers: formShuffleA
			};
			if (editingId) {
				await apiRequest(`/admin/exams/${editingId}`, { method: 'PUT', body: payload });
				toastState.success('Definisi ujian diperbarui.');
			} else {
				await apiRequest('/admin/exams', { method: 'POST', body: payload });
				toastState.success('Definisi ujian berhasil dibuat.');
			}
			justSavedReadyExam = hasPkg ? formNama.trim() : '';
			showModal = false;
			await loadAll();
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Gagal menyimpan definisi ujian.'));
		} finally {
			saving = false;
		}
	}

	async function confirmDelete(): Promise<void> {
		if (!toDelete) return;
		deleting = true;
		try {
			await apiRequest(`/admin/exams/${toDelete.id}`, { method: 'DELETE' });
			toastState.success(`Definisi ujian ${toDelete.nama} dinonaktifkan.`);
			toDelete = null;
			await loadAll();
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Gagal menonaktifkan ujian.'));
		} finally {
			deleting = false;
		}
	}

	onMount(() => {
		void loadAll();
	});
</script>

<svelte:head>
	<title>Definisi Ujian | Aether CBT</title>
</svelte:head>

<div class="flex flex-col gap-6">
	<div class="flex flex-wrap items-end justify-between gap-4">
		<div>
			<h1 class="t-section text-[var(--text-primary)]">Definisi ujian</h1>
			<p class="t-sm mt-1 text-[var(--text-muted)]">
				Hubungkan mata pelajaran dengan paket soal, durasi pengerjaan, dan batas nilai ketuntasan.
			</p>
		</div>
		<Button variant="primary" size="sm" onclick={openCreate}>
			<Icon name="plus" size={15} />
			<span>Buat ujian</span>
		</Button>
	</div>

	{#if justSavedReadyExam}
		<div class="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-[var(--status-success)]/35 bg-[var(--status-success-soft)] px-4 py-3 text-[var(--status-success)]">
			<p class="t-sm">
				Ujian <strong>{justSavedReadyExam}</strong> siap dijadwalkan. Lanjutkan dengan membuat gelombang ujian.
			</p>
			<LinkButton href="/admin/exam-sessions" variant="primary" size="sm">
				<span>Buat gelombang</span>
				<Icon name="arrow-right" size={14} />
			</LinkButton>
		</div>
	{/if}

	<section class="overflow-hidden rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface)] shadow-[var(--shadow-card)]">
		{#if loading}
			<Spinner label="Memuat definisi ujian..." />
		{:else if exams.length === 0}
			<EmptyState icon="file-text" title="Belum ada definisi ujian" description="Buat definisi ujian untuk mulai menjadwalkan gelombang." />
		{:else}
			<div class="overflow-x-auto">
				<table class="w-full border-collapse text-left">
					<thead>
						<tr class="border-b border-[var(--border-default)] bg-[var(--bg-subtle)]/50 text-[var(--text-muted)]">
							<th class="t-sm px-5 py-2.5 font-medium">Nama ujian</th>
							<th class="t-sm px-4 py-2.5 font-medium">Mata pelajaran</th>
							<th class="t-sm px-4 py-2.5 font-medium">Tingkat soal</th>
							<th class="t-sm px-4 py-2.5 font-medium">Paket soal</th>
							<th class="t-sm px-4 py-2.5 font-medium">Durasi</th>
							<th class="t-sm px-4 py-2.5 font-medium">KKM</th>
							<th class="t-sm px-5 py-2.5 text-right font-medium">Tindakan</th>
						</tr>
					</thead>
					<tbody class="divide-y divide-[var(--border-default)]">
						{#each exams as ex (ex.id)}
							{@const canSchedule = Boolean(ex.soal_package_id && ex.mapel_id)}
							<tr class="ui-transition hover:bg-[var(--bg-subtle)]/45">
								<td class="px-5 py-2.5">
									<div class="t-dense font-medium text-[var(--text-primary)]">{ex.nama}</div>
									{#if !canSchedule}
										<div class="mt-1">
											<StatusBadge tone="warning">Belum bisa dijadwalkan</StatusBadge>
										</div>
									{/if}
								</td>
								<td class="t-dense px-4 py-2.5 text-[var(--text-secondary)]">{mapelMap.get(ex.mapel_id) ?? 'Belum dipilih'}</td>
								<td class="t-dense px-4 py-2.5 text-[var(--text-secondary)]">{ex.tingkat || '-'}</td>
								<td class="t-dense px-4 py-2.5 text-[var(--text-secondary)]">
									{ex.soal_package_id ? (pkgMap.get(ex.soal_package_id) ?? '-') : 'Belum ditautkan'}
								</td>
								<td class="t-dense tabular px-4 py-2.5 text-[var(--text-secondary)]">{ex.durasi_menit} mnt</td>
								<td class="t-dense tabular px-4 py-2.5 text-[var(--text-secondary)]">
									{ex.kkm > 0 ? ex.kkm : 'Belum diisi'}
								</td>
								<td class="px-5 py-2.5 text-right">
									<div class="inline-flex items-center gap-1.5">
										<Button variant="ghost" size="sm" onclick={() => openEdit(ex)}>Ubah</Button>
										<Button variant="ghost" size="sm" onclick={() => (toDelete = ex)}>
											<span class="text-[var(--status-danger)]">Nonaktifkan</span>
										</Button>
									</div>
								</td>
							</tr>
						{/each}
					</tbody>
				</table>
			</div>
		{/if}
	</section>
</div>

<Modal bind:open={showModal} title={editingId ? 'Ubah definisi ujian' : 'Buat definisi ujian'} size="md">
	<form id="exam-form" onsubmit={handleSave} class="flex flex-col gap-4">
		<Input label="Nama ujian" bind:value={formNama} placeholder="Contoh: Penilaian Akhir Semester Matematika" required />

		<div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
			<Select label="Mata pelajaran" options={subjectOptions} bind:value={formMapelId} required />
			<Select label="Tingkat soal (label)" options={tingkatOptions} bind:value={formTingkat} />
		</div>
		<p class="t-sm -mt-2 text-[var(--text-muted)]">
			Tingkat soal hanya untuk pengelompokan naskah. Kelas peserta yang ikut ujian ditentukan saat membuat gelombang.
		</p>

		<Select label="Paket soal" options={packageOptions} bind:value={formPackageId} />

		<div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
			<Input label="Durasi (menit)" type="number" min="1" bind:value={formDurasi} required />
			<Input label="Nilai ketuntasan / KKM (opsional)" type="number" min="0" max="100" placeholder="Kosongkan jika belum diatur" bind:value={formKkm} />
		</div>

		<div class="flex flex-col gap-3 border-t border-[var(--border-default)] pt-4">
			<Switch bind:checked={formShuffleQ} label="Acak urutan soal" />
			<Switch bind:checked={formShuffleA} label="Acak pilihan jawaban" />
		</div>
	</form>
	{#snippet footer()}
		<Button variant="secondary" onclick={() => (showModal = false)}>Batal</Button>
		<Button type="submit" form="exam-form" variant="primary" loading={saving}>Simpan ujian</Button>
	{/snippet}
</Modal>

<ConfirmDialog
	open={toDelete !== null}
	title="Nonaktifkan definisi ujian?"
	message={`Ujian ${toDelete?.nama ?? ''} akan dinonaktifkan dari daftar aktif.`}
	confirmLabel="Nonaktifkan"
	loading={deleting}
	onconfirm={confirmDelete}
	oncancel={() => (toDelete = null)}
/>
