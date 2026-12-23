<script lang="ts">
	import { onDestroy, onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { apiRequest, studentLoginQrUrl } from '#lib/api/client.js';
	import { authState } from '#lib/stores/auth.svelte.js';
	import { toastState } from '#lib/stores/toast.svelte.js';
	import type {
		ForceSubmitResponseData,
		LiveStudentStatus,
		RoomSessionSummary,
		StudentLiveState,
		SupervisorRoomStatusData
	} from '#lib/types/api.js';
	import { subjectHue } from '#lib/utils/subject.js';
	import { copyText } from '#lib/utils/clipboard.js';
	import { supervisionRedirect } from '#lib/utils/portal.js';
	import { getErrorMessage } from '#lib/utils/errors.js';
	import { loadSchoolTimezone } from '#lib/api/school.js';
	import { formatDateTime, formatScore, formatTime, toLocalDateTimeInput, schoolZoneLabel, type SchoolTimezone } from '#lib/utils/format.js';
	import ProctorAttendance from '#lib/components/staffing/ProctorAttendance.svelte';
	import SubmissionFailuresBanner from '#lib/components/domain/SubmissionFailuresBanner.svelte';
	import AccountMenu from '#lib/components/ui/AccountMenu.svelte';
	import Avatar from '#lib/components/ui/Avatar.svelte';
	import BrandMark from '#lib/components/ui/BrandMark.svelte';
	import Button from '#lib/components/ui/Button.svelte';
	import LinkButton from '#lib/components/ui/LinkButton.svelte';
	import ConfirmDialog from '#lib/components/ui/ConfirmDialog.svelte';
	import EmptyState from '#lib/components/ui/EmptyState.svelte';
	import Icon from '#lib/components/ui/Icon.svelte';
	import Input from '#lib/components/ui/Input.svelte';
	import Modal from '#lib/components/ui/Modal.svelte';
	import PasswordField from '#lib/components/ui/PasswordField.svelte';
	import StatusBadge, { type StatusTone } from '#lib/components/ui/StatusBadge.svelte';
	import Select, { type SelectOption } from '#lib/components/ui/Select.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';

	type FilterMode = 'all' | StudentLiveState;

	let loading = $state(true);
	let zone = $state<SchoolTimezone | null>(null);
	const zoneLabel = $derived(zone ? schoolZoneLabel(zone) : '');
	let hasLinkedSession = $state(false);
	let activeSessions = $state<RoomSessionSummary[]>([]);
	let selectedSessionId = $state<number>(0);
	let students = $state<LiveStudentStatus[]>([]);
	let searchQuery = $state('');
	let statusFilter = $state<FilterMode>('all');
	let lastUpdated = $state<string>('-');

	let projection = $state<number | null>(null);
	let roomError = $state('');
	let roomName = $state('');
	let actionsFor = $state<number | null>(null);
	let switching = $state(false);
	let savingPresence = $state(false);
	let qrFailed = $state(false);
	const selectedStudent = $derived(students.find((s) => s.id === actionsFor));
	const canAct = $derived(!roomError && !switching);
	const numericOrder = new Intl.Collator('id-ID', { numeric: true });
	let showPasswordModal = $state(false);
	let currentPassword = $state('');
	let newPassword = $state('');
	let passwordSaving = $state(false);

	let confirmAction = $state<{
		type: 'unlock' | 'reset';
		student: LiveStudentStatus;
	} | null>(null);
	let forceSubmitTarget = $state<LiveStudentStatus | null>(null);
	let forceSubmitMode = $state<'trigger' | 'close'>('trigger');
	let transferTarget = $state<LiveStudentStatus | null>(null);
	let transferReason = $state('');
	let actionLoading = $state(false);
	let failuresBanner = $state<SubmissionFailuresBanner | null>(null);

	let pollTimer: ReturnType<typeof setInterval> | null = null;
	let inFlight = false;
	let queuedRefresh = false;
	let requestNumber = 0;

	// Locked students are listed only under "Perlu dibantu", so the filters skip them.
	const filterOptions: ReadonlyArray<{ value: FilterMode; label: string }> = [
		{ value: 'all', label: 'Semua' },
		{ value: 'in_progress', label: 'Mengerjakan' },
		{ value: 'submitted', label: 'Selesai' },
		{ value: 'not_logged_in', label: 'Belum masuk' },
		{ value: 'closed_no_submission', label: 'Diakhiri tanpa jawaban' }
	];

	const needsHelp = (s: LiveStudentStatus): boolean => s.locked && s.status !== 'submitted';
	const actionable = (s: LiveStudentStatus): boolean => s.is_logged_in && s.status !== 'submitted';
	const helpList = $derived(students.filter(needsHelp));
	const calmList = $derived(students.filter((s) => !needsHelp(s)));

	const activeSession = $derived(
		activeSessions.find((s) => s.id === selectedSessionId) ?? activeSessions[0] ?? null
	);

	// In a makeup exam the students of one room sit different subjects.
	const makeup = $derived(activeSession?.susulan === true);

	const sessionOptions = $derived<SelectOption<number>[]>(
		activeSessions.map((s) => ({
			value: s.id,
			label:
				s.exam_nama && s.nama && s.exam_nama.toLowerCase() !== s.nama.toLowerCase()
					? `${s.exam_nama} (${s.nama})`
					: s.exam_nama || s.nama || `Jadwal ujian #${s.id}`
		}))
	);

	const counts = $derived.by(() => {
		const tally: Record<FilterMode, number> = {
			all: calmList.length, not_logged_in: 0, in_progress: 0, locked: 0, submitted: 0, closed_no_submission: 0
		};
		for (const student of calmList) tally[student.status]++;
		return tally;
	});

	const searchTerm = $derived(searchQuery.trim().toLowerCase());

	function matchesSearch(s: LiveStudentStatus): boolean {
		return (
			s.nama_peserta.toLowerCase().includes(searchTerm) ||
			s.no_id.toLowerCase().includes(searchTerm) ||
			s.nama_kelas.toLowerCase().includes(searchTerm) ||
			(makeup && (s.nama_mapel ?? '').toLowerCase().includes(searchTerm))
		);
	}

	const filteredStudents = $derived(
		calmList.filter((s) => (statusFilter === 'all' || s.status === statusFilter) && matchesSearch(s))
	);
	// Search also reports matches that are listed under "Perlu dibantu".
	const helpMatches = $derived(searchTerm ? helpList.filter(matchesSearch).length : 0);

	function sessionTime(s: RoomSessionSummary): string {
        if (!zone) return '';
        const date = (iso: string) => toLocalDateTimeInput(iso, zone ?? undefined).slice(0,10);
        const end = date(s.waktu_mulai) === date(s.waktu_selesai)
            ? formatTime(s.waktu_selesai, zone).slice(0,5)
            : formatDateTime(s.waktu_selesai, zone);
        return formatDateTime(s.waktu_mulai, zone) + ' – ' + end + ' ' + zoneLabel;
    }

	function statusLabel(state: StudentLiveState): string {
		switch (state) {
			case 'in_progress':
				return 'Mengerjakan';
			case 'locked':
				return 'Terkunci';
			case 'submitted':
				return 'Selesai';
			case 'closed_no_submission':
				return 'Diakhiri tanpa jawaban';
			default:
				return 'Belum masuk';
		}
	}

	const statusTone: Record<StudentLiveState, StatusTone> = {
		in_progress: 'accent',
		locked: 'warning',
		submitted: 'success',
		closed_no_submission: 'warning',
		not_logged_in: 'neutral'
	};

	const share = $derived([
		{ key: 'submitted', label: 'Selesai', count: counts.submitted },
		{ key: 'working', label: 'Mengerjakan', count: counts.in_progress },
		{ key: 'help', label: 'Perlu dibantu', count: helpList.length },
		{ key: 'closed', label: 'Diakhiri tanpa jawaban', count: counts.closed_no_submission },
		{ key: 'absent', label: 'Belum masuk', count: counts.not_logged_in }
	].filter((part) => part.count > 0));

	// Scores stay hidden until asked for, and hide again whenever the page is opened.
	let showScores = $state(false);
	const hasScores = $derived(students.some((s) => scoreText(s)));
	function scoreText(s: LiveStudentStatus): string {
		if (!s.awaiting_correction) return formatScore(s.nilai);
		return formatScore(s.nilai_sementara) || 'Menunggu koreksi';
	}

	// Keep one consistent selection, roster and token even when a poll finishes late.
	async function fetchLiveRoom(initial = false, requestedId = selectedSessionId): Promise<void> {
		if (inFlight && requestedId === selectedSessionId) {
			if (actionLoading) queuedRefresh = true;
			return;
		}
		const request = ++requestNumber;
		inFlight = true;
		switching = requestedId !== selectedSessionId;
		try {
			const query = requestedId > 0 ? `?session_id=${requestedId}` : '';
			const [res, loadedZone] = await Promise.all([
                apiRequest<SupervisorRoomStatusData>(`/supervisor/cockpit${query}`),
                zone ? Promise.resolve(zone) : loadSchoolTimezone()
            ]);
			if (request !== requestNumber) return;
			zone = loadedZone;
			const payload = res.data;
			const nextId = payload.selected_session_id ?? 0;
			if (selectedSessionId !== nextId) {
				searchQuery = '';
				statusFilter = 'all';
				actionsFor = null;
			}
			roomError = '';
			roomName = payload.room_name || 'Ruang ujian';
			hasLinkedSession = Boolean(payload.has_linked_session);
			activeSessions = Array.isArray(payload.active_sessions) ? payload.active_sessions : [];
			selectedSessionId = nextId;
			students = (Array.isArray(payload.students) ? payload.students : [])
				.sort((a, b) => numericOrder.compare(a.no_id, b.no_id));
			if (!initial) void failuresBanner?.refresh();
			lastUpdated = formatTime(new Date().toISOString(), zone);
		} catch (err: unknown) {
			if (request === requestNumber) {
				students = []; activeSessions = []; selectedSessionId = 0;
				hasLinkedSession = false; projection = null; actionsFor = null;
				confirmAction = null; forceSubmitTarget = null; transferTarget = null;
				roomError = getErrorMessage(err, 'Gagal memuat status ruang ujian.', 'supervisor');
			}
		} finally {
			if (request === requestNumber) {
				inFlight = false;
				loading = false;
				switching = false;
				if (queuedRefresh) {
					queuedRefresh = false;
					void fetchLiveRoom();
				}
			}
		}
	}

	function handleSessionChange(nextId: number): void {
		void fetchLiveRoom(false, nextId);
	}

	function openAction(student: LiveStudentStatus, type: 'unlock' | 'reset' | 'transfer' | 'trigger' | 'close'): void {
		actionsFor = null;
		const target = { ...student, session_id: student.session_id ?? selectedSessionId };
		if (type === 'transfer') openTransfer(target);
		else if (type === 'trigger' || type === 'close') openForceSubmit(target, type);
		else confirmAction = { type, student: target };
	}

	function targetCurrent(student: LiveStudentStatus): boolean {
		return canAct && (makeup || student.session_id === selectedSessionId) &&
			students.some((s) => s.id === student.id && (s.session_id ?? selectedSessionId) === student.session_id && s.is_logged_in && s.status !== 'submitted');
	}

	async function executeConfirmAction(): Promise<void> {
		if (!confirmAction || actionLoading) return;
		if (!targetCurrent(confirmAction.student)) {
			toastState.warning('Status siswa berubah. Periksa kembali daftar siswa.');
			return;
		}
		const { type, student } = confirmAction;
		actionLoading = true;
		try {
			const endpoint = type === 'unlock' ? '/supervisor/unlock' : '/supervisor/reset';
			await apiRequest(endpoint, {
				method: 'POST',
				body: {
					peserta_id: student.id,
					session_id: student.session_id ?? selectedSessionId,
					mapel_id: student.mapel_id ?? 0
				}
			});
			toastState.success(
				type === 'unlock'
					? `Kunci ${student.nama_peserta} sudah dibuka.`
					: `Ujian ${student.nama_peserta} diulang dari awal. Riwayat lama disimpan.`
			);
			confirmAction = null;
			await fetchLiveRoom(false);
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Tindakan tidak dapat dijalankan.', 'supervisor'));
		} finally {
			actionLoading = false;
		}
	}

	function openTransfer(student: LiveStudentStatus): void {
		transferTarget = student;
		transferReason = '';
	}

	async function executeTransferDevice(): Promise<void> {
		if (!transferTarget || actionLoading) return;
		if (!targetCurrent(transferTarget)) {
			toastState.warning('Status siswa berubah. Periksa kembali daftar siswa.');
			return;
		}
		const reason = transferReason.trim();
		if (!reason) {
			toastState.error('Isi alasan pindah perangkat.');
			return;
		}
		actionLoading = true;
		try {
			await apiRequest('/supervisor/transfer-device', {
				method: 'POST',
				body: {
					peserta_id: transferTarget.id,
					session_id: transferTarget.session_id ?? selectedSessionId,
					reason
				}
			});
			toastState.success(
				`${transferTarget.nama_peserta} dapat masuk di perangkat baru.`
			);
			transferTarget = null;
			transferReason = '';
			await fetchLiveRoom(false);
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Gagal memindahkan perangkat.', 'supervisor'));
		} finally {
			actionLoading = false;
		}
	}

	function openForceSubmit(student: LiveStudentStatus, mode: 'trigger' | 'close'): void {
		forceSubmitTarget = student;
		forceSubmitMode = mode;
	}

	async function executeForceSubmit(): Promise<void> {
		if (!forceSubmitTarget || actionLoading) return;
		if (!targetCurrent(forceSubmitTarget)) {
			toastState.warning('Status siswa berubah. Periksa kembali daftar siswa.');
			return;
		}
		actionLoading = true;
		try {
			const res = await apiRequest<ForceSubmitResponseData>('/supervisor/force-submit', {
				method: 'POST',
				body: {
					peserta_id: forceSubmitTarget.id,
					session_id: forceSubmitTarget.session_id ?? selectedSessionId,
					mode: forceSubmitMode
				}
			});
			if (forceSubmitMode === 'trigger') {
				toastState.success(`Perintah dikirim ke perangkat ${forceSubmitTarget.nama_peserta}. Tunggu status selesai.`);
			} else if (res.data?.has_server_submission) {
				toastState.success(
					`Ujian ${forceSubmitTarget.nama_peserta} diakhiri. Jawabannya sudah diterima (${res.data.receipt_id || 'tersimpan'}).`
				);
			} else {
				toastState.warning(
					`Ujian ${forceSubmitTarget.nama_peserta} diakhiri tanpa jawaban.`
				);
			}
			forceSubmitTarget = null;
			await fetchLiveRoom(false);
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Permintaan tidak dapat diproses.', 'supervisor'));
		} finally {
			actionLoading = false;
		}
	}

	async function handleCopyToken(): Promise<void> {
		const token = activeSession?.token;
		if (!token) return;
		const ok = await copyText(token);
		if (ok) toastState.success('Token ujian disalin.');
		else toastState.warning('Token tidak dapat disalin. Catat secara manual.');
	}

	async function handleChangePassword(e: SubmitEvent): Promise<void> {
		e.preventDefault();
		if (!currentPassword || newPassword.length < 8) {
			toastState.error('Kata sandi baru minimal 8 karakter.');
			return;
		}
		passwordSaving = true;
		try {
			await apiRequest('/me', {
				method: 'PUT', raw401: true,
				body: {
					current_password: currentPassword,
					new_password: newPassword
				}
			});
			toastState.success('Kata sandi diperbarui. Silakan masuk kembali.');
			showPasswordModal = false;
			await handleLogout();
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Gagal mengganti kata sandi.', 'password'));
		} finally {
			passwordSaving = false;
		}
	}

	function openPasswordModal(): void {
		currentPassword = '';
		newPassword = '';
		showPasswordModal = true;
	}

	async function handleLogout(): Promise<void> {
		authState.logout();
		await goto('/teacher/login', { replaceState: true });
	}

	function project(dialog: HTMLDialogElement) {
		dialog.showModal();
		return { destroy() { dialog.close(); } };
	}

	onMount(() => {
		const redirect = supervisionRedirect(authState.isAuthenticated, authState.role, authState.staffingId);
		if (redirect) {
			void goto(redirect, { replaceState: true });
			return;
		}
		void fetchLiveRoom(true);

		pollTimer = setInterval(() => {
			if (!document.hidden) {
				void fetchLiveRoom(false);
			}
		}, 4000);
	});

	onDestroy(() => {
		if (pollTimer) clearInterval(pollTimer);
	});
</script>

<svelte:head>
	<title>Pengawas ruang | Aether CBT</title>
</svelte:head>

<header class="border-b border-[var(--border-default)] bg-[var(--bg-surface)]">
	<div class="mx-auto flex min-h-14 max-w-[76rem] flex-wrap items-center justify-between gap-x-2 px-4 sm:px-6">
		<BrandMark size="sm" />
		<div class="flex items-center gap-1">
			<LinkButton href="/teacher" variant="ghost" size="sm"><Icon name="arrow-left" size={16} /> Jadwal saya</LinkButton>
			<AccountMenu
				name={authState.user?.full_name || authState.user?.username || 'Guru'}
				actions={[{ label: 'Ganti kata sandi', icon: 'key', onselect: openPasswordModal }]}
				onlogout={handleLogout}
			/>
		</div>
	</div>
</header>

<main class="mx-auto max-w-[76rem] px-4 py-5 [overflow-wrap:anywhere] sm:px-6 sm:py-8">
	<div class="room">
		<div class="min-w-0">
			<h1 class="t-section">{roomName || 'Ruang ujian'}</h1>
			{#if !loading && activeSession}
				{#if activeSessions.length > 1}
					<Select class="mt-2 max-w-sm" options={sessionOptions} ariaLabel="Pilih jadwal ujian" value={selectedSessionId} disabled={switching || savingPresence} onchange={handleSessionChange} />
				{:else}
					<h2 class="t-body mt-1 font-medium text-[var(--text-secondary)]">{sessionOptions[0]?.label}</h2>
				{/if}
				{#if activeSession.has_package === false}
					<p class="t-sm font-medium text-[var(--status-warning)]">Soal belum tersedia. Hubungi admin.</p>
				{/if}
			{/if}
		</div>
		<div class="tools">
			{#if lastUpdated !== '-'}
				<span class="t-sm tabular mr-1 text-[var(--text-muted)]">Diperbarui {lastUpdated}</span>
			{/if}
			<Button variant="secondary" disabled={loading || switching} onclick={() => void fetchLiveRoom()} aria-label="Muat ulang status ruang">
				<Icon name="refresh" size={16} /> Muat ulang
			</Button>
			<LinkButton href="/supervisor/documents" variant="secondary"><Icon name="file-text" size={16} /> Dokumen ujian</LinkButton>
		</div>
	</div>

	{#if roomError}
		<p role="alert" class="t-body mt-4 rounded-xl bg-[var(--status-warning-soft)] p-4 text-[var(--status-warning)]">
			{roomError} {lastUpdated === '-' ? 'Status ruang belum tersedia.' : 'Data belum diperbarui. Tindakan untuk siswa dijeda.'}
		</p>
	{/if}

	{#if loading}
		<Spinner label="Memuat status ruang ujian…" />
	{:else if !hasLinkedSession}
		{#if !roomError}
			<EmptyState icon="calendar" title="Belum ada jadwal ujian di ruang ini" description="Hubungi admin jika seharusnya sudah ada." />
		{/if}
	{:else}
		<div class="board">
		<div class="stack main-column">
			{#if !switching && helpList.length > 0}
				<section aria-labelledby="help-heading" class="card help">
					<h2 id="help-heading" class="card-title"><Icon name="lock" size={16} /> Perlu dibantu <span class="tabular">{helpList.length}</span></h2>
					<ul>
						{#each helpList as s (s.id)}
							{#snippet who()}
								<Avatar name={s.nama_peserta} />
								<span class="min-w-0">
									<span class="t-body block font-medium">{s.nama_peserta}</span>
									<span class="t-sm block text-[var(--text-muted)]">{s.no_id}, {s.nama_kelas}{#if makeup && s.nama_mapel}, {s.nama_mapel}{/if}</span>
									<span class="t-sm block font-medium text-[var(--status-warning)]">Terkunci{s.tab_switches > 0 ? `, ${s.tab_switches} kali keluar layar` : ''}</span>
								</span>
							{/snippet}
							<li class="flex items-center justify-between gap-3">
								{#if actionable(s)}
									<button type="button" class="flex min-h-11 min-w-0 flex-1 items-center gap-3 rounded-lg text-left disabled:opacity-60" disabled={!canAct} onclick={() => (actionsFor = s.id)} aria-label={`Tindakan lain untuk ${s.nama_peserta}`}>{@render who()}</button>
								{:else}
									<div class="flex min-w-0 flex-1 items-center gap-3">{@render who()}</div>
								{/if}
								<Button disabled={!canAct} onclick={() => openAction(s, 'unlock')} aria-label={'Buka kunci ' + s.nama_peserta}>
									<Icon name="unlock" size={16} /> Buka kunci
								</Button>
							</li>
						{/each}
					</ul>
				</section>
			{/if}

			{#if !roomError}
				<SubmissionFailuresBanner zone={zone ?? undefined} bind:this={failuresBanner} ondecided={() => void fetchLiveRoom()} />
			{/if}

			{#if switching}
				<Spinner label="Mengganti jadwal…" />
			{:else}
				<section aria-label="Daftar siswa" class="card overflow-hidden">
					{#if students.length}
						<div class="progress">
							<div class="bar" aria-hidden="true">
								{#each share as part (part.key)}<span class={part.key} style:flex-grow={part.count}></span>{/each}
							</div>
							<ul class="legend">
								{#each share as part (part.key)}<li><span class="key {part.key}" aria-hidden="true"></span>{part.label} <strong class="tabular">{part.count}</strong></li>{/each}
							</ul>
						</div>
					{/if}
					<div class="filters">
					<div class="relative">
						<Icon name="search" size={17} class="pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 text-[var(--text-muted)]" />
						<input
							type="search"
							bind:value={searchQuery}
							aria-label="Cari nama, nomor, atau kelas"
							placeholder="Cari siswa"
							enterkeyhint="search"
							class="t-body h-10 w-full rounded-lg border border-[var(--border-control)] bg-[var(--bg-surface)] pr-3 pl-10 placeholder:text-[var(--text-muted)] pointer-coarse:h-11"
						/>
					</div>
					<div class="flex flex-wrap gap-1" role="group" aria-label="Filter status siswa">
						{#each filterOptions as option (option.value)}
							{#if option.value === 'all' || counts[option.value] > 0 || statusFilter === option.value}
								<button type="button" aria-pressed={statusFilter === option.value} onclick={() => (statusFilter = option.value)}
									class="ui-transition pressable t-sm min-h-9 rounded-lg px-3 font-medium pointer-coarse:min-h-11 {statusFilter === option.value
										? 'bg-[var(--accent-soft)] text-[var(--accent)]'
										: 'text-[var(--text-muted)] hover:bg-[var(--bg-subtle)] hover:text-[var(--text-primary)]'}">
									{option.label} <span class="tabular ml-0.5 opacity-70">{counts[option.value]}</span>
								</button>
							{/if}
						{/each}
					</div>
					{#if hasScores}
						<Button variant="secondary" size="sm" class="show-scores" aria-pressed={showScores} onclick={() => (showScores = !showScores)}>
							<Icon name={showScores ? 'eye-off' : 'eye'} size={16} /> {showScores ? 'Sembunyikan nilai' : 'Tampilkan nilai'}
						</Button>
					{/if}
					</div>

					{#if helpMatches > 0}
						<p class="t-sm px-5 pb-3 text-[var(--text-secondary)]" role="status">Ada {helpMatches} siswa yang cocok di bagian Perlu dibantu.</p>
					{/if}

					{#if students.length === 0}
						<EmptyState icon="users" title="Belum ada siswa di jadwal ini" description="Pastikan siswa sudah dimasukkan ke kelas dan ruang untuk jadwal ujian ini." />
					{:else if filteredStudents.length === 0 && helpMatches > 0}
						<!-- The note above already says where the matches are. -->
					{:else if calmList.length === 0}
						<p class="t-body px-5 pb-5 text-[var(--text-muted)]">Semua siswa di jadwal ini ada di bagian Perlu dibantu.</p>
					{:else if filteredStudents.length === 0}
						<EmptyState icon="search" title="Tidak ada siswa yang cocok" description="Ubah kata pencarian atau pilih status lain." />
					{:else}
						<div class="row head t-sm font-medium text-[var(--text-muted)]" aria-hidden="true">
							<span class="who">Siswa</span><span class="class">{makeup ? 'Mapel dan kelas' : 'Kelas'}</span><span class="state">Status</span><span class="exits">Keluar layar</span>{#if showScores}<span class="score">Nilai</span>{/if}
						</div>
						<ul class="divide-y divide-[var(--border-default)] border-t border-[var(--border-default)]">
							{#each filteredStudents as s (s.id)}
								{#snippet cells()}
									<span class="who"><Avatar name={s.nama_peserta} /><span class="min-w-0"><span class="t-body block font-medium">{s.nama_peserta}</span><span class="t-sm tabular block text-[var(--text-muted)]">{s.no_id}</span></span></span>
									<span class="class t-sm text-[var(--text-muted)]">{#if makeup && s.nama_mapel}<span class="subject-tint chip" style:--hue={subjectHue(s.nama_mapel)}>{s.nama_mapel}</span>{/if}<span class="inline-block">{s.nama_kelas}</span></span>
									<span class="state"><StatusBadge tone={statusTone[s.status]}>{statusLabel(s.status)}</StatusBadge></span>
									{#if s.tab_switches > 0}
										<span class="exits t-sm tabular text-[var(--status-warning)]">{s.tab_switches} kali<span class="phone-only">&nbsp;keluar layar</span></span>
									{/if}
									{#if showScores && scoreText(s)}<span class="score t-sm tabular {s.awaiting_correction ? 'text-[var(--text-muted)]' : 'font-semibold'}">{#if !s.awaiting_correction || formatScore(s.nilai_sementara)}<span class="phone-only font-normal text-[var(--text-muted)]">Nilai&nbsp;</span>{/if}{scoreText(s)}{#if formatScore(s.nilai_sementara)}<span class="t-dense block">Sementara, {s.pending_essay_count} esai belum dinilai</span>{/if}</span>{/if}
								{/snippet}
								<li>
									{#if actionable(s)}
										<button type="button" class="row clickable" disabled={!canAct} onclick={() => (actionsFor = s.id)}>
											{@render cells()}
											<Icon name="chevron-down" size={16} class="chevron -rotate-90 text-[var(--text-muted)]" />
											<span class="sr-only">Buka tindakan</span>
										</button>
									{:else}
										<div class="row">{@render cells()}</div>
									{/if}
								</li>
							{/each}
						</ul>
					{/if}
				</section>
			{/if}
		</div>
		<aside class="stack side-column" aria-label="Token dan pengawas">
			{#if activeSession?.token}
				<section class="token-card" aria-labelledby="token-heading">
					<div class="flex items-start justify-between gap-3">
						<div class="min-w-0">
							<h2 id="token-heading" class="quiet">Token ujian</h2>
							<p class="code tabular">{activeSession.token}</p>
						</div>
						<button type="button" class="night-button square ui-transition pressable" disabled={!canAct} onclick={handleCopyToken} aria-label="Salin token ujian" title="Salin token ujian"><Icon name="copy" size={17} /></button>
					</div>
					<p class="quiet tabular mt-3 flex items-center gap-2"><Icon name="clock" size={15} />{sessionTime(activeSession)}</p>
					<button type="button" class="night-button ui-transition pressable mt-4 w-full" disabled={!canAct} onclick={() => { qrFailed = false; projection = selectedSessionId; }}>
						<Icon name="maximize" size={16} /> Tampilkan token
					</button>
				</section>
			{:else if activeSession}
				<p class="card t-sm p-5 text-[var(--text-muted)]">Token belum tersedia</p>
			{/if}
			{#if !roomError && activeSession}
				{#key activeSession.id}
					<div class="attendance-slot"><ProctorAttendance session={activeSession.id} locked={switching} bind:busy={savingPresence} /></div>
				{/key}
			{/if}
		</aside>
		</div>
	{/if}
</main>

{#if projection !== null}
	<dialog use:project aria-label="Proyeksi token ujian" onclose={() => (projection = null)}>
		<div class="screen">
			<div class="flex justify-end">
				<Button variant="secondary" onclick={() => (projection = null)}>Tutup</Button>
			</div>
			{#if activeSession?.token && activeSession.id === projection && !roomError}
				<div class="content">
					<div>
						<h2 class="text-xl font-semibold sm:text-3xl">{sessionOptions.find((s) => s.value === projection)?.label}</h2>
						<p class="tabular my-2 text-[var(--text-secondary)]">{sessionTime(activeSession)}</p>
						<p class="mt-5 text-lg">Token ujian</p>
						<p class="token">{activeSession.token}</p>
					</div>
					{#if qrFailed}
						<p>Kode QR tidak tersedia. Masukkan token di halaman masuk.</p>
					{:else}
						<img src={studentLoginQrUrl(activeSession.token)} alt="Pindai untuk masuk ujian" onerror={() => (qrFailed = true)} />
					{/if}
				</div>
			{:else}
				<h2 class="my-auto text-center text-2xl">Token ujian ini belum dapat ditampilkan.</h2>
			{/if}
		</div>
	</dialog>
{/if}

<Modal open={actionsFor !== null} title="Tindakan untuk siswa" size="sm" onclose={() => (actionsFor = null)}>
	{#if selectedStudent?.is_logged_in && selectedStudent.status !== 'submitted' && canAct}
		{@const target = selectedStudent}
		<p class="t-body font-semibold">{target.nama_peserta}</p>
		<p class="t-sm text-[var(--text-muted)]">{target.no_id}, {target.nama_kelas}{#if makeup && target.nama_mapel}, {target.nama_mapel}{/if}</p>
		<div class="mt-4 grid gap-2">
			<Button variant="secondary" onclick={() => openAction(target, 'transfer')}>Pindah perangkat</Button>
			<Button variant="secondary" onclick={() => openAction(target, 'reset')}>Mulai ulang ujian</Button>
		</div>
		<div class="mt-4 grid gap-2 border-t border-[var(--border-default)] pt-4">
			<Button variant="secondary" onclick={() => openAction(target, 'trigger')}>Kumpulkan jawaban sekarang</Button>
			<p class="t-sm mb-2 text-[var(--text-muted)]">Ujian siswa selesai dengan jawaban yang ada di layarnya.</p>
			<Button variant="danger" onclick={() => openAction(target, 'close')}>Akhiri tanpa jawaban</Button>
			<p class="t-sm text-[var(--text-muted)]">Jawaban yang belum terkirim bisa hilang.</p>
		</div>
	{:else}
		<p>Status siswa berubah atau tidak tersedia. Periksa kembali daftar siswa.</p>
	{/if}
</Modal>

<!-- Change Room Password Modal -->
<Modal bind:open={showPasswordModal} closeOnBackdrop={!passwordSaving} title="Ganti kata sandi" size="sm">
	<form id="sup-pw-form" onsubmit={handleChangePassword} class="flex flex-col gap-4">
		<PasswordField
			label="Kata sandi saat ini"
			bind:value={currentPassword}
			placeholder="Masukkan kata sandi saat ini"
			allowGenerate={false}
			required
		/>
		<PasswordField
			label="Kata sandi baru"
			bind:value={newPassword}
			placeholder="Minimal 8 karakter"
			minlength={8}
			required
		/>
	</form>
	{#snippet footer()}
		<Button variant="secondary" disabled={passwordSaving} onclick={() => (showPasswordModal = false)}>Batal</Button>
		<Button type="submit" form="sup-pw-form" variant="primary" loading={passwordSaving}>Simpan kata sandi</Button>
	{/snippet}
</Modal>

<!-- Force submit / close without answers: the mode is chosen in the actions dialog. -->
<Modal closeOnBackdrop={!actionLoading} open={forceSubmitTarget !== null} onclose={() => (forceSubmitTarget = null)} title={forceSubmitMode === 'trigger' ? 'Kumpulkan jawaban sekarang?' : 'Akhiri tanpa jawaban?'} size="sm">
	{#if forceSubmitTarget}
		<p class="t-body text-[var(--text-secondary)]">
			<strong class="text-[var(--text-primary)]">{forceSubmitTarget.nama_peserta}</strong> ({forceSubmitTarget.no_id}).
			{forceSubmitMode === 'trigger'
				? 'Perangkat siswa diminta mengirim jawaban. Layar ujiannya harus masih terbuka dan tersambung. Periksa statusnya setelah ini.'
				: 'Ujian diakhiri tanpa menunggu perangkat siswa. Jawaban yang belum terkirim bisa hilang. Pakai hanya jika perangkat tidak bisa dipakai lagi.'}
		</p>
	{/if}
	{#snippet footer()}
		<Button variant="secondary" onclick={() => (forceSubmitTarget = null)} disabled={actionLoading}>Batal</Button>
		<Button variant={forceSubmitMode === 'close' ? 'danger' : 'primary'} loading={actionLoading} onclick={executeForceSubmit}>
			{forceSubmitMode === 'trigger' ? 'Kumpulkan jawaban' : 'Akhiri tanpa jawaban'}
		</Button>
	{/snippet}
</Modal>

<!-- Transfer Device Modal -->
<Modal closeOnBackdrop={!actionLoading} open={transferTarget !== null} onclose={() => (transferTarget = null)} title="Pindah perangkat" size="sm">
	{#if transferTarget}
		<div class="flex flex-col gap-3">
			<p class="t-body text-[var(--text-secondary)]">
				Akses <strong class="text-[var(--text-primary)]">{transferTarget.nama_peserta}</strong> ({transferTarget.no_id}) di perangkat lama akan dicabut. Siswa dapat masuk di perangkat baru tanpa mengulang waktu ujian.
			</p>
			<Input
				id="transfer-reason"
				label="Alasan pindah perangkat"
				placeholder="Contoh: komputer siswa mati"
				bind:value={transferReason}
				required
			/>
		</div>
	{/if}
	{#snippet footer()}
		<Button variant="secondary" onclick={() => (transferTarget = null)} disabled={actionLoading}>Batal</Button>
		<Button variant="primary" loading={actionLoading} onclick={() => void executeTransferDevice()}>
			Izinkan pindah
		</Button>
	{/snippet}
</Modal>

<!-- Unlock / Reset Confirmation -->
<ConfirmDialog
	open={confirmAction !== null}
	title={confirmAction?.type === 'unlock' ? 'Buka kunci siswa ini?' : 'Mulai ulang ujian siswa ini?'}
	message={confirmAction?.type === 'unlock'
		? `${confirmAction.student.nama_peserta} dapat melanjutkan ujian.`
		: `${confirmAction?.student.nama_peserta ?? ''} (${confirmAction?.student.no_id ?? ''}) harus mengerjakan dari awal. Pekerjaan lama disimpan sebagai arsip. Jika hanya ganti perangkat, pilih Pindah perangkat agar sisa waktu tetap.`}
	confirmLabel={confirmAction?.type === 'unlock' ? 'Buka kunci' : 'Mulai ulang'}
	variant={confirmAction?.type === 'unlock' ? 'primary' : 'danger'}
	loading={actionLoading}
	onconfirm={executeConfirmAction}
	oncancel={() => (confirmAction = null)}
/>

<style>
	.room { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: .75rem 2rem; }
	.tools { display: flex; flex-wrap: wrap; align-items: center; gap: .5rem; }
	/* On phones: token, help, attendance, then students. On wide screens the side column stands beside the list. */
	.board { display: flex; flex-direction: column; gap: 1rem; margin-top: 1.25rem; }
	.stack { display: flex; flex-direction: column; gap: 1rem; min-width: 0; }
	.main-column, .side-column { display: contents; }
	.token-card { order: 1; }
	.help { order: 2; }
	.attendance-slot { order: 3; }
	.main-column > :global(:not(.help)) { order: 4; }
	.tools > span { width: 100%; order: 1; }

	.token-card { border-radius: .875rem; padding: 1.25rem; color: var(--night-text); background: radial-gradient(130% 120% at 0% 0%, #2B4585 0%, transparent 62%), var(--night); box-shadow: var(--shadow-card); }
	.quiet { font-size: var(--text-sm); font-weight: 500; color: #BECAE6; }
	.code { font-size: 2rem; line-height: 1.2; font-weight: 600; letter-spacing: .12em; white-space: nowrap; }
	.night-button { display: inline-flex; align-items: center; justify-content: center; gap: .5rem; min-height: 2.5rem; padding-inline: 1rem; border-radius: .5rem; font-weight: 500; background: rgb(255 255 255 / 13%); }
	.night-button:hover:not(:disabled) { background: rgb(255 255 255 / 20%); }
	.night-button:disabled { opacity: .5; }
	.night-button:focus-visible { outline-color: #9DB8F5; }
	.square { width: 2.5rem; padding: 0; }

	.help { border-color: color-mix(in srgb, var(--status-warning-vivid) 45%, var(--border-default)); overflow: hidden; }
	.help h2 { display: flex; align-items: center; gap: .5rem; padding: .75rem 1.25rem; color: var(--status-warning); background: var(--status-warning-soft); }
	.help h2 span { margin-left: auto; }
	.help li { padding: .75rem 1.25rem; }
	.help li + li { border-top: 1px solid var(--border-default); }

	.progress { padding: 1.125rem 1.25rem; border-bottom: 1px solid var(--border-default); }
	.bar { display: flex; gap: 3px; height: .625rem; }
	.bar span { min-width: .375rem; flex-basis: 0; border-radius: 3px; }
	.bar span:first-child { border-top-left-radius: 9px; border-bottom-left-radius: 9px; }
	.bar span:last-child { border-top-right-radius: 9px; border-bottom-right-radius: 9px; }
	.legend { display: flex; flex-wrap: wrap; gap: .375rem 1.25rem; margin-top: .75rem; font-size: var(--text-sm); color: var(--text-secondary); }
	.legend li { display: flex; align-items: center; gap: .5rem; }
	.legend strong { font-weight: 600; color: var(--text-primary); }
	.key { width: .625rem; height: .625rem; border-radius: 3px; }
	.submitted { background: var(--status-success-vivid); }
	.working { background: var(--accent-vivid); }
	.help.key, .bar .help { border: 0; background: var(--status-warning-vivid); }
	.closed { background: var(--status-danger); }
	.absent { background: var(--border-strong); }
	.filters { display: grid; gap: .625rem; padding: .875rem 1.25rem; }
	.filters > :global(.show-scores) { justify-self: start; }
	.row {
		display: grid;
		width: 100%;
		grid-template-columns: minmax(0, 1fr) auto 1rem;
		grid-template-areas: 'who state chevron' 'class exits chevron' 'class score chevron';
		align-content: center;
		align-items: center;
		column-gap: .75rem;
		min-height: 3.75rem;
		padding: .625rem 1.25rem;
		text-align: left;
	}
	.clickable:disabled { opacity: .6; }
	.clickable:focus-visible { outline-offset: -2px; }
	@media (hover: hover) {
		.clickable:not(:disabled):hover { background: var(--bg-subtle); }
	}
	.who { grid-area: who; min-width: 0; display: flex; align-items: center; gap: .75rem; }
	.chip { display: inline-block; margin-right: .5rem; padding: .0625rem .5rem; border-radius: .375rem; font-weight: 500; }
	.class { grid-area: class; min-width: 0; align-self: start; padding-left: 3rem; }
	.state { grid-area: state; justify-self: end; text-align: right; }
	.exits { grid-area: exits; justify-self: end; }
	.score { grid-area: score; justify-self: end; max-width: 8.5rem; text-align: right; }
	.row :global(.chevron) { grid-area: chevron; }
	.head { display: none; }
	@media (min-width: 48rem) {
		.tools > span { width: auto; order: 0; }
		.filters { grid-template-columns: minmax(0, 1fr) minmax(12rem, 16rem); align-items: center; }
		.filters > :first-child { order: 1; }
		.filters:has(> :global(.show-scores)) { grid-template-columns: minmax(0, 1fr) minmax(9rem, 14rem) auto; }
		.filters > :global(.show-scores) { order: 2; }
		.row {
			grid-template-columns: minmax(0, 2.2fr) minmax(0, 1fr) minmax(0, 1.3fr) 5.5rem 8rem 1rem;
			grid-template-areas: 'who class state exits score chevron';
		}
		.head { display: grid; min-height: 2.25rem; padding-block: 0; border-top: 1px solid var(--border-default); background: var(--bg-canvas); }
		.class { align-self: center; padding-left: 0; }
		.state, .exits, .score { justify-self: start; text-align: left; }
		.score { justify-self: end; text-align: right; }
		.phone-only { display: none; }
	}
	@media (min-width: 64rem) {
		.board { display: grid; grid-template-columns: minmax(0, 1fr) 20rem; align-items: start; gap: 1.25rem; }
		.main-column { display: flex; }
		.side-column { display: flex; position: sticky; top: 1.25rem; }
	}
	dialog {
		inset: 0; margin: 0; padding: 0; border: 0;
		width: 100%; height: 100dvh;
		max-width: none; max-height: none;
		background: var(--bg-surface); color: var(--text-primary);
	}
	dialog::backdrop { background: var(--bg-surface); }
	.screen { min-height: 100%; display: flex; flex-direction: column; padding: clamp(.75rem, 3vw, 2rem); }
	.content {
		display: grid;
		grid-template-columns: minmax(0, 1fr) auto;
		align-items: center;
		text-align: center;
		margin: auto 3vw;
		gap: 3vw;
		padding-block: 2rem;
		overflow-wrap: anywhere;
	}
	.token { font: 750 clamp(2.5rem, 8vw, 10rem)/1.2 var(--font-sans); letter-spacing: .06em; color: var(--accent); }
	img { width: min(38vw, 65dvh); padding: 1rem; background: white; image-rendering: pixelated; }
	@media (orientation: portrait) {
		.content { grid-template-columns: minmax(0, 1fr); gap: 3rem; justify-items: center; }
		img { width: min(76vw, 42dvh); }
	}
</style>
