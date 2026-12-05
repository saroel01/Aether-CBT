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
	import { getErrorMessage } from '#lib/utils/errors.js';
	import { formatDateTime, formatTime } from '#lib/utils/format.js';
	import SubmissionFailuresBanner from '#lib/components/domain/SubmissionFailuresBanner.svelte';
	import BrandMark from '#lib/components/ui/BrandMark.svelte';
	import Button from '#lib/components/ui/Button.svelte';
	import ConfirmDialog from '#lib/components/ui/ConfirmDialog.svelte';
	import EmptyState from '#lib/components/ui/EmptyState.svelte';
	import Icon from '#lib/components/ui/Icon.svelte';
	import Input from '#lib/components/ui/Input.svelte';
	import Modal from '#lib/components/ui/Modal.svelte';
	import PasswordField from '#lib/components/ui/PasswordField.svelte';
	import SegmentedControl, { type SegmentOption } from '#lib/components/ui/SegmentedControl.svelte';
	import Select, { type SelectOption } from '#lib/components/ui/Select.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';
	import StatusBadge, { type StatusTone } from '#lib/components/ui/StatusBadge.svelte';
	import ThemeToggle from '#lib/components/ui/ThemeToggle.svelte';

	type FilterMode = 'all' | StudentLiveState;

	let loading = $state(true);
	let hasLinkedSession = $state(false);
	let activeSessions = $state<RoomSessionSummary[]>([]);
	let selectedSessionId = $state<number>(0);
	let students = $state<LiveStudentStatus[]>([]);
	let searchQuery = $state('');
	let statusFilter = $state<FilterMode>('all');
	let lastUpdated = $state<string>('-');

	let showProjector = $state(false);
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

	const filterOptions: ReadonlyArray<SegmentOption<FilterMode>> = [
		{ value: 'all', label: 'Semua' },
		{ value: 'in_progress', label: 'Mengerjakan' },
		{ value: 'locked', label: 'Terkunci' },
		{ value: 'submitted', label: 'Selesai' },
		{ value: 'not_logged_in', label: 'Belum masuk' }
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
		let inProgress = 0;
		let locked = 0;
		let submitted = 0;
		for (const s of students) {
			if (s.status === 'in_progress') inProgress++;
			else if (s.status === 'locked') locked++;
			else if (s.status === 'submitted') submitted++;
		}
		return {
			total: students.length,
			inProgress,
			locked,
			submitted
		};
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

	function statusLabel(state: StudentLiveState): string {
		switch (state) {
			case 'in_progress':
				return 'Mengerjakan';
			case 'locked':
				return 'Terkunci';
			case 'submitted':
				return 'Selesai';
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
			default:
				return 'neutral';
		}
	}

	async function fetchLiveRoom(initial = false): Promise<void> {
		if (inFlight) return;
		inFlight = true;
		try {
			const query = selectedSessionId > 0 ? `?session_id=${selectedSessionId}` : '';
			const res = await apiRequest<SupervisorRoomStatusData>(`/supervisor/cockpit${query}`);
			const payload = res.data;
			hasLinkedSession = Boolean(payload?.has_linked_session);
			activeSessions = Array.isArray(payload?.active_sessions) ? payload.active_sessions : [];
			selectedSessionId = payload?.selected_session_id ?? 0;
			students = Array.isArray(payload?.students) ? payload.students : [];
			if (!initial) {
				void failuresBanner?.refresh();
			}
			lastUpdated = formatTime(new Date().toISOString());
		} catch (err: unknown) {
			if (initial) {
				toastState.error(getErrorMessage(err, 'Gagal memuat status ruang ujian.', 'supervisor'));
			}
		} finally {
			inFlight = false;
			loading = false;
		}
	}

	function handleSessionChange(nextId: number): void {
		selectedSessionId = nextId;
		void fetchLiveRoom(false);
	}

	async function executeConfirmAction(): Promise<void> {
		if (!confirmAction) return;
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
					: `Sesi ${student.nama_peserta} telah direset (riwayat lama diarsipkan).`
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
		if (!transferTarget) return;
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
				`Transfer perangkat diaktifkan untuk ${transferTarget.nama_peserta}. Perangkat lama telah dicabut.`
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
		if (!forceSubmitTarget) return;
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
				toastState.success(`Perintah kirim paksa dikirim ke layar ujian ${forceSubmitTarget.nama_peserta}.`);
			} else if (res.data?.has_server_submission) {
				toastState.success(
					`Sesi ${forceSubmitTarget.nama_peserta} ditutup — jawaban sudah diterima server (${res.data.receipt_id || 'tersimpan'}).`
				);
			} else {
				toastState.warning(
					`Sesi ${forceSubmitTarget.nama_peserta} ditutup tanpa jawaban tersimpan di server (paket iSpring belum mengirim hasil).`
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
		if (ok) toastState.success('Token ujian disalin ke papan klip.');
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
				method: 'PUT',
				body: {
					current_password: currentPassword,
					new_password: newPassword
				}
			});
			toastState.success('Kata sandi ruang diperbarui. Silakan masuk kembali.');
			showPasswordModal = false;
			authState.logout();
			await goto('/supervisor/login', { replaceState: true });
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Gagal mengganti kata sandi ruang.', 'password'));
		} finally {
			passwordSaving = false;
		}
	}

	async function handleLogout(): Promise<void> {
		authState.logout();
		await goto('/supervisor/login', { replaceState: true });
	}

	onMount(() => {
		if (!authState.isAuthenticated || authState.role !== 'supervisor') {
			void goto('/supervisor/login', { replaceState: true });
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

<div class="flex min-h-dvh flex-col bg-[var(--bg-canvas)] text-[var(--text-primary)]">
	<!-- Single-line compact top bar -->
	<header class="sticky top-0 z-30 border-b border-[var(--border-default)] bg-[var(--bg-surface)]">
		<div class="mx-auto flex h-16 max-w-7xl items-center justify-between gap-4 px-5 sm:px-8">
			<div class="flex min-w-0 items-center gap-3">
				<BrandMark size="sm" />
				<span class="t-sm truncate border-l border-[var(--border-default)] pl-3 text-[var(--text-muted)]">
					{authState.user?.room_name ?? 'Ruang ujian'}
				</span>
			</div>

			<div class="flex items-center gap-2 sm:gap-3">
				<ThemeToggle iconOnly />
				<Button variant="secondary" size="sm" onclick={() => (showPasswordModal = true)}>
					<Icon name="key" size={15} />
					<span class="hidden sm:inline">Ganti sandi</span>
				</Button>
				<Button variant="ghost" size="sm" onclick={handleLogout}>
					<Icon name="logout" size={15} />
					<span class="hidden sm:inline">Keluar</span>
				</Button>
			</div>
		</div>
	</header>

	<main class="mx-auto w-full max-w-7xl flex-1 px-5 py-6 sm:px-8">
		<div class="mb-5">
			<SubmissionFailuresBanner bind:this={failuresBanner} />
		</div>

		{#if loading}
			<Spinner label="Memuat status ruang ujian..." />
		{:else if !hasLinkedSession}
			<div class="rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface)] p-8 shadow-[var(--shadow-card)]">
				<EmptyState
					icon="calendar"
					title="Ruang ini belum dimasukkan ke ujian hari ini"
					description="Minta admin menautkan kelas atau ruang Anda pada gelombang ujian yang aktif, lalu muat ulang halaman ini."
				>
					{#snippet action()}
						<Button variant="primary" onclick={() => void fetchLiveRoom(false)}>
							<Icon name="refresh" size={16} />
							<span>Muat ulang</span>
						</Button>
					{/snippet}
				</EmptyState>
			</div>
		{:else}
			<!-- Horizontal 1px-divided metric rail -->
			<section
				aria-label="Ringkasan peserta ruangan"
				class="grid grid-cols-2 divide-y divide-[var(--border-default)] overflow-hidden rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface)] shadow-[var(--shadow-card)] sm:grid-cols-4 sm:divide-x sm:divide-y-0"
			>
				<div class="px-5 py-4">
					<p class="t-sm text-[var(--text-muted)]">Total peserta</p>
					<p class="t-section tabular mt-1 text-[var(--text-primary)]">{counts.total}</p>
				</div>
				<div class="px-5 py-4">
					<p class="t-sm text-[var(--text-muted)]">Sedang mengerjakan</p>
					<p class="t-section tabular mt-1 text-[var(--accent)]">{counts.inProgress}</p>
				</div>
				<div class="px-5 py-4">
					<p class="t-sm text-[var(--text-muted)]">Terkunci</p>
					<p class="t-section tabular mt-1 text-[var(--status-danger)]">{counts.locked}</p>
				</div>
				<div class="px-5 py-4">
					<p class="t-sm text-[var(--text-muted)]">Selesai mengumpulkan</p>
					<p class="t-section tabular mt-1 text-[var(--status-success)]">{counts.submitted}</p>
				</div>
			</section>

			<div class="mt-6 grid grid-cols-1 gap-6 lg:grid-cols-12">
				<!-- Live monitoring table -->
				<section class="overflow-hidden rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface)] shadow-[var(--shadow-card)] lg:col-span-9">
					<div class="flex flex-col gap-3 border-b border-[var(--border-default)] px-5 py-4 sm:flex-row sm:items-center sm:justify-between">
						<div>
							<h1 class="t-body font-semibold text-[var(--text-primary)]">Daftar peserta ruangan</h1>
							<p class="t-sm tabular text-[var(--text-muted)]">Pembaruan terakhir pukul {lastUpdated}</p>
						</div>

						<div class="flex flex-wrap items-center gap-2">
							{#if activeSessions.length > 1}
								<div class="w-56">
									<Select
										options={sessionOptions}
										value={selectedSessionId}
										onchange={handleSessionChange}
										placeholder="Pilih gelombang"
									/>
								</div>
							{/if}
							<div class="relative min-w-[200px] flex-1 sm:w-56 sm:flex-initial">
								<Icon name="search" size={15} class="pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 text-[var(--text-muted)]" />
								<input
									type="search"
									bind:value={searchQuery}
									placeholder="Cari nama atau nomor..."
									class="ui-transition t-sm h-9 w-full rounded-lg border border-[var(--border-default)] bg-[var(--bg-canvas)] pr-3 pl-9 text-[var(--text-primary)] placeholder:text-[var(--text-muted)] focus:border-[var(--accent)]"
								/>
							</div>
							<Button variant="secondary" size="sm" onclick={() => void fetchLiveRoom(false)}>
								<Icon name="refresh" size={15} />
								<span>Segarkan</span>
							</Button>
						</div>
					</div>

					<div class="overflow-x-auto border-b border-[var(--border-default)] bg-[var(--bg-subtle)]/40 px-5 py-2.5">
						<SegmentedControl
							options={filterOptions}
							bind:value={statusFilter}
							ariaLabel="Filter status peserta"
							compact
						/>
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
							<table class="w-full border-collapse text-left">
								<thead>
									<tr class="border-b border-[var(--border-default)] bg-[var(--bg-subtle)]/50 text-[var(--text-muted)]">
										<th class="t-sm px-4 py-2.5 font-medium">Peserta</th>
										<th class="t-sm px-3 py-2.5 font-medium">Kelas</th>
										<th class="t-sm px-3 py-2.5 font-medium">Status</th>
										<th class="t-sm px-3 py-2.5 font-medium">Progres</th>
										<th class="t-sm px-3 py-2.5 font-medium">Pindah tab</th>
										<th class="t-sm px-3 py-2.5 font-medium">Skor</th>
										<th class="t-sm px-4 py-2.5 text-right font-medium">Tindakan</th>
									</tr>
								</thead>
								<tbody class="divide-y divide-[var(--border-default)]">
									{#each filteredStudents as s (s.id)}
										<tr class="ui-transition hover:bg-[var(--bg-subtle)]/45">
											<td class="px-4 py-2.5">
												<div class="t-dense font-medium text-[var(--text-primary)]">{s.nama_peserta}</div>
												<div class="t-dense tabular text-[var(--text-muted)]">{s.no_id}</div>
											</td>
											<td class="t-dense px-3 py-2.5 text-[var(--text-secondary)]">{s.nama_kelas}</td>
											<td class="px-3 py-2.5">
												<StatusBadge tone={statusTone(s.status)}>{statusLabel(s.status)}</StatusBadge>
											</td>
											<td class="t-dense tabular px-3 py-2.5 text-[var(--text-secondary)]">
												{#if s.total_questions > 0}
													{s.answered_count}/{s.total_questions}
												{:else}
													-
												{/if}
											</td>
											<td class="t-dense tabular px-3 py-2.5 {s.tab_switches > 0 ? 'font-semibold text-[var(--status-danger)]' : 'text-[var(--text-muted)]'}">
												{s.tab_switches}
											</td>
											<td class="t-dense tabular px-3 py-2.5 text-[var(--text-primary)]">
												{#if s.skor !== null && s.skor !== undefined}
													{s.skor.toFixed(1)}{#if s.skor_maks} / {s.skor_maks.toFixed(0)}{/if}
												{:else}
													-
												{/if}
											</td>
											<td class="px-4 py-2.5 text-right">
												<div class="inline-flex flex-wrap items-center justify-end gap-1.5">
													{#if s.locked}
														<Button
															variant="warning"
															size="sm"
															onclick={() => (confirmAction = { type: 'unlock', student: s })}
														>
															<Icon name="unlock" size={14} />
															<span>Buka kunci</span>
														</Button>
													{/if}
													{#if s.is_logged_in && s.status !== 'submitted'}
														<Button
															variant="secondary"
															size="sm"
															onclick={() => openTransfer(s)}
														>
															Transfer perangkat
														</Button>
														<Button
															variant="secondary"
															size="sm"
															onclick={() => openForceSubmit(s)}
														>
															Kirim paksa
														</Button>
														<Button
															variant="ghost"
															size="sm"
															onclick={() => (confirmAction = { type: 'reset', student: s })}
														>
															Reset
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

				<!-- Room Token & QR sidebar -->
				<aside class="rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface)] p-5 shadow-[var(--shadow-card)] lg:col-span-3">
					<h2 class="t-body font-semibold text-[var(--text-primary)]">Token ujian</h2>
					{#if activeSession}
						<p class="t-sm mt-1 font-medium text-[var(--text-secondary)]">
							{activeSession.exam_nama || activeSession.nama}
						</p>
						<p class="t-sm tabular mt-0.5 text-[var(--text-muted)]">
							{formatDateTime(activeSession.waktu_mulai)} – {formatTime(activeSession.waktu_selesai)}
						</p>
					{/if}

					<div class="mt-4 border-t border-[var(--border-default)] pt-4">
						<p class="t-sm text-[var(--text-muted)]">Token ujian berlaku</p>
						<p class="tabular mt-1.5 font-display text-3xl font-extrabold tracking-[0.22em] text-[var(--accent)]">
							{activeSession?.token || '-'}
						</p>
					</div>

					{#if activeSession?.token}
						<div class="mt-4 flex justify-center rounded-lg border border-[var(--border-default)] bg-white p-3">
							<img
								src={studentLoginQrUrl(activeSession.token)}
								alt="Kode QR token ujian"
								class="h-44 w-44 object-contain"
							/>
						</div>

						<div class="mt-4 flex flex-col gap-2">
							<Button variant="primary" fullWidth onclick={() => (showProjector = true)}>
								<Icon name="maximize" size={16} />
								<span>Mode proyektor</span>
							</Button>
							<Button variant="secondary" fullWidth onclick={handleCopyToken}>
								<Icon name="copy" size={16} />
								<span>Salin token ujian</span>
							</Button>
						</div>
					{/if}
				</aside>
			</div>
		{/if}
	</main>
</div>

<!-- Projector Presentation Modal -->
<Modal bind:open={showProjector} title={activeSession?.exam_nama || 'Token ujian'} size="lg">
	<div class="flex flex-col items-center py-6 text-center">
		<p class="t-body text-[var(--text-secondary)]">
			Pindai kode QR di bawah atau masukkan token ujian berikut pada halaman masuk peserta
		</p>
		<p class="tabular mt-4 font-display text-5xl font-extrabold tracking-[0.12em] text-[var(--accent)] sm:text-6xl">
			{activeSession?.token ?? '-'}
		</p>
		{#if activeSession?.token}
			<div class="mt-8 rounded-2xl border border-[var(--border-default)] bg-white p-5">
				<img
					src={studentLoginQrUrl(activeSession.token)}
					alt="Kode QR proyektor"
					class="h-64 w-64 object-contain"
				/>
			</div>
		{/if}
	</div>
</Modal>

<!-- Change Room Password Modal -->
<Modal bind:open={showPasswordModal} title="Ganti kata sandi ruang" size="sm">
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
		<Button variant="secondary" onclick={() => (showPasswordModal = false)}>Batal</Button>
		<Button type="submit" form="sup-pw-form" variant="primary" loading={passwordSaving}>Simpan kata sandi</Button>
	{/snippet}
</Modal>

<!-- Force Submit Modal -->
<Modal open={forceSubmitTarget !== null} onclose={() => (forceSubmitTarget = null)} title="Kirim paksa sesi peserta" size="sm">
	{#if forceSubmitTarget}
		<div class="flex flex-col gap-4">
			<p class="t-body text-[var(--text-secondary)]">
				Pilih tindakan untuk <strong class="text-[var(--text-primary)]">{forceSubmitTarget.nama_peserta}</strong> ({forceSubmitTarget.no_id}):
			</p>
			<div class="flex flex-col gap-2.5">
				<label class="flex cursor-pointer items-start gap-3 rounded-xl border p-3.5 {forceSubmitMode === 'trigger' ? 'border-[var(--accent)] bg-[var(--accent-soft)]/40' : 'border-[var(--border-default)]'}">
					<input type="radio" name="force_mode" value="trigger" bind:group={forceSubmitMode} class="mt-1" />
					<div>
						<div class="t-sm font-semibold text-[var(--text-primary)]">Kirim dari perangkat peserta yang masih terbuka</div>
						<p class="t-sm mt-0.5 text-[var(--text-secondary)]">
							Perangkat peserta akan otomatis mengumpulkan jawaban iSpring dalam beberapa detik selama layar ujian masih terbuka.
						</p>
					</div>
				</label>
				<label class="flex cursor-pointer items-start gap-3 rounded-xl border p-3.5 {forceSubmitMode === 'close' ? 'border-[var(--status-danger)] bg-[var(--status-danger-soft)]/50' : 'border-[var(--border-default)]'}">
					<input type="radio" name="force_mode" value="close" bind:group={forceSubmitMode} class="mt-1" />
					<div>
						<div class="t-sm font-semibold text-[var(--text-primary)]">Tutup sesi (perangkat mati atau hang)</div>
						<p class="t-sm mt-0.5 text-[var(--text-secondary)]">
							Menutup sesi aktif di server. Jawaban yang belum sempat dikirim dari komputer yang mati tidak dapat diambil server.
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
<Modal open={transferTarget !== null} onclose={() => (transferTarget = null)} title="Transfer perangkat peserta" size="sm">
	{#if transferTarget}
		<div class="flex flex-col gap-3">
			<p class="t-body text-[var(--text-secondary)]">
				Perangkat lama milik <strong class="text-[var(--text-primary)]">{transferTarget.nama_peserta}</strong> ({transferTarget.no_id}) akan langsung dicabut sehingga tidak dapat memperbarui attempt aktif, lalu peserta dapat masuk dari perangkat baru.
			</p>
			<Input
				id="transfer-reason"
				label="Alasan transfer (wajib dicatat di audit)"
				placeholder="Mis. HP peserta mati / pindah ke PC cadangan"
				bind:value={transferReason}
				required
			/>
		</div>
	{/if}
	{#snippet footer()}
		<Button variant="secondary" onclick={() => (transferTarget = null)} disabled={actionLoading}>Batal</Button>
		<Button variant="primary" loading={actionLoading} onclick={() => void executeTransferDevice()}>
			Aktifkan transfer
		</Button>
	{/snippet}
</Modal>

<!-- Unlock / Reset Confirmation -->
<ConfirmDialog
	open={confirmAction !== null}
	title={confirmAction?.type === 'unlock' ? 'Buka kunci sesi peserta?' : 'Reset attempt peserta?'}
	message={confirmAction?.type === 'unlock'
		? `Peserta ${confirmAction.student.nama_peserta} akan diizinkan melanjutkan ujian kembali.`
		: `Attempt aktif milik ${confirmAction?.student.nama_peserta ?? ''} akan diarsipkan ke riwayat agar peserta dapat memulai attempt baru. Untuk sekadar pindah perangkat tanpa reset waktu, gunakan Transfer perangkat.`}
	confirmLabel={confirmAction?.type === 'unlock' ? 'Buka kunci' : 'Arsipkan & reset'}
	variant={confirmAction?.type === 'unlock' ? 'warning' : 'danger'}
	loading={actionLoading}
	onconfirm={executeConfirmAction}
	oncancel={() => (confirmAction = null)}
/>
