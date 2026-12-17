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
	import SubmissionFailuresBanner from '#lib/components/domain/SubmissionFailuresBanner.svelte';
	import BrandMark from '#lib/components/ui/BrandMark.svelte';
	import Button from '#lib/components/ui/Button.svelte';
	import LinkButton from '#lib/components/ui/LinkButton.svelte';
	import ConfirmDialog from '#lib/components/ui/ConfirmDialog.svelte';
	import EmptyState from '#lib/components/ui/EmptyState.svelte';
	import Icon from '#lib/components/ui/Icon.svelte';
	import Input from '#lib/components/ui/Input.svelte';
	import Modal from '#lib/components/ui/Modal.svelte';
	import PasswordField from '#lib/components/ui/PasswordField.svelte';
	import type { SegmentOption } from '#lib/components/ui/SegmentedControl.svelte';
	import Select, { type SelectOption } from '#lib/components/ui/Select.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';
	import StatusBadge, { type StatusTone } from '#lib/components/ui/StatusBadge.svelte';
	import ThemeToggle from '#lib/components/ui/ThemeToggle.svelte';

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

	const filterOptions: ReadonlyArray<SegmentOption<FilterMode>> = [
		{ value: 'all', label: 'Semua' },
		{ value: 'in_progress', label: 'Mengerjakan' },
		{ value: 'locked', label: 'Terkunci' },
		{ value: 'submitted', label: 'Selesai' },
		{ value: 'not_logged_in', label: 'Belum masuk' },
		{ value: 'closed_no_submission', label: 'Ditutup tanpa jawaban' }
	];

	const activeSession = $derived(
		activeSessions.find((s) => s.id === selectedSessionId) ?? activeSessions[0] ?? null
	);

	const sessionOptions = $derived<SelectOption<number>[]>(
		activeSessions.map((s) => ({
			value: s.id,
			label:
				s.exam_nama && s.nama && s.exam_nama.toLowerCase() !== s.nama.toLowerCase()
					? `${s.exam_nama} (${s.nama})`
					: s.exam_nama || s.nama || `Gelombang #${s.id}`
		}))
	);

	const counts = $derived.by(() => {
		const tally: Record<FilterMode, number> = {
			all: students.length, not_logged_in: 0, in_progress: 0, locked: 0, submitted: 0, closed_no_submission: 0
		};
		for (const student of students) tally[student.status]++;
		return tally;
	});

	const filteredStudents = $derived.by(() => {
		const q = searchQuery.trim().toLowerCase();
		return students.filter((s) => {
			if (statusFilter !== 'all' && s.status !== statusFilter) return false;
			if (!q) return true;
			return (
				s.nama_peserta.toLowerCase().includes(q) ||
				s.no_id.toLowerCase().includes(q) ||
				s.nama_kelas.toLowerCase().includes(q)
			);
		});
	});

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
				return 'Ditutup tanpa jawaban';
			default:
				return 'Belum masuk';
		}
	}

	function statusTone(state: StudentLiveState): StatusTone {
		switch (state) {
			case 'in_progress':
				return 'accent';
			case 'locked':
				return 'danger';
			case 'submitted':
				return 'success';
			case 'closed_no_submission':
				return 'warning';
			default:
				return 'neutral';
		}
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

	function openAction(student: LiveStudentStatus, type: 'unlock' | 'reset' | 'transfer' | 'force'): void {
		actionsFor = null;
		const target = { ...student, session_id: student.session_id ?? selectedSessionId };
		if (type === 'transfer') openTransfer(target);
		else if (type === 'force') openForceSubmit(target);
		else confirmAction = { type, student: target };
	}

	function targetCurrent(student: LiveStudentStatus): boolean {
		return canAct && student.session_id === selectedSessionId &&
			students.some((s) => s.id === student.id && s.is_logged_in && s.status !== 'submitted');
	}

	async function executeConfirmAction(): Promise<void> {
		if (!confirmAction || actionLoading) return;
		if (!targetCurrent(confirmAction.student)) {
			toastState.warning('Status sesi berubah. Periksa kembali daftar peserta.');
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
					? `Kunci sesi ${student.nama_peserta} telah dibuka.`
					: `Sesi ${student.nama_peserta} telah diatur ulang. Riwayat lama diarsipkan.`
			);
			confirmAction = null;
			await fetchLiveRoom(false);
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Gagal menjalankan aksi pengawas.', 'supervisor'));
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
			toastState.warning('Status sesi berubah. Periksa kembali daftar peserta.');
			return;
		}
		const reason = transferReason.trim();
		if (!reason) {
			toastState.error('Alasan transfer perangkat wajib diisi.');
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
			toastState.error(getErrorMessage(err, 'Gagal memproses transfer perangkat.', 'supervisor'));
		} finally {
			actionLoading = false;
		}
	}

	function openForceSubmit(student: LiveStudentStatus): void {
		forceSubmitTarget = student;
		forceSubmitMode = 'trigger';
	}

	async function executeForceSubmit(): Promise<void> {
		if (!forceSubmitTarget || actionLoading) return;
		if (!targetCurrent(forceSubmitTarget)) {
			toastState.warning('Status sesi berubah. Periksa kembali daftar peserta.');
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
					`Sesi ${forceSubmitTarget.nama_peserta} ditutup. Jawaban sudah diterima server (${res.data.receipt_id || 'tersimpan'}).`
				);
			} else {
				toastState.warning(
					`Sesi ${forceSubmitTarget.nama_peserta} ditutup tanpa jawaban di server.`
				);
			}
			forceSubmitTarget = null;
			await fetchLiveRoom(false);
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Gagal memproses kirim paksa.', 'supervisor'));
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
	<title>Pengawas Ruang | Aether CBT</title>
