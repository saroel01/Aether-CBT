<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { apiRequest } from '#lib/api/client.js';
	import { authState } from '#lib/stores/auth.svelte.js';
	import { toastState } from '#lib/stores/toast.svelte.js';
	import type { ActiveExamInfo, ExamSession, StartSessionData } from '#lib/types/api.js';
	import { getErrorMessage } from '#lib/utils/errors.js';
	import { formatDateTime } from '#lib/utils/format.js';
	import BrandMark from '#lib/components/ui/BrandMark.svelte';
	import Button from '#lib/components/ui/Button.svelte';
	import EmptyState from '#lib/components/ui/EmptyState.svelte';
	import Icon from '#lib/components/ui/Icon.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';
	import StatusBadge from '#lib/components/ui/StatusBadge.svelte';
	import ThemeToggle from '#lib/components/ui/ThemeToggle.svelte';

	function sessionTitle(sess: ExamSession): string {
		const examName = (sess.exam_nama ?? '').trim();
		const waveName = (sess.nama ?? '').trim();
		if (examName && waveName && examName.toLowerCase() !== waveName.toLowerCase()) {
			return `${examName} (${waveName})`;
		}
		return examName || waveName || 'Ujian terjadwal';
	}

	let loading = $state(true);
	let startingId = $state<number | null>(null);
	let examInfo = $state<ActiveExamInfo | null>(null);
	let sessions = $state<ExamSession[]>([]);
	let errorMsg = $state('');

	async function loadSessions(): Promise<void> {
		loading = true;
		errorMsg = '';
		try {
			const [infoRes, sessRes] = await Promise.all([
				apiRequest<ActiveExamInfo>('/student/active-info'),
				apiRequest<ExamSession[]>('/student/my-sessions')
			]);
			examInfo = infoRes.data;
			sessions = Array.isArray(sessRes.data) ? sessRes.data : [];
		} catch (err: unknown) {
			errorMsg = getErrorMessage(err, 'Gagal memuat daftar sesi ujian.');
		} finally {
			loading = false;
		}
	}

	async function startSession(sess: ExamSession): Promise<void> {
		const user = authState.user;
		if (!user) {
			await goto('/student/login', { replaceState: true });
			return;
		}
		startingId = sess.id;
		try {
			const res = await apiRequest<StartSessionData>('/student/start', {
				method: 'POST',
				body: {
					peserta_id: user.id,
					session_id: sess.id,
					token: authState.examToken,
					device_id: authState.getDeviceId()
				}
			});
			authState.setAttempt({
				sessionId: res.data.session_id,
				attemptId: res.data.attempt_id,
				attemptToken: res.data.attempt_token,
				leaseEpoch: res.data.lease_epoch,
				examLabel: sessionTitle(sess),
				pesertaId: user.id,
				pesertaNoId: user.no_id ?? ''
			});
			await goto('/student/exam');
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Tidak dapat memulai sesi ujian.', 'exam'));
		} finally {
			startingId = null;
		}
	}

	async function handleLogout(): Promise<void> {
		authState.logout();
		await goto('/student/login', { replaceState: true });
	}

	onMount(() => {
		if (!authState.isAuthenticated || authState.role !== 'student') {
			void goto('/student/login', { replaceState: true });
			return;
		}
		void loadSessions();
	});
</script>

<svelte:head>
	<title>Pilih Sesi Ujian | Aether CBT</title>
</svelte:head>

