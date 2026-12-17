<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { apiRequest } from '#lib/api/client.js';
	import { readStudentReceipt, receiptBlocksStart, receiptLabel, type StudentReceipt } from '#lib/exam/studentReceipt.js';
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
	let startError = $state<{ id: number; message: string } | null>(null);
	type ReceiptView = { receipt: StudentReceipt | null; message: string };
	let receipts = $state<Record<number, ReceiptView>>({});
	let checkingReceipt = $state<number | null>(null);

	const ordered = $derived([...sessions].sort((a, b) =>
		Number(Boolean(b.enterable)) - Number(Boolean(a.enterable)) || Number(Boolean(a.submitted)) - Number(Boolean(b.submitted))
	));

	async function loadSessions(): Promise<void> {
		loading = true;
		startError = null;
		errorMsg = '';
		try {
			const [infoRes, sessRes] = await Promise.all([
				apiRequest<ActiveExamInfo>('/student/active-info'),
				apiRequest<ExamSession[]>('/student/my-sessions')
			]);
			examInfo = infoRes.data;
			sessions = Array.isArray(sessRes.data) ? sessRes.data : [];
			const currentAttempt = authState.attempt;
			if (currentAttempt?.pesertaId === authState.user?.id && currentAttempt && sessions.some((item) => item.id === currentAttempt.sessionId)) {
				void checkReceipt(currentAttempt.sessionId, false);
			}
		} catch (err: unknown) {
			errorMsg = getErrorMessage(err, 'Gagal memuat daftar sesi ujian.');
		} finally {
			loading = false;
		}
	}

	async function checkReceipt(id: number, reportMissing = true): Promise<void> {
		if (checkingReceipt !== null) return;
		checkingReceipt = id;
		try {
			const res = await apiRequest<unknown>(`/student/submission-status?session_id=${id}`, { timeoutMs: 4000 });
			const receipt = readStudentReceipt(res.data);
			if (receipt || reportMissing) {
				receipts[id] = { receipt, message: receipt ? '' : 'Belum ada tanda terima dari server untuk sesi ini.' };
			}
		} catch {
			if (reportMissing) {
				receipts[id] = { receipt: receipts[id]?.receipt ?? null, message: 'Status belum dapat diperiksa. Coba lagi setelah tersambung.' };
			}
		} finally {
			checkingReceipt = null;
		}
	}


	async function startSession(sess: ExamSession): Promise<void> {
		const user = authState.user;
		if (!user) {
			await goto('/student/login', { replaceState: true });
			return;
		}
		if (startingId !== null || receiptBlocksStart(receipts[sess.id]?.receipt) || sess.id !== authState.examSessionId || !sess.enterable || sess.has_package === false || sess.submitted) return;
		if (!authState.isExamStorageReady()) {
			startError = {
				id: sess.id,
				message: 'Ujian belum dimulai. Penyimpanan peramban penuh atau tidak tersedia. Hubungi pengawas.'
			};
			return;
		}
		startingId = sess.id;
		startError = null;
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
				resumed: res.data.resumed || res.data.claimed_transfer,
				examLabel: sessionTitle(sess),
				pesertaId: user.id,
				pesertaNoId: user.no_id ?? ''
			});
			await goto('/student/exam');
			if (res.data.resumed || res.data.claimed_transfer) {
				toastState.info('Sesi dilanjutkan. Periksa sisa waktu ujian.');
			}
		} catch (err: unknown) {
			startError = { id: sess.id, message: getErrorMessage(err, 'Tidak dapat memulai sesi ujian.', 'exam') };
		} finally {
			startingId = null;
		}
	}

	function tokenForAnotherSession(): void {
		const noId = authState.user?.no_id ?? '';
		const params = new URLSearchParams(noId ? { no_id: noId } : {});
		const query = params.toString();
		void goto(query ? `/student/login?${query}` : '/student/login');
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
		<div class="mx-auto flex min-h-16 max-w-4xl flex-wrap items-center justify-between gap-1 px-3 py-1 sm:px-8">
			<BrandMark size="sm" />
			<div class="flex items-center gap-1 sm:gap-3">
				<ThemeToggle iconOnly />
				<Button variant="ghost" size="sm" onclick={handleLogout} disabled={startingId !== null} aria-label="Keluar">
					<Icon name="logout" size={16} />
					<span class="hidden min-[390px]:inline">Keluar</span>
				</Button>
			</div>
		</div>
	</header>

	<main class="mx-auto w-full max-w-4xl px-4 py-7 [overflow-wrap:anywhere] sm:px-8 sm:py-12">
		<div class="mb-7">
			{#if examInfo?.exam_title}
				<p class="t-sm mb-2 font-semibold text-[var(--accent)]">{examInfo.exam_title}</p>
			{/if}
			<h1 class="t-section">Sesi ujian</h1>
			<div class="mt-4 flex flex-wrap items-center justify-between gap-3">
				<p class="t-body">
					<strong>{authState.user?.nama_peserta ?? 'Peserta'}</strong>
					<span class="t-sm tabular ml-1 text-[var(--text-muted)]">No. {authState.user?.no_id}</span>
				</p>
				{#if sessions.length > 0 && !errorMsg}
					<Button variant="secondary" size="sm" onclick={loadSessions} disabled={loading || startingId !== null}>
						<Icon name="refresh" size={15} /> Muat ulang
					</Button>
				{/if}
			</div>
		</div>

		{#if loading}
			<Spinner label="Memuat sesi ujian yang tersedia..." />
		{:else if errorMsg}
			<div role="alert" class="mt-6 rounded-xl border border-[var(--status-danger)]/35 bg-[var(--status-danger-soft)] p-5">
				<p class="t-body font-medium text-[var(--status-danger)]">{errorMsg}</p>
				<div class="mt-3">
					<Button variant="secondary" size="sm" onclick={loadSessions}>Coba lagi</Button>
				</div>
			</div>
		{:else if sessions.length === 0}
			<EmptyState
				icon="calendar"
				title="Belum ada sesi ujian untuk akun Anda"
				description="Tanyakan jadwal kelas dan ruang Anda kepada pengawas."
			>
				{#snippet action()}
					<Button variant="secondary" onclick={loadSessions}>Muat ulang daftar</Button>
				{/snippet}
			</EmptyState>
		{:else}
			<ul class="grid gap-3">
				{#each ordered as sess (sess.id)}
					{@const receipt = receipts[sess.id]?.receipt}
					{@const available = sess.enterable && sess.has_package !== false && !sess.submitted && !receiptBlocksStart(receipt)}
					{@const visited = authState.attempt?.sessionId === sess.id && authState.attempt?.pesertaId === authState.user?.id}
					<li class="flex flex-col gap-4 rounded-xl border bg-[var(--bg-surface)] p-5 sm:flex-row sm:items-center sm:justify-between sm:p-6 {available ? 'border-[var(--accent)]' : 'border-[var(--border-default)]'}">
						<div>
							<h2 class="text-lg font-semibold tracking-tight">{sessionTitle(sess)}</h2>
							<div class="t-sm tabular mt-2 flex flex-wrap items-center gap-x-4 gap-y-1 text-[var(--text-secondary)]">
								<span class="flex items-center gap-2">
									<Icon name="calendar" size={15} class="shrink-0" />
									{formatDateTime(sess.waktu_mulai)} – {formatDateTime(sess.waktu_selesai)}
								</span>
								{#if sess.durasi_menit}
									<span class="flex items-center gap-2"><Icon name="clock" size={15} />{sess.durasi_menit} menit</span>
								{/if}
							</div>
							{#if receipt}
								<p class="t-sm mt-2" role="status">{receiptLabel(receipt.state)}. Tanda terima: <strong>{receipt.id}</strong></p>
							{/if}
							{#if receipts[sess.id]?.message}
								<p class="t-sm mt-2" role="status">{receipts[sess.id]?.message}</p>
							{/if}
							{#if startError?.id === sess.id}
								<p class="t-sm mt-2 font-medium text-[var(--status-danger)]" role="alert">{startError.message}</p>
							{/if}
						</div>
						<div class="flex flex-wrap items-center gap-2 sm:shrink-0">
							{#if sess.submitted && !receipt}
								<StatusBadge tone="success">Sudah dikumpulkan</StatusBadge>
							{:else if sess.status === 'selesai' || sess.status === 'dibatalkan'}
								<StatusBadge>{sess.status === 'selesai' ? 'Sesi berakhir' : 'Sesi dibatalkan'}</StatusBadge>
							{:else if sess.has_package === false}
								<p class="t-sm text-[var(--status-warning)]">Soal belum tersedia. Hubungi pengawas.</p>
							{:else if !available}
								{#if !receipt}<StatusBadge>Di luar waktu masuk</StatusBadge>{/if}
							{:else if authState.examSessionId !== sess.id}
								<Button variant="secondary" class="w-full sm:w-auto" disabled={startingId !== null}
									aria-label={`Masukkan token untuk ${sessionTitle(sess)}`}
									onclick={tokenForAnotherSession}>Masukkan token</Button>
							{:else}
								<Button class="w-full sm:w-auto" disabled={startingId !== null} loading={startingId === sess.id} onclick={() => startSession(sess)}>
									{visited ? 'Buka kembali' : 'Mulai ujian'}
									<Icon name="arrow-right" size={16} />
								</Button>
							{/if}
							{#if receipt || visited || sess.submitted || sess.status === 'selesai'}
								<Button variant="ghost" size="sm" onclick={() => void checkReceipt(sess.id)}
									loading={checkingReceipt === sess.id} disabled={checkingReceipt !== null && checkingReceipt !== sess.id}>
									Cek tanda terima
								</Button>
							{/if}
						</div>
					</li>
				{/each}
			</ul>
		{/if}
	</main>
</div>