</svelte:head>


<header class="border-b border-[var(--border-default)] bg-[var(--bg-surface)]">
	<div class="mx-auto flex min-h-16 max-w-7xl flex-wrap items-center justify-between gap-2 px-4 py-2 sm:px-8">
		<div class="flex flex-wrap items-center gap-2">
			<BrandMark size="sm" />
			<LinkButton href="/teacher" variant="ghost" size="sm"><Icon name="arrow-left" size={16} /> Jadwal saya</LinkButton>
		</div>
		<div class="flex items-center gap-1 sm:gap-3">
			<ThemeToggle iconOnly />
			<Button variant="ghost" size="sm" aria-label="Ganti sandi" onclick={() => {
				currentPassword = '';
				newPassword = '';
				showPasswordModal = true;
			}}>
				<Icon name="key" size={16} />
				<span class="hidden sm:inline">Ganti sandi</span>
			</Button>
			<Button variant="ghost" size="sm" aria-label="Keluar" onclick={handleLogout}>
				<Icon name="logout" size={16} />
				<span class="hidden sm:inline">Keluar</span>
			</Button>
		</div>
	</div>
</header>

<main class="mx-auto max-w-7xl space-y-5 px-4 py-6 [overflow-wrap:anywhere] sm:px-8 sm:py-8">
	<div class="flex flex-wrap items-center justify-between gap-3">
		<h1 class="t-section">{roomName || 'Ruang ujian'}</h1>
		<div class="flex flex-wrap items-center gap-3">
			<LinkButton href="/supervisor/documents" size="sm"><Icon name="file-text" size={16} /> Dokumen ujian</LinkButton>
			{#if lastUpdated !== '-'}
				<span class="t-sm tabular text-[var(--text-muted)]">Diperbarui {lastUpdated}</span>
			{/if}
			<Button variant="secondary" size="sm" disabled={loading || switching} onclick={() => void fetchLiveRoom()}>
				<Icon name="refresh" size={15} /> Segarkan
			</Button>
		</div>
	</div>
	{#if roomError}
		<p role="alert" class="t-sm rounded-lg bg-[var(--status-warning-soft)] p-4 text-[var(--status-warning)]">
			{roomError} {lastUpdated === '-' ? 'Status ruang belum tersedia.' : 'Data belum diperbarui. Tindakan peserta dijeda.'}
		</p>
	{/if}
	{#if loading}
		<Spinner label="Memuat status ruang ujian…" />
	{:else if !hasLinkedSession}
		{#if !roomError}
			<EmptyState icon="calendar" title="Belum ada sesi di ruang ini" description="Hubungi admin jika jadwal seharusnya sudah tersedia." />
		{/if}
	{:else if activeSession}
		<section aria-label="Sesi yang dipantau" class="session">
			<div class="min-w-0">
				{#if activeSessions.length > 1}
					<Select options={sessionOptions} ariaLabel="Pilih gelombang" value={selectedSessionId} disabled={switching} onchange={handleSessionChange} />
				{:else}
					<h2 class="text-lg font-semibold">{sessionOptions[0]?.label}</h2>
				{/if}
				<p class="t-sm tabular mt-1.5 text-[var(--text-secondary)]">{sessionTime(activeSession)}</p>
				{#if activeSession.has_package === false}
					<p class="t-sm font-medium text-[var(--status-warning)]">Soal belum tersedia. Hubungi admin.</p>
				{/if}
			</div>
			{#if activeSession.token}
				<div class="flex min-w-0 flex-wrap items-center gap-2">
					<div class="min-w-0">
						<p class="t-sm text-[var(--text-secondary)]">Token ujian</p>
						<p class="tabular text-2xl font-bold tracking-[0.12em] text-[var(--accent)]">{activeSession.token}</p>
					</div>
					<Button variant="ghost" size="sm" disabled={!canAct} onclick={handleCopyToken} aria-label="Salin token ujian" title="Salin token ujian">
						<Icon name="copy" size={17} />
					</Button>
				</div>
				<Button disabled={!canAct} onclick={() => { qrFailed = false; projection = selectedSessionId; }}>
					<Icon name="maximize" size={17} /> Mode proyektor
				</Button>
			{:else}
				<p class="t-sm text-[var(--text-muted)]">Token belum tersedia</p>
			{/if}
		</section>
	{/if}

	{#if hasLinkedSession && !roomError}
		<SubmissionFailuresBanner zone={zone ?? undefined} bind:this={failuresBanner} ondecided={() => void fetchLiveRoom()} />
	{/if}

	{#if switching}
		<Spinner label="Mengganti sesi…" />
	{:else if hasLinkedSession}
		<section aria-label="Peserta" class="overflow-hidden rounded-xl border border-[var(--border-default)] bg-[var(--bg-surface)]">
			<div class="summary" role="group" aria-label="Filter status peserta">
				{#each filterOptions as option}
					<button type="button" aria-pressed={statusFilter === option.value} onclick={() => (statusFilter = option.value)}>
						<span class="t-sm">{option.label}</span>
						<strong class:attention={option.value === 'locked' && counts.locked > 0} class="tabular">{counts[option.value]}</strong>
					</button>
				{/each}
			</div>
			<div class="flex flex-wrap items-center justify-between gap-2 p-4 sm:px-5">
				<h2 class="font-semibold">Daftar peserta</h2>
				<div class="relative w-full sm:w-72">
					<Icon name="search" size={16} class="pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 text-[var(--text-muted)]" />
					<input
						type="search"
						bind:value={searchQuery}
						aria-label="Cari nama, nomor, atau kelas"
						placeholder="Cari nama, nomor, atau kelas"
						class="t-sm h-10 w-full rounded-lg border border-[var(--border-default)] pr-3 pl-9 placeholder:text-[var(--text-muted)]"
					/>
				</div>
			</div>
			{#if students.length === 0}
				<EmptyState
					icon="users"
					title="Belum ada peserta pada gelombang ini"
					description="Pastikan peserta sudah dimasukkan ke kelas dan ruang yang tertaut dengan gelombang ujian."
				/>
			{:else if filteredStudents.length === 0}
				<EmptyState
					icon="search"
					title="Tidak ada peserta yang cocok"
					description="Ubah kata kunci pencarian atau pilih filter status lainnya."
				/>
			{:else}
				<div class="overflow-x-auto">
					<table class="roster w-full border-collapse text-left">
						<thead>
							<tr class="border-b border-[var(--border-default)] bg-[var(--bg-subtle)]/50 text-[var(--text-muted)]">
								<th class="t-sm px-4 py-2.5 font-medium">Peserta</th>
								<th class="t-sm px-3 py-2.5 font-medium">Kelas</th>
								<th class="t-sm px-3 py-2.5 font-medium">Status</th>
								<th class="t-sm px-3 py-2.5 font-medium">Terjawab</th>
								<th class="t-sm px-3 py-2.5 font-medium">Pindah tab</th>
								<th class="t-sm px-3 py-2.5 font-medium">Skor</th>
								<th class="t-sm px-4 py-2.5 text-right font-medium">Tindakan</th>
							</tr>
						</thead>
						<tbody class="divide-y divide-[var(--border-default)]">
							{#each filteredStudents as s (s.id)}
								<tr class="ui-transition hover:bg-[var(--bg-subtle)]/45">
									<td class="px-4 py-2.5">
										<div class="t-sm font-medium text-[var(--text-primary)]">{s.nama_peserta}</div>
										<div class="t-sm tabular text-[var(--text-muted)]">{s.no_id}</div>
									</td>
									<td class="t-sm px-3 py-2.5 text-[var(--text-secondary)]">{s.nama_kelas}</td>
									<td class="px-3 py-2.5">
										<StatusBadge tone={statusTone(s.status)}>{statusLabel(s.status)}</StatusBadge>
									</td>
									<td class="t-sm tabular px-3 py-2.5 text-[var(--text-secondary)]">
										{#if s.total_questions > 0}
											{s.answered_count}/{s.total_questions}
											<progress value={s.answered_count} max={s.total_questions} aria-label="Soal terjawab"></progress>
										{:else}
											-
										{/if}
									</td>
									<td class="t-sm tabular px-3 py-2.5 {s.tab_switches > 0 ? 'font-semibold text-[var(--status-danger)]' : 'text-[var(--text-muted)]'}">
										{s.tab_switches}
									</td>
									<td class="t-sm tabular px-3 py-2.5 text-[var(--text-primary)]">
										{#if s.skor !== null && s.skor !== undefined}
											{s.skor.toFixed(1).replace('.', ',')}{#if s.skor_maks} / {s.skor_maks.toFixed(0)}{/if}
										{:else}
											-
										{/if}
									</td>
									<td class="px-4 py-2.5 text-right">
										<div class="flex flex-wrap justify-end gap-1">
											{#if s.locked && s.status !== 'submitted'}
												<Button variant="warning" size="sm" disabled={!canAct} onclick={() => openAction(s, 'unlock')} aria-label={'Buka kunci ' + s.nama_peserta}>
													<Icon name="unlock" size={15} /> Buka kunci
												</Button>
											{/if}
											{#if s.is_logged_in && s.status !== 'submitted'}
												<Button variant="secondary" size="sm" disabled={!canAct} onclick={() => (actionsFor = s.id)} aria-label={'Tindakan ' + s.nama_peserta}>
													Tindakan
												</Button>
											{/if}
										</div>
									</td>
								</tr>
							{/each}
						</tbody>
					</table>
				</div>
			{/if}
		</section>
	{/if}
</main>

{#if projection !== null}
	<dialog use:project aria-label="Proyeksi token ujian" onclose={() => (projection = null)}>
		<div class="screen">
			<div class="flex justify-end">
				<Button variant="secondary" onclick={() => (projection = null)}>Tutup proyektor</Button>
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
				<h2 class="my-auto text-center text-2xl">Token sesi ini belum dapat ditampilkan.</h2>
			{/if}
		</div>
	</dialog>
{/if}

<Modal open={actionsFor !== null} title="Tindakan peserta" size="sm" onclose={() => (actionsFor = null)}>
	{#if selectedStudent?.is_logged_in && selectedStudent.status !== 'submitted' && canAct}
		{@const target = selectedStudent}
		<p class="font-semibold">{target.nama_peserta}</p>
		<p class="t-sm text-[var(--text-muted)]">{target.no_id} · {target.nama_kelas}</p>
		<div class="mt-5 grid gap-3">
			<Button variant="secondary" onclick={() => openAction(target, 'transfer')}>Pindah perangkat</Button>
			<Button variant="warning" onclick={() => openAction(target, 'force')}>Kirim paksa atau tutup sesi</Button>
			<Button variant="ghost" onclick={() => openAction(target, 'reset')}>Mulai ulang ujian</Button>
		</div>
	{:else}
		<p>Status peserta berubah atau tidak tersedia. Periksa kembali daftar peserta.</p>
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

<!-- Force Submit Modal -->
<Modal closeOnBackdrop={!actionLoading} open={forceSubmitTarget !== null} onclose={() => (forceSubmitTarget = null)} title="Kirim paksa atau tutup sesi" size="sm">
	{#if forceSubmitTarget}
		<div class="flex flex-col gap-4">
			<p class="t-body text-[var(--text-secondary)]">
				Pilih tindakan untuk <strong class="text-[var(--text-primary)]">{forceSubmitTarget.nama_peserta}</strong> ({forceSubmitTarget.no_id}):
			</p>
			<div class="flex flex-col gap-2.5">
				<label class="flex cursor-pointer items-start gap-3 rounded-xl border p-3.5 {forceSubmitMode === 'trigger' ? 'border-[var(--accent)] bg-[var(--accent-soft)]/40' : 'border-[var(--border-default)]'}">
					<input type="radio" disabled={actionLoading} name="force_mode" value="trigger" bind:group={forceSubmitMode} class="mt-1" />
					<div>
						<div class="t-sm font-semibold text-[var(--text-primary)]">Minta perangkat mengirim jawaban</div>
						<p class="t-sm mt-0.5 text-[var(--text-secondary)]">
							Layar ujian harus tetap terbuka dan terhubung. Periksa status peserta setelah mengirim perintah.
						</p>
					</div>
				</label>
				<label class="flex cursor-pointer items-start gap-3 rounded-xl border p-3.5 {forceSubmitMode === 'close' ? 'border-[var(--status-danger)] bg-[var(--status-danger-soft)]/50' : 'border-[var(--border-default)]'}">
					<input type="radio" disabled={actionLoading} name="force_mode" value="close" bind:group={forceSubmitMode} class="mt-1" />
					<div>
						<div class="t-sm font-semibold text-[var(--text-primary)]">Tutup sesi tanpa menunggu jawaban</div>
						<p class="t-sm mt-0.5 text-[var(--text-secondary)]">
							Gunakan jika perangkat tidak bisa dipakai lagi. Jawaban yang belum terkirim bisa hilang.
						</p>
					</div>
				</label>
			</div>
		</div>
	{/if}
	{#snippet footer()}
		<Button variant="secondary" onclick={() => (forceSubmitTarget = null)} disabled={actionLoading}>Batal</Button>
		<Button
			variant={forceSubmitMode === 'close' ? 'danger' : 'warning'}
			loading={actionLoading}
			onclick={executeForceSubmit}
		>
			{forceSubmitMode === 'trigger' ? 'Kirim perintah' : 'Tutup sesi sekarang'}
		</Button>
	{/snippet}
</Modal>

<!-- Transfer Device Modal -->
<Modal closeOnBackdrop={!actionLoading} open={transferTarget !== null} onclose={() => (transferTarget = null)} title="Pindah perangkat" size="sm">
	{#if transferTarget}
		<div class="flex flex-col gap-3">
			<p class="t-body text-[var(--text-secondary)]">
				Akses <strong class="text-[var(--text-primary)]">{transferTarget.nama_peserta}</strong> ({transferTarget.no_id}) di perangkat lama akan dicabut. Peserta dapat masuk di perangkat baru tanpa mengulang waktu ujian.
			</p>
			<Input
				id="transfer-reason"
				label="Alasan pindah perangkat"
				placeholder="Contoh: Komputer peserta mati"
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
	title={confirmAction?.type === 'unlock' ? 'Buka kunci sesi peserta?' : 'Mulai ulang ujian peserta?'}
	message={confirmAction?.type === 'unlock'
		? `Peserta ${confirmAction.student.nama_peserta} dapat melanjutkan ujian.`
		: `Sesi ${confirmAction?.student.nama_peserta ?? ''} (${confirmAction?.student.no_id ?? ''}) akan diarsipkan dan peserta harus mulai dari awal. Untuk mempertahankan sisa waktu, pilih Pindah perangkat.`}
	confirmLabel={confirmAction?.type === 'unlock' ? 'Buka kunci' : 'Arsipkan dan ulangi'}
	variant={confirmAction?.type === 'unlock' ? 'warning' : 'danger'}
	loading={actionLoading}
	onconfirm={executeConfirmAction}
	oncancel={() => (confirmAction = null)}
/>

<style>
	.session {
		display: grid;
		grid-template-columns: minmax(0, 1fr) minmax(0, auto) auto;
		align-items: center;
		gap: 1.5rem;
		padding: 1.25rem;
		border-radius: .8rem;
		background: var(--accent-soft);
	}
	.session > div:first-child { max-width: 32rem; }
	.session > div:nth-child(2) { max-width: 20rem; }
	.summary {
		display: grid;
		grid-template-columns: repeat(6, minmax(0, 1fr));
		border-bottom: 1px solid var(--border-default);
	}
	.summary button { display: grid; text-align: left; padding: 1rem 1.25rem; gap: .2rem; color: var(--text-secondary); }
	.summary button:focus-visible { outline-offset: -4px; }
	.summary button:hover { background: var(--bg-subtle); }
	.summary button[aria-pressed=true] {
		background: var(--accent-soft);
		color: var(--accent);
		box-shadow: inset 0 -3px var(--accent);
	}
	.summary strong { font-size: 1.45rem; }
	.attention { color: var(--status-danger); font-weight: 700; }
	.roster tbody td:first-child { max-width: 17rem; }
	.roster td:last-child { width: 18rem; }
	progress {
		display: block;
		width: 4rem;
		height: .32rem;
		margin-top: .2rem;
		appearance: none;
		border: none;
		background: var(--bg-subtle);
	}
	progress::-webkit-progress-bar { background: var(--bg-subtle); }
	progress::-webkit-progress-value { background: var(--accent); }
	progress::-moz-progress-bar { background: var(--accent); }
	@media (max-width: 66rem) {
		.roster th, .roster td { padding-inline: .65rem; }
		.roster td:last-child { width: 16rem; }
		.summary button { padding-inline: .75rem; }
	}
	@media (max-width: 55rem) {
		.session { grid-template-columns: minmax(0, 1fr) auto; padding: 1rem; gap: .75rem; }
		.session > div:first-child { grid-column: 1 / -1; max-width: none; }
		.roster thead { position: absolute; clip-path: inset(50%); width: 1px; height: 1px; overflow: hidden; }
		.roster, .roster tbody { display: block; }
		.roster tr {
			display: grid;
			grid-template-columns: repeat(3, minmax(0, 1fr));
			gap: .8rem .45rem;
			align-items: start;
			padding: 1rem;
		}
		.roster th, .roster td { padding: 0; }
		.roster tbody td:first-child { grid-column: span 2; max-width: none; padding-right: .6rem; }
		.roster td:nth-child(2) { grid-column: span 3; grid-row: 2; margin-top: -.8rem; color: var(--text-muted); }
		.roster td:nth-child(3) { grid-column: 3; grid-row: 1; justify-self: end; }
		.roster td:nth-child(4)::before { content: 'Terjawab'; }
		.roster td:nth-child(5)::before { content: 'Pindah tab'; }
		.roster td:nth-child(6)::before { content: 'Skor'; }
		.roster td::before { display: block; font-weight: 400; color: var(--text-muted); }
		.roster td:last-child { grid-column: 1 / -1; width: 100%; }
		.roster td:last-child:not(:has(button)) { display: none; }
	}
	@media (max-width: 43rem) {
		.summary { grid-template-columns: 1fr 1fr; }
		.summary button { display: flex; gap: .25rem; align-items: center; justify-content: space-between; padding: .65rem .75rem; }
		.summary strong { font-size: 1rem; }
		.summary button:first-child { grid-column: 1 / -1; }
	}
	@media (max-width: 24rem) {
		header > div { justify-content: center; }
	}
	@media (max-width: 27rem) {
		.session { grid-template-columns: minmax(0, 1fr); }
		.session > div:nth-child(2) { justify-content: space-between; }
		.summary button { padding-inline: .5rem; }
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
