<script lang="ts">
	import HandoffDialog from '#lib/components/admin/HandoffDialog.svelte';
	import { authState } from '#lib/stores/auth.svelte.js';
	import { canShareToken, handoffStep, readDirectory, type Directory } from '#lib/utils/handoff.js';
	import LoadIssue from '#lib/components/admin/LoadIssue.svelte';
	import PageWindow from '#lib/components/admin/PageWindow.svelte';
	import { onMount } from 'svelte';
	import { apiRequest } from '#lib/api/client.js';
	import { toastState } from '#lib/stores/toast.svelte.js';
	import {
		SESSION_STATUS_LABEL,
		type ClassRoom,
		type Exam,
		type ExamRoom,
		type ExamSession,
		type KeyExposurePolicy,
		type SessionStatus,
		type SoalPackage
	} from '#lib/types/api.js';
	import { copyText, generateSessionToken, type ExamTokenMode } from '#lib/utils/clipboard.js';
	import { getErrorMessage } from '#lib/utils/errors.js';
	import { loadSchoolTimezone } from '#lib/api/school.js';
	import { formatDateTime, localInputToRFC3339, toLocalDateTimeInput, schoolZoneLabel, type SchoolTimezone } from '#lib/utils/format.js';
	import Button from '#lib/components/ui/Button.svelte';
	import ConfirmDialog from '#lib/components/ui/ConfirmDialog.svelte';
	import EmptyState from '#lib/components/ui/EmptyState.svelte';
	import Icon from '#lib/components/ui/Icon.svelte';
	import Input from '#lib/components/ui/Input.svelte';
	import Modal from '#lib/components/ui/Modal.svelte';
	import SegmentedControl, { type SegmentOption } from '#lib/components/ui/SegmentedControl.svelte';
	import Select, { type SelectOption } from '#lib/components/ui/Select.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';
	import StatusBadge, { type StatusTone } from '#lib/components/ui/StatusBadge.svelte';
	import TokenField from '#lib/components/ui/TokenField.svelte';

	let loading = $state(true);
	let loadError = $state('');
	let zone = $state<SchoolTimezone | null>(null);
	const zoneLabel = $derived(zone ? schoolZoneLabel(zone) : '');
	let sessions = $state<ExamSession[]>([]);
	let exams = $state<Exam[]>([]);
	let packages = $state<SoalPackage[]>([]);
	let classes = $state<ClassRoom[]>([]);
	let rooms = $state<ExamRoom[]>([]);

	let handoff = $state.raw<Directory>();
	let selectedWave = $state<number | null>(null);
	const transfers = $derived(new Map(handoff?.sessions.map(t => [t.session_id, t])));

	async function loadHandoff() {
		if (authState.role !== 'admin' && authState.role !== 'superadmin') return;
		try {
			const { data } = await apiRequest<unknown>('/admin/handoff/identity');
			handoff = readDirectory(data);
		} catch {
			// Older and single-server installations need no transfer controls.
			handoff = undefined;
		}
	}

	function closeHandoff(changed: boolean) {
		selectedWave = null;
		if (changed) void loadAll();
		else void loadHandoff();
	}

	let showModal = $state(false);
	let editingId = $state<number | null>(null);
	let formExamId = $state<number>(0);
	let formNama = $state('');
	let formStart = $state('');
	let formEnd = $state('');
	let formToken = $state('');
	let formStatus = $state<SessionStatus>('terjadwal');
	let formKeyPolicy = $state<KeyExposurePolicy>('unspecified');
	let formClassIds = $state<Set<number>>(new Set());
	let formRoomIds = $state<Set<number>>(new Set());
	let saving = $state(false);

	let finishing = $state<ExamSession | null>(null);
	let activating = $state<number | null>(null);
	let pendingLongWindowSubmit = $state<SessionStatus | null>(null);

	let linkTarget = $state<ExamSession | null>(null);
	let selectedClassIds = $state<Set<number>>(new Set());
	let selectedRoomIds = $state<Set<number>>(new Set());
	let linking = $state(false);

	let toRotate = $state<ExamSession | null>(null);
	let rotateMode = $state<ExamTokenMode>('mixed');
	let rotateLen = $state<'6' | '7'>('6');
	let rotating = $state(false);

	const rotateModeOptions: ReadonlyArray<SegmentOption<ExamTokenMode>> = [
		{ value: 'mixed', label: 'Campuran' },
		{ value: 'letters', label: 'Huruf saja' },
		{ value: 'digits', label: 'Angka saja' }
	];

	const rotateLenOptions: ReadonlyArray<SegmentOption<'6' | '7'>> = [
		{ value: '6', label: '6 karakter' },
		{ value: '7', label: '7 karakter' }
	];

	let toDelete = $state<ExamSession | null>(null);
	let deleting = $state(false);

	const examMap = $derived(new Map(exams.map((e) => [e.id, e])));
	const packageMap = $derived(new Map(packages.map((p) => [p.id, p])));

	const selectedExam = $derived(examMap.get(formExamId) ?? null);
	const editableClasses = $derived(classesForExam(formExamId));
	const linkedClasses = $derived(linkTarget ? classesForExam(linkTarget.exam_id) : []);

	function classesForExam(examId: number): ClassRoom[] {
		const exam = examMap.get(examId);
		if (!exam) return [];
		if (exam.eligible_class_ids === undefined) return classes;
		const ids = new Set(exam.eligible_class_ids);
		return classes.filter((row) => ids.has(row.id));
	}

	function keepAvailable(selected: Set<number>, available: ClassRoom[]): Set<number> {
		return new Set(available.filter((row) => selected.has(row.id)).map((row) => row.id));
	}

	function selectFormExam(examId: number): void {
		formExamId = examId;
		formClassIds = keepAvailable(formClassIds, classesForExam(examId));
	}
	const selectedPackage = $derived(
		selectedExam?.soal_package_id ? (packageMap.get(selectedExam.soal_package_id) ?? null) : null
	);
	const selectedExamHasPackage = $derived(Boolean(selectedExam?.soal_package_id));
	const selectedPolicyBlocked = $derived(
		formKeyPolicy === 'forbid_client_key' &&
			Boolean(selectedPackage) &&
			selectedPackage?.client_key_exposure !== 'server_only'
	);
	const canActivateForm = $derived(selectedExamHasPackage && formClassIds.size > 0 && !selectedPolicyBlocked);

	const keyPolicyOptions: ReadonlyArray<SelectOption<KeyExposurePolicy>> = [
		{ value: 'unspecified', label: 'Belum ditetapkan' },
		{ value: 'allow_legacy_embedded', label: 'Izinkan paket dengan kunci jawaban' },
		{ value: 'forbid_client_key', label: 'Larang kunci dikirim ke perangkat peserta' }
	];

	const examOptions = $derived<ReadonlyArray<SelectOption<number>>>([
		{ value: 0, label: 'Pilih ujian' },
		...exams.map((ex) => ({
			value: ex.id,
			label: ex.soal_package_id ? ex.nama : `${ex.nama} (belum ada paket soal)`
		}))
	]);

	const editStatusOptions = $derived<ReadonlyArray<SelectOption<SessionStatus>>>([
		{ value: 'draft', label: 'Draf' },
		{ value: 'terjadwal', label: 'Terjadwal' },
		...(canActivateForm ? [{ value: 'aktif' as const, label: 'Aktif' }] : []),
		{ value: 'selesai', label: 'Selesai' },
		{ value: 'dibatalkan', label: 'Dibatalkan' }
	]);

	function statusLabel(status: string): string {
		const key = status as SessionStatus;
		return SESSION_STATUS_LABEL[key] ?? status;
	}

	function statusTone(status: string): StatusTone {
		if (status === 'aktif') return 'success';
		if (status === 'terjadwal') return 'accent';
		if (status === 'selesai') return 'neutral';
		if (status === 'dibatalkan') return 'danger';
		return 'warning';
	}

	function displaySessionName(s: ExamSession): string {
		const wave = (s.nama ?? '').trim();
		const examName = (s.exam_nama ?? examMap.get(s.exam_id)?.nama ?? '').trim();
		return wave || examName || `Gelombang #${s.id}`;
	}

	function toggleSet(setRef: Set<number>, id: number): Set<number> {
		const next = new Set(setRef);
		if (next.has(id)) next.delete(id);
		else next.add(id);
		return next;
	}

	async function loadAll(): Promise<void> {
		loading = true;
		loadError = '';
		try {
			const [sRes, eRes, pRes, cRes, rRes, loadedZone] = await Promise.all([
				apiRequest<ExamSession[]>('/admin/exam-sessions'),
				apiRequest<Exam[]>('/admin/exams'),
				apiRequest<SoalPackage[]>('/admin/soal-packages'),
				apiRequest<ClassRoom[]>('/classes'),
				apiRequest<ExamRoom[]>('/rooms'),
				loadSchoolTimezone(),
				loadHandoff()
			]);
			zone = loadedZone;
			sessions = Array.isArray(sRes.data) ? sRes.data : [];
			exams = Array.isArray(eRes.data) ? eRes.data : [];
			packages = Array.isArray(pRes.data) ? pRes.data : [];
			classes = Array.isArray(cRes.data) ? cRes.data : [];
			rooms = Array.isArray(rRes.data) ? rRes.data : [];
		} catch (err: unknown) {
			loadError = getErrorMessage(err, 'Gagal memuat jadwal dan gelombang.');
		} finally {
			loading = false;
		}
	}

	function openCreate(): void {
		if (!zone) return;
		editingId = null;
		const readyExam = exams.find((ex) => Boolean(ex.soal_package_id)) ?? exams[0];
		formExamId = readyExam?.id ?? 0;
		formNama = '';
		const now = new Date();
		const later = new Date(now.getTime() + 2 * 3600 * 1000);
		formStart = toLocalDateTimeInput(now.toISOString(), zone);
		formEnd = toLocalDateTimeInput(later.toISOString(), zone);
		formToken = generateSessionToken();
		formStatus = 'terjadwal';
		formKeyPolicy = 'unspecified';
		formClassIds = new Set();
		formRoomIds = new Set();
		showModal = true;
	}

	function openEdit(s: ExamSession): void {
		if (!zone) return;
		editingId = s.id;
		formExamId = s.exam_id;
		formNama = s.nama ?? '';
		formStart = toLocalDateTimeInput(s.waktu_mulai, zone);
		formEnd = toLocalDateTimeInput(s.waktu_selesai, zone);
		formToken = s.token;
		formStatus = s.status;
		formKeyPolicy = s.key_exposure_policy ?? 'unspecified';
		formClassIds = keepAvailable(new Set(s.kelas_ids ?? []), classesForExam(s.exam_id));
		formRoomIds = new Set(s.ruang_ids ?? []);
		showModal = true;
	}

	function isWindowOverOneDay(): boolean {
		const startMs = Date.parse(localInputToRFC3339(formStart, zone ?? undefined));
		const endMs = Date.parse(localInputToRFC3339(formEnd, zone ?? undefined));
		if (Number.isNaN(startMs) || Number.isNaN(endMs)) return false;
		return endMs - startMs > 24 * 3600 * 1000;
	}

	function requestSave(targetStatus: SessionStatus): void {
		formClassIds = keepAvailable(formClassIds, editableClasses);
		if (formExamId <= 0 || !formStart || !formEnd || !formToken.trim()) {
			toastState.error('Ujian, waktu mulai/selesai, dan token ujian wajib diisi.');
			return;
		}
		if (!(zone && Date.parse(localInputToRFC3339(formEnd, zone)) > Date.parse(localInputToRFC3339(formStart, zone)))) {
			toastState.error('Waktu selesai harus setelah waktu mulai.');
			return;
		}
		if (!editingId && formClassIds.size === 0) {
			toastState.error('Pilih minimal satu kelas yang akan mengikuti gelombang ini.');
			return;
		}
		if (targetStatus === 'aktif' && !canActivateForm) {
			toastState.error('Gelombang hanya dapat diaktifkan jika ujian punya paket soal dan minimal satu kelas tertaut.');
			return;
		}
		if (isWindowOverOneDay()) {
			pendingLongWindowSubmit = targetStatus;
			return;
		}
		void persistSession(targetStatus);
	}

	async function persistSession(targetStatus: SessionStatus): Promise<void> {
		pendingLongWindowSubmit = null;
		saving = true;
		try {
			const fallbackName = selectedExam?.nama?.trim() || 'Gelombang 1';
			const payload = {
				exam_id: Number(formExamId),
				nama: formNama.trim() || fallbackName,
				waktu_mulai: localInputToRFC3339(formStart, zone ?? undefined),
				waktu_selesai: localInputToRFC3339(formEnd, zone ?? undefined),
				token: formToken.trim().toUpperCase(),
				status: targetStatus,
				key_exposure_policy: formKeyPolicy,
				kelas_ids: Array.from(keepAvailable(formClassIds, editableClasses)),
				ruang_ids: Array.from(formRoomIds)
			};
			if (editingId) {
				await apiRequest(`/admin/exam-sessions/${editingId}`, { method: 'PUT', body: payload });
				toastState.success('Gelombang ujian berhasil diperbarui.');
			} else {
				await apiRequest('/admin/exam-sessions', { method: 'POST', body: payload });
				toastState.success(
					targetStatus === 'aktif'
						? 'Gelombang ujian dibuat dan langsung diaktifkan.'
						: targetStatus === 'draft' ? 'Draf gelombang tersimpan.' : 'Gelombang ujian berhasil dijadwalkan.'
				);
			}
			showModal = false;
			await loadAll();
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Gagal menyimpan gelombang ujian.'));
		} finally {
			saving = false;
		}
	}

	async function setSessionStatus(s: ExamSession, target: 'aktif' | 'selesai'): Promise<void> {
		if (activating !== null) return;
		activating = s.id;
		try {
			await apiRequest(`/admin/exam-sessions/${s.id}`, {
				method: 'PUT',
				body: {
					exam_id: s.exam_id,
					nama: transfers.has(s.id) ? s.nama : displaySessionName(s),
					waktu_mulai: s.waktu_mulai,
					waktu_selesai: s.waktu_selesai,
					token: s.token,
					status: target,
					key_exposure_policy: s.key_exposure_policy ?? 'unspecified'
				}
			});
			finishing = null;
			toastState.success(`Gelombang ${displaySessionName(s)} ${target === 'aktif' ? 'kini aktif' : 'selesai'}.`);
			await loadAll();
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Gagal mengubah status gelombang.'));
		} finally {
			activating = null;
		}
	}

	async function confirmRotateToken(): Promise<void> {
		if (!toRotate) return;
		rotating = true;
		try {
			await apiRequest<ExamSession>(`/admin/exam-sessions/${toRotate.id}/rotate-token`, {
				method: 'POST',
				body: {
					mode: rotateMode,
					length: rotateLen === '7' ? 7 : 6
				}
			});
			toastState.success(
				'Token diperbarui. Beri tahu pengawas agar memakai token baru.'
			);
			toRotate = null;
			await loadAll();
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Gagal mengacak token ujian.'));
		} finally {
			rotating = false;
		}
	}

	function openLinkModal(s: ExamSession): void {
		linkTarget = s;
		selectedClassIds = keepAvailable(new Set(s.kelas_ids ?? []), classesForExam(s.exam_id));
		selectedRoomIds = new Set(s.ruang_ids ?? []);
	}

	async function handleSaveLinks(e: SubmitEvent): Promise<void> {
		e.preventDefault();
		if (!linkTarget) return;
		selectedClassIds = keepAvailable(selectedClassIds, linkedClasses);
		if (linkTarget.status === 'aktif' && selectedClassIds.size === 0) {
			toastState.error('Gelombang aktif wajib memiliki minimal satu kelas tertaut.');
			return;
		}
		linking = true;
		try {
			await apiRequest(`/admin/exam-sessions/${linkTarget.id}/participants`, {
				method: 'PUT',
				body: {
					exam_id: linkTarget.exam_id,
					kelas_ids: Array.from(selectedClassIds),
					ruang_ids: Array.from(selectedRoomIds)
				}
			});
			toastState.success('Kelas dan ruang diperbarui.');
			linkTarget = null;
			await loadAll();
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Kelas dan ruang belum disimpan. Periksa pilihan lalu coba lagi.'));
			await loadAll();
		} finally {
			linking = false;
		}
	}

	async function confirmDelete(): Promise<void> {
		if (!toDelete) return;
		deleting = true;
		try {
			await apiRequest(`/admin/exam-sessions/${toDelete.id}`, { method: 'DELETE' });
			toastState.success(`Gelombang ${displaySessionName(toDelete)} dinonaktifkan.`);
			toDelete = null;
			await loadAll();
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Gagal menonaktifkan gelombang.'));
		} finally {
			deleting = false;
		}
	}

	onMount(() => {
		void loadAll().then(() => {
			const id = Number(new URLSearchParams(window.location.search).get('exam_id'));
			if (!id || loadError) return;
			if (!exams.some((exam) => exam.id === id)) {
				toastState.error('Ujian yang dipilih tidak tersedia.');
				return;
			}
			openCreate();
			formExamId = id;
		});
	});
