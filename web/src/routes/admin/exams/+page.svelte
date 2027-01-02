<script lang="ts">
	import LoadIssue from '#lib/components/admin/LoadIssue.svelte';
	import PageWindow from '#lib/components/admin/PageWindow.svelte';
	import { onMount } from 'svelte';
	import { apiRequest } from '#lib/api/client.js';
	import { toastState } from '#lib/stores/toast.svelte.js';
	import { EXAM_KIND_LABEL, isCrafter, type Exam, type ExamScreen, type ExamKind, type SoalPackage, type Subject } from '#lib/types/api.js';
	import { getErrorMessage } from '#lib/utils/errors.js';
	import { describeFacts, packageFacts, suggestMinutes } from '#lib/utils/packageFacts.js';
	import ScreenChoice from '#lib/components/exam/ScreenChoice.svelte';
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
	import SegmentedControl from '#lib/components/ui/SegmentedControl.svelte';
	import SubjectMark from '#lib/components/ui/SubjectMark.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';

	let loading = $state(true);
	let loadError = $state('');
	let exams = $state<Exam[]>([]);
	let subjects = $state<Subject[]>([]);
	let packages = $state<SoalPackage[]>([]);

	let showModal = $state(false);
	let editingId = $state<number | null>(null);
	let formNama = $state('');
	let formJenis = $state<ExamKind>('semester');
	let formMapelId = $state<number>(0);
	let formPackageId = $state<number>(0);
	let formTingkat = $state('XII');
	let formDurasi = $state('90');
	let formKkm = $state('75');
	let formLayar = $state<ExamScreen>('cbt');
	let formAnimasi = $state(false);
	let formMasukNilai = $state(false);
	let saving = $state(false);
	let justSavedExamId = $state(0);
	let justSavedReadyExam = $state('');

	let toDelete = $state<Exam | null>(null);
	let deleting = $state(false);

	const mapelMap = $derived(new Map(subjects.map((m) => [m.id, m.nama_mapel])));
	const ability = $derived(new Set(packages.filter((p) => p.grading_summary?.ability).map((p) => p.id)));
	const practice = $derived(new Set(packages.filter((p) => p.grading_summary?.steps).map((p) => p.id)));
	const pkgMap = $derived(new Map(packages.map((p) => [p.id, p.nama])));

	const formPackage = $derived(packages.find((p) => p.id === formPackageId));
	const facts = $derived(packageFacts(formPackage?.grading_summary));
	const editing = $derived(editingId ? exams.find((exam) => exam.id === editingId) : undefined);

	const tingkatOptions: ReadonlyArray<SelectOption<string>> = [
		{ value: '', label: 'Tidak ditentukan' },
		{ value: 'X', label: 'Tingkat X' },
		{ value: 'XI', label: 'Tingkat XI' },
		{ value: 'XII', label: 'Tingkat XII' }
	];

	const kindOptions = (Object.keys(EXAM_KIND_LABEL) as ExamKind[]).map((value) => ({ value, label: EXAM_KIND_LABEL[value] }));
	const nameExample: Readonly<Record<ExamKind, string>> = {
		semester: 'Contoh: Penilaian Akhir Semester Matematika',
		ulangan: 'Contoh: Ulangan Bab 2 Matematika',
		tryout: 'Contoh: Tryout 1 Matematika'
	};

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
		loadError = '';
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
			loadError = getErrorMessage(err, 'Gagal memuat ujian.');
		} finally {
			loading = false;
		}
	}

	function openCreate(): void {
		editingId = null;
		formNama = '';
		formJenis = 'semester';
		formMapelId = subjects.length === 1 ? subjects[0]?.id ?? 0 : 0;
		formPackageId = packages.length === 1 ? packages[0]?.id ?? 0 : 0;
		formTingkat = 'XII';
		formDurasi = suggestMinutes(facts, '90', 1, 1440);
		formKkm = '75';
		formLayar = 'cbt';
		formAnimasi = false;
		formMasukNilai = false;
		showModal = true;
	}

	function openEdit(ex: Exam): void {
		editingId = ex.id;
		formNama = ex.nama;
		formJenis = ex.jenis ?? 'semester';
		formMapelId = ex.mapel_id;
		formPackageId = ex.soal_package_id ?? 0;
		formTingkat = ex.tingkat || '';
		formDurasi = String(ex.durasi_menit);
		formKkm = ex.kkm > 0 ? String(ex.kkm) : '';
		formLayar = ex.layar ?? 'cbt';
		formAnimasi = ex.layar_animasi ?? false;
		formMasukNilai = ex.masuk_nilai ?? false;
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
			const parsedKkm = String(formKkm ?? '').trim() === '' ? 0 : Math.max(0, Math.min(100, Number(formKkm) || 0));
			const hasPkg = Number(formPackageId) > 0;
			const existing = editing;
			const payload = {
				nama: formNama.trim(),
				jenis: formJenis,
				mapel_id: Number(formMapelId),
				soal_package_id: hasPkg ? Number(formPackageId) : null,
				tingkat: formTingkat || null,
				durasi_menit: Math.max(1, Number(formDurasi) || 90),
				kkm: parsedKkm,
				...(isCrafter(formPackage) && { layar: formPackage?.grading_summary?.steps ? 'crafter' : formLayar, layar_animasi: formAnimasi }),
				...(formPackage?.grading_summary?.steps && { masuk_nilai: formMasukNilai }),
				...(existing && { shuffle_questions: existing.shuffle_questions, shuffle_answers: existing.shuffle_answers })
			};
			if (editingId) {
				await apiRequest(`/admin/exams/${editingId}`, { method: 'PUT', body: payload });
				justSavedExamId = editingId;
				toastState.success('Ujian diperbarui.');
			} else {
				const created = await apiRequest<Exam>('/admin/exams', { method: 'POST', body: payload });
				justSavedExamId = created.data.id;
				toastState.success('Ujian berhasil dibuat.');
			}
			justSavedReadyExam = hasPkg ? formNama.trim() : '';
			showModal = false;
			await loadAll();
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Gagal menyimpan ujian.'));
		} finally {
			saving = false;
		}
	}

	async function confirmDelete(): Promise<void> {
		if (!toDelete) return;
		deleting = true;
		try {
			await apiRequest(`/admin/exams/${toDelete.id}`, { method: 'DELETE' });
			toastState.success(`Ujian ${toDelete.nama} dinonaktifkan.`);
			if (toDelete.id === justSavedExamId) justSavedReadyExam = '';
			toDelete = null;
			await loadAll();
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Gagal menonaktifkan ujian.'));
		} finally {
			deleting = false;
		}
	}

	onMount(() => {
		void loadAll().then(() => {
			const query = new URLSearchParams(window.location.search);
			const id = Number(query.get('package_id'));
			if (!id || loadError) return;
			if (!packages.some((pkg) => pkg.id === id)) {
				toastState.error('Soal yang dipilih tidak tersedia.');
				return;
			}
			openCreate();
			formPackageId = id;
			formDurasi = suggestMinutes(facts, formDurasi, 1, 1440);
			const subjectId = Number(query.get('mapel_id'));
			if (subjectId && subjects.some(subject => subject.id === subjectId)) {
				formMapelId = subjectId;
				formTingkat = '';
			}
		});
	});
