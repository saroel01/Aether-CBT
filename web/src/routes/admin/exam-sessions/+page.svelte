<script lang="ts">
	import HandoffDialog from '#lib/components/admin/HandoffDialog.svelte';
	import { authState } from '#lib/stores/auth.svelte.js';
	import { canShareToken, handoffStep, readDirectory, type Directory } from '#lib/utils/handoff.js';
	import ExamBoard from '#lib/components/admin/ExamBoard.svelte';
	import LoadIssue from '#lib/components/admin/LoadIssue.svelte';
	import PageWindow from '#lib/components/admin/PageWindow.svelte';
	import { blueprintReminder } from '#lib/utils/teaching.js';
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
	import { formatTime, localInputToRFC3339, toLocalDateTimeInput, schoolZoneLabel, type SchoolTimezone } from '#lib/utils/format.js';
	import Button from '#lib/components/ui/Button.svelte';
	import ConfirmDialog from '#lib/components/ui/ConfirmDialog.svelte';
	import EmptyState from '#lib/components/ui/EmptyState.svelte';
	import Icon from '#lib/components/ui/Icon.svelte';
	import Input from '#lib/components/ui/Input.svelte';
	import LinkButton from '#lib/components/ui/LinkButton.svelte';
	import Modal from '#lib/components/ui/Modal.svelte';
	import SegmentedControl, { type SegmentOption } from '#lib/components/ui/SegmentedControl.svelte';
	import Select, { type SelectOption } from '#lib/components/ui/Select.svelte';
	import PageHead from '#lib/components/ui/PageHead.svelte';
	import RowMenu, { type RowAction } from '#lib/components/ui/RowMenu.svelte';
	import SubjectMark from '#lib/components/ui/SubjectMark.svelte';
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
	let formDuration = $state<DurationChoice>(90);
	let formOtherDuration = $state('');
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

	type Layout = 'list' | 'board';
	let layout = $state<Layout>('list');
	let boardVersion = $state(0);
	const layoutOptions: ReadonlyArray<SegmentOption<Layout>> = [
		{ value: 'list', label: 'Daftar', icon: 'list' },
		{ value: 'board', label: 'Papan ruang', icon: 'board' }
	];

	type View = 'open' | 'done';
	let view = $state<View>('open');
	let now = $state(Date.now());
	const isDone = (s: ExamSession) => s.status === 'selesai' || s.status === 'dibatalkan' || Date.parse(s.waktu_selesai) <= now;
	const openCount = $derived(sessions.filter((s) => !isDone(s)).length);
	const viewOptions = $derived<ReadonlyArray<SegmentOption<View>>>([
		{ value: 'open', label: `Akan datang ${openCount}` },
		{ value: 'done', label: `Selesai ${sessions.length - openCount}` }
	]);
	const listed = $derived(sessions.filter((s) => isDone(s) === (view === 'done'))
		.sort((a, b) => (Date.parse(a.waktu_mulai) - Date.parse(b.waktu_mulai)) * (view === 'done' ? -1 : 1)));

	const dayFormat = $derived(new Intl.DateTimeFormat('id-ID', { weekday: 'long', day: 'numeric', month: 'long', year: 'numeric', timeZone: zone ?? undefined }));
	const clock = (iso: string) => formatTime(iso, zone ?? undefined).slice(0, 5);

	function byDay(list: ExamSession[]): Array<{ day: string; rows: ExamSession[] }> {
		const days: Array<{ day: string; rows: ExamSession[] }> = [];
		for (const row of list) {
			const day = dayFormat.format(new Date(row.waktu_mulai));
			const last = days.at(-1);
			if (last?.day === day) last.rows.push(row);
			else days.push({ day, rows: [row] });
		}
		return days;
	}

	function endLabel(s: ExamSession): string {
		const end = new Date(s.waktu_selesai);
		const sameDay = dayFormat.format(end) === dayFormat.format(new Date(s.waktu_mulai));
		return clock(s.waktu_selesai) + (sameDay ? '' : `, ${new Intl.DateTimeFormat('id-ID', { day: 'numeric', month: 'short', timeZone: zone ?? undefined }).format(end)}`);
	}

	/** Quizzes of teachers and parts of a tryout open and close by the clock and are changed elsewhere. */
	const managed = (s: ExamSession) => Boolean(s.guru_nama || s.tryout_id);
	/** The server closes a schedule itself some time after its end, so until then the clock decides what is shown. */
	const shownStatus = (s: ExamSession) => s.status !== 'terjadwal' && s.status !== 'aktif' ? s.status
		: Date.parse(s.waktu_selesai) <= now ? 'selesai'
		: managed(s) && Date.parse(s.waktu_mulai) <= now ? 'aktif' : s.status;

	function rowActions(s: ExamSession): RowAction[] {
		return [
			{ label: 'Ubah jadwal', icon: 'edit', onselect: () => openEdit(s) },
			...(s.status === 'terjadwal' || s.status === 'aktif' || s.status === 'selesai' ? [{ label: 'Pantau siswa', icon: 'watch' as const, href: `/admin/exam-sessions/live?session_id=${s.id}` }] : []),
			{ label: 'Kelas dan ruang', icon: 'classroom', onselect: () => openLinkModal(s) },
			...(canShareToken(undefined, s.status) ? [{ label: 'Ganti token', icon: 'ticket' as const, onselect: () => (toRotate = s) }] : []),
			{ label: 'Nonaktifkan', icon: 'ban', danger: true, onselect: () => (toDelete = s) }
		];
	}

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
		setDuration(examMap.get(examId)?.durasi_menit);
		formClassIds = keepAvailable(formClassIds, classesForExam(examId));
	}

	type DurationChoice = 0 | 60 | 90 | 120;
	const durationOptions: ReadonlyArray<SelectOption<DurationChoice>> = [
		{ value: 60, label: '60 menit' },
		{ value: 90, label: '90 menit' },
		{ value: 120, label: '120 menit' },
		{ value: 0, label: 'Lainnya' }
	];
	const formMinutes = $derived.by(() => {
		const minutes = formDuration || Number(formOtherDuration);
		return Number.isInteger(minutes) && minutes >= 1 && minutes <= 1440 ? minutes : 0;
	});
	const windowMinutes = $derived(zone
		? (Date.parse(localInputToRFC3339(formEnd, zone)) - Date.parse(localInputToRFC3339(formStart, zone))) / 60_000 : 0);

	function sessionMinutes(s: ExamSession): number | undefined {
		return s.durasi_menit ?? examMap.get(s.exam_id)?.durasi_menit;
	}

	function setDuration(minutes = 90): void {
		formDuration = durationOptions.find((o) => o.value === minutes)?.value ?? 0;
		formOtherDuration = formDuration ? '' : String(minutes);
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
		{ value: 'allow_legacy_embedded', label: 'Izinkan soal yang memuat kunci jawaban' },
		{ value: 'forbid_client_key', label: 'Larang kunci dikirim ke perangkat siswa' }
	];

	const examOptions = $derived<ReadonlyArray<SelectOption<number>>>([
		{ value: 0, label: 'Pilih ujian' },
		...exams.map((ex) => ({
			value: ex.id,
			label: ex.soal_package_id ? ex.nama : `${ex.nama} (belum ada soal)`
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
		return wave || examName || 'Ujian terjadwal';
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
			// Makeup exams have their own page; here they appear on the board only.
			sessions = Array.isArray(sRes.data) ? sRes.data.filter((s) => !s.susulan_id) : [];
			boardVersion++;
			exams = Array.isArray(eRes.data) ? eRes.data : [];
			packages = Array.isArray(pRes.data) ? pRes.data : [];
			classes = Array.isArray(cRes.data) ? cRes.data : [];
			rooms = Array.isArray(rRes.data) ? rRes.data : [];
		} catch (err: unknown) {
			loadError = getErrorMessage(err, 'Gagal memuat jadwal ujian.');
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
		setDuration(readyExam?.durasi_menit);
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
		setDuration(sessionMinutes(s));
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
		if (!formMinutes) {
			toastState.error('Isi lama ujian antara 1 sampai 1440 menit.');
			return;
		}
		if (!editingId && formClassIds.size === 0) {
			toastState.error('Pilih minimal satu kelas yang akan mengikuti jadwal ini.');
			return;
		}
		if (targetStatus === 'aktif' && !canActivateForm) {
			toastState.error('Jadwal hanya dapat diaktifkan jika ujian punya soal dan minimal satu kelas.');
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
			const fallbackName = selectedExam?.nama?.trim() || 'Jadwal 1';
			const payload = {
				exam_id: Number(formExamId),
				nama: formNama.trim() || fallbackName,
				waktu_mulai: localInputToRFC3339(formStart, zone ?? undefined),
				waktu_selesai: localInputToRFC3339(formEnd, zone ?? undefined),
				durasi_menit: formMinutes,
				token: formToken.trim().toUpperCase(),
				status: targetStatus,
				key_exposure_policy: formKeyPolicy,
				kelas_ids: Array.from(keepAvailable(formClassIds, editableClasses)),
				ruang_ids: Array.from(formRoomIds)
			};
			if (editingId) {
				await apiRequest(`/admin/exam-sessions/${editingId}`, { method: 'PUT', body: payload });
				toastState.success('Jadwal ujian berhasil diperbarui.');
			} else {
				await apiRequest('/admin/exam-sessions', { method: 'POST', body: payload });
				toastState.success(
					targetStatus === 'aktif'
						? 'Jadwal ujian dibuat dan langsung diaktifkan.'
						: targetStatus === 'draft' ? 'Draf jadwal tersimpan.' : 'Jadwal ujian berhasil dijadwalkan.'
				);
			}
			showModal = false;
			await loadAll();
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Gagal menyimpan jadwal ujian.'));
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
			toastState.success(`Jadwal ${displaySessionName(s)} ${target === 'aktif' ? 'kini aktif' : 'selesai'}.`);
			await loadAll();
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Gagal mengubah status jadwal.'));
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
			toastState.error('Jadwal aktif wajib memiliki minimal satu kelas.');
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
			toastState.success(`Jadwal ${displaySessionName(toDelete)} dinonaktifkan.`);
			toDelete = null;
			await loadAll();
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Gagal menonaktifkan jadwal.'));
		} finally {
			deleting = false;
		}
	}

	onMount(() => {
		const timer = setInterval(() => (now = Date.now()), 30000);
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
		return () => clearInterval(timer);
	});
</script>

<svelte:head>
	<title>Jadwal ujian | Aether CBT</title>
</svelte:head>

<div class="flex flex-col gap-6">
	<PageHead title="Jadwal ujian">
		{#if handoff}
			<Button variant="secondary" disabled={loading || Boolean(loadError)} onclick={() => selectedWave = 0}>
				<Icon name="server" size={16} /> Pindah server
			</Button>
		{/if}
		<Button disabled={loading || Boolean(loadError)} onclick={openCreate}><Icon name="calendar-plus" size={16} /> Buat jadwal</Button>
	</PageHead>

	<div><SegmentedControl ariaLabel="Tampilan jadwal" options={layoutOptions} bind:value={layout} /></div>

	{#if layout === 'board'}
		<ExamBoard {sessions} version={boardVersion} onincomplete={() => { layout = 'list'; view = 'open'; }} />
	{:else}
	<section class="card overflow-hidden">
		{#if loading}
			<Spinner label="Memuat jadwal ujian…" />
		{:else if loadError}
			<LoadIssue message={loadError} retry={loadAll} />
		{:else if sessions.length === 0}
			<EmptyState icon="calendar" title="Belum ada jadwal ujian" />
		{:else}
			<PageWindow items={listed} unit="jadwal" placeholder="Cari ujian, kelas, atau ruang"
				searchText={(row) => [row.nama, row.exam_nama, row.mapel_nama, row.kelas_names, row.ruang_names, row.guru_nama, row.tryout_nama, statusLabel(shownStatus(row))].join(' ')}>
				{#snippet filters()}
					<SegmentedControl compact ariaLabel="Waktu jadwal" options={viewOptions} bind:value={view} />
				{/snippet}
				{#snippet children(visible)}
					{#each byDay(visible) as group (group.day)}
						<section>
							<h2 class="day">{group.day}</h2>
							<ul>
								{#each group.rows as s (s.id)}
									{@const transfer = transfers.get(s.id)}
									{@const locked = transfer && transfer.state !== 'active'}
									{@const examName = s.exam_nama || examMap.get(s.exam_id)?.nama || displaySessionName(s)}
									<li class="row">
										<p class="time tabular">{clock(s.waktu_mulai)}<span>{endLabel(s)}</span></p>
										<div class="exam">
											<SubjectMark name={s.mapel_nama || examName} />
											<div class="min-w-0">
												<h3>{examName}</h3>
												<p class="meta">
													{#if s.nama && s.nama.trim() !== examName.trim()}{`${s.nama}, `}{/if}{s.kelas_names?.join(', ') || (s.guru_nama ? `${s.peserta_ids?.length ?? 0} siswa` : 'Kelas belum dipilih')}{#if s.ruang_names?.length}<span class="mx-1.5" aria-hidden="true">/</span>{s.ruang_names.join(', ')}{/if}
												</p>
												{#if s.guru_nama}<p class="meta">Diadakan oleh {s.guru_nama}</p>{:else if s.tryout_id}<p class="meta"><a class="font-medium text-[var(--accent)] hover:underline" href={`/admin/tryouts?id=${s.tryout_id}`}>{s.tryout_nama}</a>{#if s.pilihan}, mapel pilihan{/if}</p>{/if}
												{#if s.blocking_reason}<p class="t-sm mt-0.5 text-[var(--status-danger)]">{s.blocking_reason}</p>{/if}
												{#if s.package_check_errors}<p class="t-sm mt-0.5 text-[var(--status-danger)]">Soal bermasalah, periksa sebelum ujian</p>{/if}
											</div>
										</div>
										<div class="token">
											{#if canShareToken(transfer?.state, s.status)}
												<button type="button" class="copy pressable ui-transition tabular" aria-label={`Salin token ${displaySessionName(s)}`}
													onclick={async () => { if (await copyText(s.token)) toastState.success('Token ujian disalin.'); }}>
													{s.token}<Icon name="copy" size={14} />
												</button>
											{:else if transfer?.state === 'assigned'}
												<span class="meta">Di server tujuan</span>
											{/if}
										</div>
										<div class="state">
											{#if !locked}{@const state = transfer ? s.status : shownStatus(s)}<StatusBadge tone={statusTone(state)}>{statusLabel(state)}</StatusBadge>{/if}
											{#if transfer}<p class="meta">{handoffStep(transfer, s.status)?.label}</p>{/if}
										</div>
										<div class="act">
											{#if transfer}
												<Button variant="secondary" size="sm" onclick={() => selectedWave = s.id}>Serah terima</Button>
											{/if}
											{#if view === 'open' && !locked && !managed(s) && (s.status === 'terjadwal' || s.status === 'draft') && !s.blocking_reason}
												<Button variant="secondary" size="sm" disabled={activating !== null} loading={activating === s.id} onclick={() => void setSessionStatus(s, 'aktif')}>Aktifkan</Button>
											{/if}
											{#if !transfer && (s.status === 'aktif' || managed(s)) && (view === 'open' || managed(s))}
												<LinkButton variant="secondary" size="sm" href={`/admin/exam-sessions/live?session_id=${s.id}`}>Pantau</LinkButton>
											{/if}
											{#if transfer?.state === 'active' && s.status === 'aktif'}
												<Button variant="secondary" size="sm" disabled={activating !== null} onclick={() => finishing = s}>Selesaikan</Button>
											{/if}
										</div>
										{#if !transfer && !managed(s)}<div class="more"><RowMenu label={displaySessionName(s)} actions={rowActions(s)} /></div>{/if}
									</li>
								{/each}
							</ul>
						</section>
					{/each}
				{/snippet}
			</PageWindow>
		{/if}
	</section>
	{/if}
</div>

{#if finishing}
	<ConfirmDialog open title="Selesaikan jadwal?"
		message={displaySessionName(finishing) + ' akan ditutup. Pastikan semua siswa sudah selesai mengirim jawaban.'}
		confirmLabel="Selesaikan" variant="primary" loading={activating !== null}
		onconfirm={() => { if (finishing) void setSessionStatus(finishing, 'selesai'); }} oncancel={() => finishing = null} />
{/if}

{#if selectedWave !== null}
	<HandoffDialog {sessions} zone={zone ?? undefined} initial={selectedWave} onclose={closeHandoff} />
{/if}

<Modal bind:open={showModal} title={editingId ? 'Ubah jadwal ujian' : 'Buat jadwal ujian'} size="lg">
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
					Pilih soal di Daftar ujian sebelum menjadwalkan jadwal ini.
				</p>
			{:else if selectedPackage}
				{@const reminder = blueprintReminder(selectedExam?.blueprint_count, selectedExam?.question_count)}
				{#if reminder}
					<p class="t-sm text-[var(--status-warning)]">{reminder}. Ujian tetap bisa dijadwalkan.</p>
				{/if}
				<div class="flex flex-col gap-related rounded-lg border border-[var(--border-default)] bg-[var(--bg-subtle)] p-compact">
					<div class="flex flex-wrap items-center gap-2">
						<StatusBadge tone={selectedPackage.answer_key_status === 'full' ? 'success' : selectedPackage.answer_key_status === 'partial' ? 'warning' : 'neutral'}>
							{selectedPackage.answer_key_status === 'full'
								? 'Dinilai otomatis'
								: selectedPackage.answer_key_status === 'partial'
									? 'Sebagian dinilai otomatis'
									: 'Nilai dari perangkat siswa'}
						</StatusBadge>
						<StatusBadge tone={selectedPackage.client_key_exposure === 'server_only' ? 'success' : 'warning'}>
							{selectedPackage.client_key_exposure === 'server_only'
								? 'Kunci jawaban aman'
								: 'Kunci jawaban ikut di soal'}
						</StatusBadge>
					</div>
					{#if selectedPackage.client_key_exposure !== 'server_only'}
						<p class="t-dense text-[var(--text-secondary)]">
							Berkas soal ini mungkin membawa kunci jawaban ke perangkat siswa.
						</p>
					{/if}
				</div>
			{/if}
		</div>

		<div class="flex flex-col gap-related">
			<Select label="Kerahasiaan kunci jawaban" options={keyPolicyOptions} bind:value={formKeyPolicy} />

			{#if selectedPolicyBlocked}
				<p class="t-sm rounded-lg border border-[var(--status-danger)]/40 bg-[var(--status-danger-soft)] px-compact py-related text-[var(--status-danger)]">
					Jadwal tidak bisa diaktifkan. Berkas soal ini memuat kunci jawaban.
				</p>
			{:else if formKeyPolicy === 'unspecified'}
				<p class="t-dense text-[var(--text-muted)]">
					Jadwal tetap dapat diaktifkan dengan peringatan.
				</p>
			{/if}
		</div>

		<Input
			label="Nama jadwal (opsional)"
			bind:value={formNama}
			placeholder={selectedExam ? `Kosongkan untuk memakai: ${selectedExam.nama}` : 'Contoh: Sesi pagi'}
		/>

		<div class="grid grid-cols-1 gap-field sm:grid-cols-2">
			<Input label={'Waktu mulai ('+zoneLabel+')'} type="datetime-local" bind:value={formStart} required />
			<Input label={'Waktu selesai ('+zoneLabel+')'} type="datetime-local" bind:value={formEnd} required />
			<Select label="Lama ujian" options={durationOptions} bind:value={formDuration} required />
			{#if formDuration === 0}
				<Input label="Lama ujian (menit)" type="number" min="1" max="1440" bind:value={formOtherDuration} required />
			{/if}
			{#if formMinutes > windowMinutes && windowMinutes > 0}
				<p class="t-sm text-[var(--status-warning)] sm:col-span-2">Jadwal ini hanya terbuka {windowMinutes} menit. Jawaban terkirim otomatis saat waktu selesai, jadi siswa tidak mendapat {formMinutes} menit penuh.</p>
			{:else}
				<p class="t-sm text-[var(--text-muted)] sm:col-span-2">Dihitung sejak siswa mulai. Saat waktunya habis, jawaban terkirim otomatis.</p>
			{/if}
		</div>

		<TokenField label="Token ujian" bind:value={formToken} required />

		<div class="grid grid-cols-1 gap-field border-t border-[var(--border-default)] pt-field sm:grid-cols-2">
			<div>
				<p class="t-sm font-semibold text-[var(--text-primary)]">Kelas (pilih minimal satu)</p>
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
			<Select label="Status jadwal" options={editStatusOptions} bind:value={formStatus} />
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
	title={`Kelas dan ruang ${linkTarget ? displaySessionName(linkTarget) : ''}`}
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
		<Button type="submit" form="link-participants-form" variant="primary" loading={linking}>Simpan</Button>
	{/snippet}
</Modal>

<ConfirmDialog
	open={pendingLongWindowSubmit !== null}
	title="Rentang waktu lebih dari satu hari?"
	message="Waktu ujian ini melebihi 24 jam. Pastikan tanggal mulai dan selesai sudah benar sebelum menyimpan."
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
	title="Ganti token ujian"
	size="sm"
	onclose={() => (toRotate = null)}
>
	<div class="flex flex-col gap-4">
		<p class="t-sm text-[var(--text-secondary)]">
			Token ujian untuk <strong class="text-[var(--text-primary)]">{toRotate ? displaySessionName(toRotate) : ''}</strong> akan diganti. Siswa yang belum masuk harus menggunakan token baru.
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
			<Icon name="ticket" size={14} />
			<span>Ganti token</span>
		</Button>
	{/snippet}
</Modal>

<ConfirmDialog
	open={toDelete !== null}
	title="Nonaktifkan jadwal ujian?"
	message={`Jadwal ${toDelete ? displaySessionName(toDelete) : ''} akan dinonaktifkan dari jadwal.`}
	confirmLabel="Nonaktifkan"
	loading={deleting}
	onconfirm={confirmDelete}
	oncancel={() => (toDelete = null)}
/>

<style>
	.day { padding: .5rem 1.25rem; font-size: var(--text-sm); font-weight: 600; background: var(--bg-canvas); border-bottom: 1px solid var(--border-default); }
	section + section > .day { border-top: 1px solid var(--border-default); }
	.row { position: relative; display: grid; grid-template-columns: 3.25rem minmax(0, 1fr) auto; align-items: center; gap: .375rem .75rem; padding: .875rem 1rem; }
	.row + .row { border-top: 1px solid var(--border-default); }
	.time { align-self: start; font-weight: 600; line-height: 1.35; }
	.time span { display: block; font-size: var(--text-sm); font-weight: 400; color: var(--text-muted); }
	.exam { display: flex; align-items: center; gap: .75rem; min-width: 0; grid-column: 2 / -1; padding-right: 2rem; }
	h3 { font-size: var(--text-body); font-weight: 600; line-height: 1.35; }
	.meta { font-size: var(--text-sm); color: var(--text-muted); overflow-wrap: anywhere; }
	.token { grid-column: 2; }
	.state { grid-column: 3; text-align: right; }
	.act { grid-column: 2 / -1; display: flex; flex-wrap: wrap; gap: .5rem; }
	.act:not(:has(:global(*))) { display: none; }
	.more { position: absolute; top: .5rem; right: .5rem; }
	.copy { display: inline-flex; align-items: center; gap: .5rem; min-height: 2.25rem; margin-left: -.5rem; padding-inline: .5rem; border-radius: .5rem; font-weight: 600; letter-spacing: .04em; color: var(--accent); }
	.copy:hover { background: var(--accent-soft); }
	@media (pointer: coarse) { .copy { min-height: 2.75rem; } }
	@media (min-width: 64rem) {
		.row { grid-template-columns: 3.5rem minmax(0, 1fr) 7.5rem 7rem 6.5rem 2.25rem; padding: .75rem 1.25rem; }
		.row:hover { background: var(--bg-canvas); }
		.exam { grid-column: 2; padding-right: 0; }
		.token { grid-column: 3; }
		.state { grid-column: 4; text-align: left; }
		.act { grid-column: 5; justify-content: end; }
		.act:not(:has(:global(*))) { display: flex; }
		.more { position: static; grid-column: 6; }
	}
</style>