</script>

<svelte:head>
	<title>Jadwal dan Gelombang | Aether CBT</title>
</svelte:head>

<div class="flex flex-col gap-6">
	<div class="flex flex-wrap items-end justify-between gap-4">
		<div>
			<h1 class="t-section text-[var(--text-primary)]">Jadwal dan gelombang</h1>
		</div>
		<div class="flex flex-wrap gap-related">
			{#if handoff}
				<Button variant="secondary" size="sm" disabled={loading || Boolean(loadError)} onclick={() => selectedWave = 0}>
					<Icon name="monitor" size={15} />Pindah server
				</Button>
			{/if}
			<Button variant="primary" size="sm" disabled={loading || Boolean(loadError)} onclick={openCreate}>
				<Icon name="plus" size={15} />
				<span>Buat gelombang</span>
			</Button>
		</div>
	</div>

	<section class="overflow-hidden rounded-xl border border-[var(--border-default)] bg-[var(--bg-surface)]">
		{#if loading}
			<Spinner label="Memuat jadwal gelombang..." />
		{:else if loadError}
			<LoadIssue message={loadError} retry={loadAll} />
		{:else if sessions.length === 0}
			<EmptyState icon="calendar" title="Belum ada gelombang ujian" description="Buat gelombang pertama untuk menjadwalkan ujian peserta." />
		{:else}
			<PageWindow items={sessions} unit="gelombang"
				placeholder="Cari gelombang, kelas, atau ruang"
				searchText={(row) => [row.nama, row.exam_nama, row.kelas_names, row.ruang_names, statusLabel(row.status)].join(' ')}>
				{#snippet children(visible)}
					<div class="overflow-x-auto">
						<table aria-label="Daftar gelombang" class="w-full border-collapse text-left">
							<thead>
								<tr class="border-b border-[var(--border-default)] bg-[var(--bg-subtle)]/50 text-[var(--text-muted)]">
									<th scope="col" class="t-sm px-5 py-2.5 font-medium">Gelombang dan peserta</th>
									<th scope="col" class="t-sm px-4 py-2.5 font-medium">Waktu ujian</th>
									<th scope="col" class="t-sm px-4 py-2.5 font-medium">Token ujian</th>
									<th scope="col" class="t-sm px-4 py-2.5 font-medium">Status</th>
									<th scope="col" class="t-sm px-5 py-2.5 text-right font-medium">Tindakan</th>
								</tr>
							</thead>
							<tbody class="divide-y divide-[var(--border-default)]">
								{#each visible as s (s.id)}
									{@const transfer = transfers.get(s.id)}
									{@const locked = transfer && transfer.state !== 'active'}
									<tr class="ui-transition hover:bg-[var(--bg-subtle)]/45">
										<td data-label="Gelombang dan peserta" class="px-5 py-3">
											<div class="t-dense font-medium text-[var(--text-primary)]">{displaySessionName(s)}</div>
											<div class="t-dense text-[var(--text-muted)]">
												{s.exam_nama || examMap.get(s.exam_id)?.nama || `Ujian #${s.exam_id}`}
												{#if (s.kelas_names?.length ?? 0) > 0}
													· Kelas: {s.kelas_names?.join(', ')}
												{/if}
												{#if (s.ruang_names?.length ?? 0) > 0}
													· Ruang: {s.ruang_names?.join(', ')}
												{/if}
											</div>
											{#if s.blocking_reason}
												<p class="t-sm mt-1 text-[var(--status-danger)]">{s.blocking_reason}</p>
											{/if}
											{#if (s.package_warnings?.length ?? 0) > 0}
												<div class="mt-1.5 flex flex-wrap items-center gap-1.5">
													{#if s.package_check_errors}
														<StatusBadge tone="danger">Paket soal bermasalah</StatusBadge>
													{/if}
													{#if s.client_key_exposure && s.client_key_exposure !== 'server_only'}
														<StatusBadge tone="warning">Kunci di paket peserta</StatusBadge>
													{/if}
													{#if s.answer_key_status === 'partial'}
														<StatusBadge tone="warning">Penilaian campuran</StatusBadge>
													{:else if s.answer_key_status === 'none'}
														<StatusBadge tone="warning">Nilai dari perangkat peserta</StatusBadge>
													{/if}
													{#if s.policy_unspecified}
														<StatusBadge tone="neutral">Kebijakan kunci belum ditetapkan</StatusBadge>
													{/if}
												</div>
											{/if}
										</td>
										<td data-label="Waktu ujian" class="t-dense tabular px-4 py-3 text-[var(--text-secondary)]">
											<div>{formatDateTime(s.waktu_mulai, zone ?? undefined)} {zoneLabel}</div>
											<div class="text-[var(--text-muted)]">sampai {formatDateTime(s.waktu_selesai, zone ?? undefined)} {zoneLabel}</div>
										</td>
										<td data-label="Token ujian" class="px-4 py-3">
											{#if canShareToken(transfer?.state, s.status)}
												<div class="flex items-center gap-2">
													<button
														type="button"
														onclick={async () => {
															if (await copyText(s.token)) toastState.success('Token ujian disalin.');
														}}
														aria-label={`Salin token ${displaySessionName(s)}`} class="t-sm min-h-10 tabular inline-flex items-center gap-1.5 font-semibold text-[var(--accent)] hover:underline"
													>
														<span>{s.token}</span>
														<Icon name="copy" size={13} />
													</button>
													{#if !transfer}<Button variant="ghost" size="sm" onclick={() => (toRotate = s)}>Acak</Button>{/if}
												</div>
											{:else}
												<span class="t-sm text-[var(--text-muted)]">{transfer?.state === 'assigned' ? 'Di server tujuan' : '—'}</span>
											{/if}
										</td>
										<td data-label="Status" class="px-4 py-3">
											{#if !locked}
												<StatusBadge tone={statusTone(s.status)}>{statusLabel(s.status)}</StatusBadge>
											{/if}
											{#if transfer}
												<p class="t-sm text-[var(--text-secondary)]">{handoffStep(transfer, s.status)?.label}</p>
											{/if}
										</td>
										<td class="px-5 py-3 text-right">
											<div class="inline-flex flex-wrap items-center justify-end gap-1">
												{#if transfer}
													<Button variant="secondary" size="sm" onclick={() => selectedWave = s.id}>
														Serah terima
													</Button>
												{/if}
												{#if !locked && (s.status === 'terjadwal' || s.status === 'draft') && !s.blocking_reason}
													<Button variant="primary" size="sm" disabled={activating !== null} loading={activating === s.id} onclick={() => void setSessionStatus(s, 'aktif')}>
														Aktifkan
													</Button>
												{/if}
												{#if !transfer}
													<Button variant="secondary" size="sm" onclick={() => openLinkModal(s)}>Peserta</Button>
												{/if}
												{#if transfer?.state === 'active' && s.status === 'aktif'}
													<Button variant="primary" size="sm" disabled={activating !== null} onclick={() => finishing = s}>Selesaikan</Button>
												{/if}
												{#if !transfer}
													<Button variant="ghost" size="sm" onclick={() => openEdit(s)}>Ubah</Button>
													<Button variant="ghost" size="sm" onclick={() => (toDelete = s)}>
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

{#if finishing}
	<ConfirmDialog open title="Selesaikan gelombang?"
		message={displaySessionName(finishing) + ' akan ditutup. Pastikan semua peserta sudah selesai mengirim jawaban.'}
		confirmLabel="Selesaikan" variant="primary" loading={activating !== null}
		onconfirm={() => { if (finishing) void setSessionStatus(finishing, 'selesai'); }} oncancel={() => finishing = null} />
{/if}

{#if selectedWave !== null}
	<HandoffDialog {sessions} zone={zone ?? undefined} initial={selectedWave} onclose={closeHandoff} />
{/if}

<Modal bind:open={showModal} title={editingId ? 'Ubah gelombang ujian' : 'Buat gelombang ujian'} size="lg">
	<form
		id="session-form"
		onsubmit={(e) => {
			e.preventDefault();
			requestSave(editingId ? formStatus : selectedExamHasPackage ? 'terjadwal' : 'draft');
		}}
		class="flex flex-col gap-compact [--field-label-gap:var(--spacing-label)]"
	>
		<div class="flex flex-col gap-related">
			<Select label="Ujian" options={examOptions} value={formExamId} onchange={selectFormExam} required />

			{#if formExamId > 0 && !selectedExamHasPackage}
				<p class="t-sm rounded-lg border border-[var(--status-warning)]/35 bg-[var(--status-warning-soft)] px-compact py-related text-[var(--status-warning)]">
					Pilih paket soal di Daftar ujian sebelum menjadwalkan gelombang ini.
				</p>
			{:else if selectedPackage}
				<div class="flex flex-col gap-related rounded-lg border border-[var(--border-default)] bg-[var(--bg-subtle)] p-compact">
					<div class="flex flex-wrap items-center gap-2">
						<StatusBadge tone={selectedPackage.answer_key_status === 'full' ? 'success' : selectedPackage.answer_key_status === 'partial' ? 'warning' : 'neutral'}>
							{selectedPackage.answer_key_status === 'full'
								? 'Penilaian server penuh'
								: selectedPackage.answer_key_status === 'partial'
									? 'Penilaian server sebagian'
									: 'Nilai dari perangkat peserta'}
						</StatusBadge>
						<StatusBadge tone={selectedPackage.client_key_exposure === 'server_only' ? 'success' : 'warning'}>
							{selectedPackage.client_key_exposure === 'server_only'
								? 'Kunci khusus server'
								: 'Kunci tidak terjamin rahasia'}
						</StatusBadge>
					</div>
					{#if selectedPackage.client_key_exposure !== 'server_only'}
						<p class="t-dense text-[var(--text-secondary)]">
							Paket ini mungkin memuat kunci jawaban di perangkat peserta, meskipun penilaian dilakukan di server.
						</p>
					{/if}
				</div>
			{/if}
		</div>

		<div class="flex flex-col gap-related">
			<Select label="Kerahasiaan kunci jawaban" options={keyPolicyOptions} bind:value={formKeyPolicy} />

			{#if selectedPolicyBlocked}
				<p class="t-sm rounded-lg border border-[var(--status-danger)]/40 bg-[var(--status-danger-soft)] px-compact py-related text-[var(--status-danger)]">
					Gelombang tidak bisa diaktifkan. Paket ini tidak memenuhi kebijakan kerahasiaan kunci.
				</p>
			{:else if formKeyPolicy === 'unspecified'}
				<p class="t-dense text-[var(--text-muted)]">
					Gelombang tetap dapat diaktifkan dengan peringatan.
				</p>
			{/if}
		</div>

		<Input
			label="Nama gelombang (opsional)"
			bind:value={formNama}
			placeholder={selectedExam ? `Kosongkan untuk memakai: ${selectedExam.nama}` : 'Contoh: Gelombang 1 Pagi'}
		/>

		<div class="grid grid-cols-1 gap-field sm:grid-cols-2">
			<Input label={'Waktu mulai ('+zoneLabel+')'} type="datetime-local" bind:value={formStart} required />
			<Input label={'Waktu selesai ('+zoneLabel+')'} type="datetime-local" bind:value={formEnd} required />
		</div>

		<TokenField label="Token ujian" bind:value={formToken} required />

		<div class="grid grid-cols-1 gap-field border-t border-[var(--border-default)] pt-field sm:grid-cols-2">
			<div>
				<p class="t-sm font-semibold text-[var(--text-primary)]">Kelas peserta (pilih minimal satu)</p>
				<div class="mt-related max-h-44 divide-y divide-[var(--border-default)] overflow-y-auto rounded-lg border border-[var(--border-default)] px-compact">
					{#each editableClasses as c (c.id)}
						<label class="flex min-h-10 cursor-pointer items-center justify-between gap-related py-related">
							<span class="t-sm wrap-anywhere text-[var(--text-primary)]">{c.nama_kelas}</span>
							<input
								type="checkbox"
								checked={formClassIds.has(c.id)}
								onchange={() => (formClassIds = toggleSet(formClassIds, c.id))}
								class="h-4 w-4 shrink-0 accent-[var(--accent)]"
							/>
						</label>
						{:else}
						<p class="t-sm py-related text-[var(--text-muted)]">Tidak ada kelas yang dapat dipilih untuk ujian ini.</p>
					{/each}
				</div>
			</div>

			<div>
				<p class="t-sm font-semibold text-[var(--text-primary)]">Batasi ruang (opsional)</p>
				<p class="t-sm text-[var(--text-muted)]">Kosongkan agar berlaku untuk semua ruang kelas terpilih.</p>
				<div class="mt-related max-h-40 divide-y divide-[var(--border-default)] overflow-y-auto rounded-lg border border-[var(--border-default)] px-compact">
					{#each rooms as r (r.id)}
						<label class="flex min-h-10 cursor-pointer items-center justify-between gap-related py-related">
							<span class="t-sm wrap-anywhere text-[var(--text-primary)]">{r.nama_ruang}</span>
							<input
								type="checkbox"
								checked={formRoomIds.has(r.id)}
								onchange={() => (formRoomIds = toggleSet(formRoomIds, r.id))}
								class="h-4 w-4 shrink-0 accent-[var(--accent)]"
							/>
						</label>
					{/each}
				</div>
			</div>
		</div>

		{#if editingId}
			<Select label="Status gelombang" options={editStatusOptions} bind:value={formStatus} />
		{/if}
	</form>
	{#snippet footer()}
		<Button variant="secondary" onclick={() => (showModal = false)}>Batal</Button>
		{#if editingId}
			<Button type="submit" form="session-form" variant="primary" loading={saving}>Simpan perubahan</Button>
		{:else}
			<Button
				variant="secondary"
				loading={saving}
				onclick={() => requestSave(selectedExamHasPackage ? 'terjadwal' : 'draft')}
			>
				{selectedExamHasPackage ? 'Simpan jadwal' : 'Simpan draf'}
			</Button>
			<Button
				variant="primary"
				loading={saving}
				disabled={!canActivateForm}
				onclick={() => requestSave('aktif')}
			>
				Simpan dan aktifkan
			</Button>
		{/if}
	{/snippet}
</Modal>

<Modal
	open={linkTarget !== null}
	title={`Tautkan peserta ke ${linkTarget ? displaySessionName(linkTarget) : ''}`}
	size="md"
	onclose={() => (linkTarget = null)}
>
	<form id="link-participants-form" onsubmit={handleSaveLinks} class="grid grid-cols-1 gap-6 sm:grid-cols-2">
		<div>
			<h3 class="t-body font-semibold text-[var(--text-primary)]">Pilih kelas (wajib)</h3>
			<div class="mt-2 max-h-60 divide-y divide-[var(--border-default)] overflow-y-auto border-t border-[var(--border-default)]">
				{#each linkedClasses as c (c.id)}
					<label class="flex cursor-pointer items-center justify-between py-2.5">
						<span class="t-sm text-[var(--text-primary)]">{c.nama_kelas}</span>
						<input
							type="checkbox"
							checked={selectedClassIds.has(c.id)}
							onchange={() => (selectedClassIds = toggleSet(selectedClassIds, c.id))}
							class="h-4 w-4 accent-[var(--accent)]"
						/>
					</label>
					{:else}
					<p class="t-sm py-2.5 text-[var(--text-muted)]">Tidak ada kelas yang dapat dipilih untuk ujian ini.</p>
				{/each}
			</div>
		</div>
		<div>
			<h3 class="t-body font-semibold text-[var(--text-primary)]">Batasi ruang (opsional)</h3>
			<div class="mt-2 max-h-60 divide-y divide-[var(--border-default)] overflow-y-auto border-t border-[var(--border-default)]">
				{#each rooms as r (r.id)}
					<label class="flex cursor-pointer items-center justify-between py-2.5">
						<span class="t-sm text-[var(--text-primary)]">{r.nama_ruang}</span>
						<input
							type="checkbox"
							checked={selectedRoomIds.has(r.id)}
							onchange={() => (selectedRoomIds = toggleSet(selectedRoomIds, r.id))}
							class="h-4 w-4 accent-[var(--accent)]"
						/>
					</label>
				{/each}
			</div>
		</div>
	</form>
	{#snippet footer()}
		<Button variant="secondary" onclick={() => (linkTarget = null)}>Batal</Button>
		<Button type="submit" form="link-participants-form" variant="primary" loading={linking}>Simpan peserta</Button>
	{/snippet}
</Modal>

<ConfirmDialog
	open={pendingLongWindowSubmit !== null}
	title="Rentang waktu lebih dari satu hari?"
	message="Waktu ujian gelombang ini melebihi 24 jam. Pastikan tanggal mulai dan selesai sudah benar sebelum menyimpan."
	confirmLabel="Ya, tetap simpan"
	variant="warning"
	loading={saving}
	onconfirm={() => {
		if (pendingLongWindowSubmit) void persistSession(pendingLongWindowSubmit);
	}}
	oncancel={() => (pendingLongWindowSubmit = null)}
/>

<Modal
	open={toRotate !== null}
	title="Acak token ujian"
	size="sm"
	onclose={() => (toRotate = null)}
>
	<div class="flex flex-col gap-4">
		<p class="t-sm text-[var(--text-secondary)]">
			Token ujian untuk <strong class="text-[var(--text-primary)]">{toRotate ? displaySessionName(toRotate) : ''}</strong> akan diganti. Peserta yang belum masuk harus menggunakan token baru.
		</p>

		<div class="flex flex-col gap-2">
			<span class="t-sm font-medium text-[var(--text-secondary)]">Jenis karakter token</span>
			<SegmentedControl
				options={rotateModeOptions}
				bind:value={rotateMode}
				ariaLabel="Jenis karakter token"
				compact
			/>
		</div>

		<div class="flex flex-col gap-2">
			<span class="t-sm font-medium text-[var(--text-secondary)]">Panjang token</span>
			<SegmentedControl
				options={rotateLenOptions}
				bind:value={rotateLen}
				ariaLabel="Panjang token"
				compact
			/>
		</div>

		<p class="t-dense text-[var(--text-muted)]">
			Selalu mengecualikan huruf O, I dan angka 0, 1 agar mudah dibaca di ruang ujian.
		</p>
	</div>
	{#snippet footer()}
		<Button variant="secondary" onclick={() => (toRotate = null)}>Batal</Button>
		<Button variant="primary" loading={rotating} onclick={() => void confirmRotateToken()}>
			<Icon name="refresh" size={14} />
			<span>Acak token sekarang</span>
		</Button>
	{/snippet}
</Modal>

<ConfirmDialog
	open={toDelete !== null}
	title="Nonaktifkan gelombang ujian?"
	message={`Gelombang ${toDelete ? displaySessionName(toDelete) : ''} akan dinonaktifkan dari jadwal.`}
	confirmLabel="Nonaktifkan"
	loading={deleting}
	onconfirm={confirmDelete}
	oncancel={() => (toDelete = null)}
/>