</script>

<svelte:head>
	<title>Daftar ujian | Aether CBT</title>
</svelte:head>

<div class="flex flex-col gap-6">
	<PageHead title="Daftar ujian">
		<Button disabled={loading || Boolean(loadError)} onclick={openCreate}><Icon name="plus" size={16} /> Buat ujian</Button>
	</PageHead>

	{#if justSavedReadyExam}
		<div class="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-[var(--status-success)]/35 bg-[var(--status-success-soft)] px-4 py-3 text-[var(--status-success)]">
			<p class="t-sm">
				Ujian <strong>{justSavedReadyExam}</strong> siap dijadwalkan.
			</p>
			<LinkButton href={`/admin/exam-sessions?exam_id=${justSavedExamId}`} variant="primary" size="sm">
				<span>Buat jadwal</span>
				<Icon name="arrow-right" size={14} />
			</LinkButton>
		</div>
	{/if}

	<section class="card overflow-hidden">
		{#if loading}
			<Spinner label="Memuat ujian…" />
		{:else if loadError}
			<LoadIssue message={loadError} retry={loadAll} />
		{:else if exams.length === 0}
			<EmptyState icon="file-text" title="Belum ada ujian" />
		{:else}
			<PageWindow items={exams} unit="ujian" placeholder="Cari ujian atau mapel"
				searchText={(row) => [row.nama, EXAM_KIND_LABEL[row.jenis ?? 'semester'], mapelMap.get(row.mapel_id), row.tingkat, pkgMap.get(row.soal_package_id ?? 0)].join(' ')}>
				{#snippet children(visible)}
						<table aria-label="Daftar ujian" class="w-full border-collapse text-left">
							<thead><tr class="border-b border-[var(--border-default)]">
								<th scope="col" class="py-2.5">Ujian</th>
								<th scope="col" class="py-2.5">Soal</th>
								<th scope="col" class="py-2.5">Durasi</th>
								<th scope="col" class="py-2.5">KKM</th>
								<th scope="col" class="w-14 py-2.5"><span class="sr-only">Tindakan</span></th>
							</tr></thead>
							<tbody class="divide-y divide-[var(--border-default)]">
								{#each visible as ex (ex.id)}
									{@const subject = mapelMap.get(ex.mapel_id)}
									<tr class="ui-transition hover:bg-[var(--bg-canvas)]">
										<td class="py-2.5">
											<div class="keep flex items-center gap-3">
												<SubjectMark name={subject ?? ex.nama} />
												<div class="min-w-0">
													<p class="t-body font-medium">{ex.nama}</p>
													<p class="t-sm font-normal text-[var(--text-muted)]">{ex.jenis && ex.jenis !== 'semester' ? `${EXAM_KIND_LABEL[ex.jenis]}, ` : ''}{subject ?? 'Mapel belum dipilih'}{ex.tingkat ? `, tingkat ${ex.tingkat}` : ''}{practice.has(ex.soal_package_id ?? 0) ? `, latihan ${ex.masuk_nilai ? 'masuk nilai' : 'tidak masuk nilai'}` : ''}{ability.has(ex.soal_package_id ?? 0) ? ', tes kemampuan' : ''}</p>
												</div>
											</div>
										</td>
										<td data-label="Soal" class="t-sm py-3 {ex.soal_package_id ? 'text-[var(--text-secondary)]' : 'font-medium text-[var(--status-warning)]'}">
											{ex.soal_package_id ? (pkgMap.get(ex.soal_package_id) ?? 'Soal tidak ditemukan') : 'Belum ada soal'}
										</td>
										<td data-label="Durasi" class="t-sm tabular py-3 text-[var(--text-secondary)]">{ex.durasi_menit} menit</td>
										<td data-label="KKM" class="t-sm tabular py-3 text-[var(--text-secondary)]">{ability.has(ex.soal_package_id ?? 0) ? 'Tanpa nilai' : ex.kkm > 0 ? ex.kkm : 'Belum diisi'}</td>
										<td class="row-menu py-2 text-right">
											<RowMenu label={ex.nama} actions={[
												{ label: 'Ubah ujian', icon: 'edit', onselect: () => openEdit(ex) },
												...(ex.soal_package_id && ex.mapel_id ? [{ label: 'Buat jadwal', icon: 'calendar-plus' as const, href: `/admin/exam-sessions?exam_id=${ex.id}` }] : []),
												{ label: 'Nonaktifkan', icon: 'ban', danger: true, onselect: () => (toDelete = ex) }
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

<Modal bind:open={showModal} title={editingId ? 'Ubah ujian' : 'Buat ujian'} size="md">
	<form id="exam-form" onsubmit={handleSave} class="flex flex-col gap-4">
		<div>
			<p class="t-sm mb-1.5 font-medium text-[var(--text-secondary)]">Jenis</p>
			<SegmentedControl ariaLabel="Jenis" options={kindOptions} bind:value={formJenis} />
		</div>
		<Input label="Nama ujian" bind:value={formNama} placeholder={nameExample[formJenis]} required />

		<div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
			<Select label="Mata pelajaran" options={subjectOptions} bind:value={formMapelId} required />
			<Select label="Tingkat soal" options={tingkatOptions} bind:value={formTingkat} />
		</div>
		<p class="t-sm -mt-2 text-[var(--text-muted)]">
			Kelas dipilih saat membuat jadwal.
		</p>

		<Select label="Soal" options={packageOptions} bind:value={formPackageId} onchange={() => (formDurasi = suggestMinutes(facts, formDurasi, 1, 1440))} />
		{#if !formPackageId}
			<p class="t-sm text-[var(--status-warning)]">Tanpa soal, ujian disimpan sebagai draf dan belum bisa dijadwalkan.</p>
		{:else}
			<p class="t-sm text-[var(--text-muted)]">{facts ? describeFacts(facts) + ' ' : ''}Urutan soal dan pilihan jawaban mengikuti pengaturan saat soal dibuat.</p>
		{/if}
		{#if formPackage && isCrafter(formPackage)}
			<ScreenChoice bind:screen={formLayar} bind:animate={formAnimasi} bind:counted={formMasukNilai} practice={formPackage.grading_summary?.steps} path={`/admin/teaching/packages/${formPackage.id}`} name={formPackage.nama} locked={editing?.layar_tetap} disabled={saving} />
		{/if}

		<div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
			<Input label="Lama ujian (menit)" type="number" min="1" max="1440" hint="Bisa diubah lagi di setiap jadwal." bind:value={formDurasi} required />
			{#if !facts?.ability}<Input label="Nilai ketuntasan / KKM (opsional)" type="number" min="0" max="100" placeholder="Kosongkan jika belum diatur" bind:value={formKkm} />{/if}
		</div>

	</form>
	{#snippet footer()}
		<Button variant="secondary" onclick={() => (showModal = false)}>Batal</Button>
		<Button type="submit" form="exam-form" variant="primary" loading={saving}>Simpan ujian</Button>
	{/snippet}
</Modal>

<ConfirmDialog
	open={toDelete !== null}
	title="Nonaktifkan ujian?"
	message={`Ujian ${toDelete?.nama ?? ''} akan dinonaktifkan dari daftar aktif.`}
	confirmLabel="Nonaktifkan"
	loading={deleting}
	onconfirm={confirmDelete}
	oncancel={() => (toDelete = null)}
/>