<div class="flex min-h-dvh flex-col bg-[var(--bg-canvas)] text-[var(--text-primary)]">
	<header class="border-b border-[var(--border-default)] bg-[var(--bg-surface)]">
		<div class="mx-auto flex h-16 max-w-4xl items-center justify-between gap-4 px-5 sm:px-8">
			<BrandMark size="sm" />
			<div class="flex items-center gap-3">
				<ThemeToggle iconOnly />
				<Button variant="ghost" size="sm" onclick={handleLogout}>
					<Icon name="logout" size={16} />
					<span>Keluar</span>
				</Button>
			</div>
		</div>
	</header>

	<main class="mx-auto w-full max-w-4xl flex-1 px-5 py-8 sm:px-8 sm:py-10">
		<div class="flex flex-wrap items-end justify-between gap-4 border-b border-[var(--border-default)] pb-6">
			<div>
				<h1 class="t-section text-[var(--text-primary)]">
					{examInfo?.exam_title ?? 'Daftar sesi ujian'}
				</h1>
				<p class="t-body mt-1 text-[var(--text-secondary)]">
					{authState.user?.nama_peserta ?? 'Peserta'}
					<span class="tabular text-[var(--text-muted)]">({authState.user?.no_id ?? '-'})</span>
				</p>
			</div>
			<Button variant="secondary" size="sm" onclick={loadSessions} disabled={loading}>
				<Icon name="refresh" size={15} />
				<span>Muat ulang</span>
			</Button>
		</div>

		{#if loading}
			<Spinner label="Memuat sesi ujian yang tersedia..." />
		{:else if errorMsg}
			<div class="mt-6 rounded-xl border border-[var(--status-danger)]/35 bg-[var(--status-danger-soft)] p-5">
				<p class="t-body font-medium text-[var(--status-danger)]">{errorMsg}</p>
				<div class="mt-3">
					<Button variant="secondary" size="sm" onclick={loadSessions}>Coba lagi</Button>
				</div>
			</div>
		{:else if sessions.length === 0}
			<EmptyState
				icon="calendar"
				title="Belum ada sesi ujian untuk akun Anda"
				description="Pastikan jadwal sesi sudah ditautkan ke kelas atau ruang Anda oleh administrator, lalu tekan muat ulang."
			>
				{#snippet action()}
					<Button variant="secondary" onclick={loadSessions}>Muat ulang daftar</Button>
				{/snippet}
			</EmptyState>
		{:else}
			<div class="mt-6 overflow-hidden rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface)] shadow-[var(--shadow-card)] divide-y divide-[var(--border-default)]">
				{#each sessions as sess (sess.id)}
					<div class="flex flex-col justify-between gap-4 px-5 py-5 sm:flex-row sm:items-center sm:px-6">
						<div class="min-w-0">
							<h2 class="t-body font-semibold text-[var(--text-primary)]">
								{sessionTitle(sess)}
							</h2>
							<p class="t-sm tabular mt-1 text-[var(--text-muted)]">
								Jadwal: {formatDateTime(sess.waktu_mulai)} sampai {formatDateTime(sess.waktu_selesai)}
								{#if sess.durasi_menit}
									· Durasi {sess.durasi_menit} menit
								{/if}
							</p>
							{#if sess.submitted}
								<p class="t-sm mt-1 text-[var(--status-success)]">
									Jawaban Anda untuk gelombang ini sudah diterima server.
								</p>
							{:else if sess.has_package === false}
								<p class="t-sm mt-1 text-[var(--status-warning)]">
									Soal belum dipasang. Tetap di tempat dan hubungi pengawas.
								</p>
							{:else if !sess.enterable}
								<p class="t-sm mt-1 text-[var(--status-warning)]">
									Gelombang belum dibuka atau waktu masuk sudah berakhir.
								</p>
							{/if}
						</div>

						<div class="shrink-0">
							{#if sess.submitted}
								<StatusBadge tone="success">Sudah dikumpulkan</StatusBadge>
							{:else}
								<Button
									variant="primary"
									disabled={!sess.enterable || sess.has_package === false || (startingId !== null && startingId !== sess.id)}
									loading={startingId === sess.id}
									onclick={() => startSession(sess)}
								>
									<span>Mulai ujian</span>
									<Icon name="arrow-right" size={16} />
								</Button>
							{/if}
						</div>
					</div>
				{/each}
			</div>
		{/if}
	</main>
</div>
