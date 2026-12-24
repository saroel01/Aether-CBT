<script lang="ts">
	import { onDestroy, onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { apiRequest } from '#lib/api/client.js';
	import { authState } from '#lib/stores/auth.svelte.js';
	import { toastState } from '#lib/stores/toast.svelte.js';
	import type {
		LiveStudentStatus,
		RoomSessionSummary,
		SupervisorRoomStatusData
	} from '#lib/types/api.js';
	import { supervisionRedirect } from '#lib/utils/portal.js';
	import { getErrorMessage } from '#lib/utils/errors.js';
	import { loadSchoolTimezone } from '#lib/api/school.js';
	import { formatTime, type SchoolTimezone } from '#lib/utils/format.js';
	import ProctorAttendance from '#lib/components/staffing/ProctorAttendance.svelte';
	import LiveLayout from '#lib/components/supervision/LiveLayout.svelte';
	import StudentBoard from '#lib/components/supervision/StudentBoard.svelte';
	import TokenCard from '#lib/components/supervision/TokenCard.svelte';
	import SubmissionFailuresBanner from '#lib/components/domain/SubmissionFailuresBanner.svelte';
	import AccountMenu from '#lib/components/ui/AccountMenu.svelte';
	import BrandMark from '#lib/components/ui/BrandMark.svelte';
	import Button from '#lib/components/ui/Button.svelte';
	import LinkButton from '#lib/components/ui/LinkButton.svelte';
	import EmptyState from '#lib/components/ui/EmptyState.svelte';
	import Icon from '#lib/components/ui/Icon.svelte';
	import Modal from '#lib/components/ui/Modal.svelte';
	import PasswordField from '#lib/components/ui/PasswordField.svelte';
	import Select, { type SelectOption } from '#lib/components/ui/Select.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';

	let loading = $state(true);
	let zone = $state<SchoolTimezone | null>(null);
	let hasLinkedSession = $state(false);
	let activeSessions = $state<RoomSessionSummary[]>([]);
	let selectedSessionId = $state<number>(0);
	let students = $state<LiveStudentStatus[]>([]);
	let lastUpdated = $state<string>('-');

	let roomError = $state('');
	let roomName = $state('');
	let switching = $state(false);
	let savingPresence = $state(false);
	const canAct = $derived(!roomError && !switching);
	const numericOrder = new Intl.Collator('id-ID', { numeric: true });
	let showPasswordModal = $state(false);
	let currentPassword = $state('');
	let newPassword = $state('');
	let passwordSaving = $state(false);

	let failuresBanner = $state<SubmissionFailuresBanner | null>(null);

	let pollTimer: ReturnType<typeof setInterval> | null = null;
	let inFlight = false;
	let queuedRefresh = false;
	let requestNumber = 0;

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

	// Keep one consistent selection, roster and token even when a poll finishes late.
	async function fetchLiveRoom(initial = false, requestedId = selectedSessionId, afterAction = false): Promise<void> {
		if (inFlight && requestedId === selectedSessionId) {
			if (afterAction) queuedRefresh = true;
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
				hasLinkedSession = false;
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
		{#key selectedSessionId}
			<LiveLayout sideLabel="Token dan pengawas">
				{#snippet main()}
					<StudentBoard {students} sessionId={selectedSessionId} {makeup} {canAct} {zone} loading={switching} onchanged={() => fetchLiveRoom(false, selectedSessionId, true)}>
						{#snippet notice()}
							{#if !roomError}
								<SubmissionFailuresBanner zone={zone ?? undefined} bind:this={failuresBanner} ondecided={() => void fetchLiveRoom()} />
							{/if}
						{/snippet}
					</StudentBoard>
				{/snippet}
				{#snippet side()}
					{#if activeSession}
						<TokenCard session={activeSession} label={sessionOptions.find((s) => s.value === selectedSessionId)?.label ?? ''} {zone} disabled={!canAct} />
						{#if !roomError}
							<ProctorAttendance session={activeSession.id} locked={switching} bind:busy={savingPresence} />
						{/if}
					{/if}
				{/snippet}
			</LiveLayout>
		{/key}
	{/if}
</main>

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

<style>
	.room { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: .75rem 2rem; }
	.tools { display: flex; flex-wrap: wrap; align-items: center; gap: .5rem; }
	.tools > span { width: 100%; order: 1; }
	@media (min-width: 48rem) {
		.tools > span { width: auto; order: 0; }
	}
</style>
