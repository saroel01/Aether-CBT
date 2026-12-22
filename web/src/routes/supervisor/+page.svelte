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
	import { copyText } from '#lib/utils/clipboard.js';
	import { supervisionRedirect } from '#lib/utils/portal.js';
	import { getErrorMessage } from '#lib/utils/errors.js';
	import { loadSchoolTimezone } from '#lib/api/school.js';
	import { formatDateTime, formatTime, toLocalDateTimeInput, schoolZoneLabel, type SchoolTimezone } from '#lib/utils/format.js';
	import ProctorAttendance from '#lib/components/staffing/ProctorAttendance.svelte';
	import SubmissionFailuresBanner from '#lib/components/domain/SubmissionFailuresBanner.svelte';
	import AccountMenu from '#lib/components/ui/AccountMenu.svelte';
	import BrandMark from '#lib/components/ui/BrandMark.svelte';
	import Button from '#lib/components/ui/Button.svelte';
	import LinkButton from '#lib/components/ui/LinkButton.svelte';
	import ConfirmDialog from '#lib/components/ui/ConfirmDialog.svelte';
	import EmptyState from '#lib/components/ui/EmptyState.svelte';
	import Icon from '#lib/components/ui/Icon.svelte';
	import Input from '#lib/components/ui/Input.svelte';
	import Modal from '#lib/components/ui/Modal.svelte';
	import PasswordField from '#lib/components/ui/PasswordField.svelte';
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
			s.nama_kelas.toLowerCase().includes(searchTerm)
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

	const statusColor: Record<StudentLiveState, string> = {
		in_progress: 'text-[var(--text-primary)]',
		locked: 'text-[var(--status-warning)]',
		submitted: 'text-[var(--status-success)]',
		closed_no_submission: 'text-[var(--status-warning)]',
		not_logged_in: 'text-[var(--text-muted)]'
	};

	function scoreText(s: LiveStudentStatus): string {
		if (s.skor === null || s.skor === undefined) return '';
		const max = s.skor_maks ? ` dari ${s.skor_maks.toFixed(0)}` : '';
		return `Skor ${s.skor.toFixed(1).replace('.', ',')}${max}`;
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
		return canAct && student.session_id === selectedSessionId &&
			students.some((s) => s.id === student.id && s.is_logged_in && s.status !== 'submitted');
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

<header class="border-b border-[var(--border-default)]">
	<div class="mx-auto flex min-h-14 max-w-5xl flex-wrap items-center justify-between gap-x-2 px-4 sm:px-6">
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

<main class="mx-auto max-w-5xl px-4 py-4 [overflow-wrap:anywhere] sm:px-6 sm:py-8">
	<div class="room">
		<div class="min-w-0">
			<h1 class="t-section">{roomName || 'Ruang ujian'}</h1>
			{#if !loading && activeSession}
				{#if activeSessions.length > 1}
					<Select class="mt-2 max-w-sm" options={sessionOptions} ariaLabel="Pilih jadwal ujian" value={selectedSessionId} disabled={switching || savingPresence} onchange={handleSessionChange} />
				{:else}
					<h2 class="t-body mt-1 font-semibold">{sessionOptions[0]?.label}</h2>
				{/if}
				<p class="t-sm tabular mt-0.5 text-[var(--text-secondary)]">{sessionTime(activeSession)}</p>
				{#if activeSession.has_package === false}
					<p class="t-sm font-medium text-[var(--status-warning)]">Soal belum tersedia. Hubungi admin.</p>
				{/if}
			{/if}
		</div>
		{#if !loading && hasLinkedSession && activeSession}
			{#if activeSession.token}
				<div class="token-box">
					<div class="flex min-w-0 items-center gap-1">
						<div class="min-w-0">
							<p class="t-sm text-[var(--text-muted)]">Token ujian</p>
							<p class="tabular text-3xl font-bold tracking-[0.14em] whitespace-nowrap">{activeSession.token}</p>
						</div>
						<Button variant="ghost" size="sm" class="min-w-11 self-end" disabled={!canAct} onclick={handleCopyToken} aria-label="Salin token ujian" title="Salin token ujian">
							<Icon name="copy" size={18} />
						</Button>
					</div>
					<Button variant="secondary" disabled={!canAct} onclick={() => { qrFailed = false; projection = selectedSessionId; }}>
						<Icon name="maximize" size={17} /> Tampilkan token
					</Button>
				</div>
			{:else}
				<p class="t-sm text-[var(--text-muted)]">Token belum tersedia</p>
			{/if}
		{/if}
	</div>

	<div class="mt-2 flex flex-wrap items-center gap-x-1 border-b border-[var(--border-default)] pb-2">
		<LinkButton href="/supervisor/documents" variant="ghost" size="sm" class="-ml-3"><Icon name="file-text" size={16} /> Dokumen ujian</LinkButton>
		<Button variant="ghost" size="sm" disabled={loading || switching} onclick={() => void fetchLiveRoom()} aria-label="Muat ulang status ruang">
			<Icon name="refresh" size={16} /> Muat ulang
		</Button>
		{#if lastUpdated !== '-'}
			<span class="t-sm tabular ml-auto text-[var(--text-muted)] max-[26rem]:hidden">Diperbarui {lastUpdated}</span>
		{/if}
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
		<div class="mt-4 flex flex-col gap-4">
			{#if !switching && helpList.length > 0}
				<section aria-labelledby="help-heading" class="rounded-xl bg-[var(--status-warning-soft)] px-4 py-3">
					<h2 id="help-heading" class="t-body font-semibold text-[var(--status-warning)]">Perlu dibantu ({helpList.length})</h2>
					<ul class="divide-y divide-[var(--border-default)]">
						{#each helpList as s (s.id)}
							{#snippet who()}
								<span class="t-body block font-semibold">{s.nama_peserta}</span>
								<span class="t-sm block text-[var(--text-secondary)]">{s.no_id}, {s.nama_kelas}</span>
								<span class="t-sm block font-medium text-[var(--status-warning)]">Terkunci{s.tab_switches > 0 ? `, ${s.tab_switches} kali keluar layar` : ''}</span>
							{/snippet}
							<li class="flex flex-wrap items-center justify-between gap-2 py-2">
								{#if actionable(s)}
									<button type="button" class="min-h-11 min-w-0 flex-1 rounded-lg text-left disabled:opacity-60" disabled={!canAct} onclick={() => (actionsFor = s.id)} aria-label={`Tindakan lain untuk ${s.nama_peserta}`}>{@render who()}</button>
								{:else}
									<div class="min-w-0 flex-1">{@render who()}</div>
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
				{#if activeSession}
					{#key activeSession.id}
						<ProctorAttendance session={activeSession.id} locked={switching} bind:busy={savingPresence} />
					{/key}
				{/if}
				<SubmissionFailuresBanner zone={zone ?? undefined} bind:this={failuresBanner} ondecided={() => void fetchLiveRoom()} />
			{/if}

			{#if switching}
				<Spinner label="Mengganti jadwal…" />
			{:else}
				<section aria-label="Daftar siswa">
					<div class="relative">
						<Icon name="search" size={17} class="pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 text-[var(--text-muted)]" />
						<input
							type="search"
							bind:value={searchQuery}
							aria-label="Cari nama, nomor, atau kelas"
							placeholder="Cari nama, nomor, atau kelas"
							enterkeyhint="search"
							class="t-body h-11 w-full rounded-lg border border-[var(--border-control)] bg-[var(--bg-surface)] pr-3 pl-10 placeholder:text-[var(--text-muted)] sm:max-w-sm"
						/>
					</div>
					<div class="mt-2 flex flex-wrap gap-1.5" role="group" aria-label="Filter status siswa">
						{#each filterOptions as option (option.value)}
							{#if option.value === 'all' || counts[option.value] > 0 || statusFilter === option.value}
								<button type="button" aria-pressed={statusFilter === option.value} onclick={() => (statusFilter = option.value)}
									class="ui-transition pressable t-sm min-h-10 rounded-lg border px-3 font-medium pointer-coarse:min-h-11 {statusFilter === option.value
										? 'border-[var(--accent)] bg-[var(--accent)] text-[var(--accent-fg)]'
										: 'border-[var(--border-default)] text-[var(--text-secondary)] hover:bg-[var(--bg-subtle)]'}">
									{option.label} <span class="tabular">{counts[option.value]}</span>
								</button>
							{/if}
						{/each}
					</div>

					{#if helpMatches > 0}
						<p class="t-body mt-3 text-[var(--text-secondary)]" role="status">Ada {helpMatches} siswa yang cocok di bagian Perlu dibantu.</p>
					{/if}

					{#if students.length === 0}
						<EmptyState icon="users" title="Belum ada siswa di jadwal ini" description="Pastikan siswa sudah dimasukkan ke kelas dan ruang untuk jadwal ujian ini." />
					{:else if filteredStudents.length === 0 && helpMatches > 0}
						<!-- The note above already says where the matches are. -->
					{:else if calmList.length === 0}
						<p class="t-body mt-3 text-[var(--text-muted)]">Semua siswa di jadwal ini ada di bagian Perlu dibantu.</p>
					{:else if filteredStudents.length === 0}
						<EmptyState icon="search" title="Tidak ada siswa yang cocok" description="Ubah kata pencarian atau pilih status lain." />
					{:else}
						<div class="row head t-sm font-medium text-[var(--text-muted)]" aria-hidden="true">
							<span class="who">Siswa</span><span class="class">Kelas</span><span class="state">Status</span><span class="exits">Keluar layar</span><span class="score">Skor</span>
						</div>
						<ul class="mt-2 divide-y divide-[var(--border-default)] border-y border-[var(--border-default)]">
							{#each filteredStudents as s (s.id)}
								{#snippet cells()}
									<span class="who"><span class="t-body block font-medium">{s.nama_peserta}</span><span class="t-sm tabular block text-[var(--text-muted)]">{s.no_id}</span></span>
									<span class="class t-sm text-[var(--text-muted)]">{s.nama_kelas}</span>
									<span class="state t-sm font-medium {statusColor[s.status]}">{statusLabel(s.status)}</span>
									{#if s.tab_switches > 0}
										<span class="exits t-sm tabular text-[var(--status-warning)]">{s.tab_switches} kali<span class="phone-only">&nbsp;keluar layar</span></span>
									{/if}
									{#if scoreText(s)}<span class="score t-sm tabular text-[var(--text-secondary)]">{scoreText(s)}</span>{/if}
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
		<p class="t-sm text-[var(--text-muted)]">{target.no_id}, {target.nama_kelas}</p>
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
	.room { display: grid; gap: .75rem; }
	.token-box { display: flex; flex-wrap: wrap; align-items: flex-end; justify-content: space-between; gap: .5rem 1rem; }
	.row {
		display: grid;
		width: 100%;
		grid-template-columns: minmax(0, 1fr) auto 1rem;
		grid-template-areas: 'who state chevron' 'class exits chevron' 'class score chevron';
		align-content: center;
		align-items: center;
		column-gap: .75rem;
		min-height: 3.5rem;
		padding: .625rem .25rem;
		text-align: left;
	}
	.clickable:disabled { opacity: .6; }
	.clickable:focus-visible { outline-offset: -2px; }
	@media (hover: hover) {
		.clickable:not(:disabled):hover { background: var(--bg-subtle); }
	}
	.who { grid-area: who; min-width: 0; }
	.class { grid-area: class; min-width: 0; align-self: start; }
	.state { grid-area: state; justify-self: end; text-align: right; }
	.exits { grid-area: exits; justify-self: end; }
	.score { grid-area: score; justify-self: end; }
	.row :global(.chevron) { grid-area: chevron; }
	.head { display: none; }
	@media (min-width: 48rem) {
		.room { grid-template-columns: minmax(0, 1fr) auto; align-items: end; gap: 2rem; }
		.token-box { gap: 1.5rem; }
		.row {
			grid-template-columns: minmax(0, 2fr) minmax(0, 1fr) minmax(0, 1.2fr) 6rem 8rem 1rem;
			grid-template-areas: 'who class state exits score chevron';
		}
		.head { display: grid; margin-top: 1rem; min-height: 0; padding-block: 0; }
		.head + ul { margin-top: .25rem; }
		.class { align-self: center; }
		.state, .exits, .score { justify-self: start; text-align: left; }
		.phone-only { display: none; }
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
