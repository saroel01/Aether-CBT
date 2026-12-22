<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { apiRequest } from '#lib/api/client.js';
	import { readStudentReceipt, receiptBlocksStart, receiptLabel, type StudentReceipt } from '#lib/exam/studentReceipt.js';
	import { authState } from '#lib/stores/auth.svelte.js';
	import { toastState } from '#lib/stores/toast.svelte.js';
	import type { ActiveExamInfo, ExamSession, StartSessionData } from '#lib/types/api.js';
	import { getErrorMessage } from '#lib/utils/errors.js';
	import { formatDateTime, formatTime, toLocalDateTimeInput } from '#lib/utils/format.js';
	import AccountMenu from '#lib/components/ui/AccountMenu.svelte';
	import Avatar from '#lib/components/ui/Avatar.svelte';
	import BrandMark from '#lib/components/ui/BrandMark.svelte';
	import Button from '#lib/components/ui/Button.svelte';
	import EmptyState from '#lib/components/ui/EmptyState.svelte';
	import Icon from '#lib/components/ui/Icon.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';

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

	// The exam that belongs to the token the student typed is the one this page is about.
	const current = $derived(sessions.find((s) => s.id === authState.examSessionId) ?? null);
	const others = $derived(sessions.filter((s) => s.id !== authState.examSessionId).sort((a, b) =>
		Number(Boolean(b.enterable)) - Number(Boolean(a.enterable)) || Number(Boolean(a.submitted)) - Number(Boolean(b.submitted))
	));

	function canEnter(sess: ExamSession): boolean {
		return Boolean(sess.enterable) && sess.has_package !== false && !sess.submitted && !receiptBlocksStart(receipts[sess.id]?.receipt);
	}

	function wasOpened(sess: ExamSession): boolean {
		return authState.attempt?.sessionId === sess.id && authState.attempt?.pesertaId === authState.user?.id;
	}

	const clock = (iso: string) => formatTime(iso).slice(0, 5);
	const localDay = (iso: string) => toLocalDateTimeInput(iso).slice(0, 10);

	function dayName(iso: string): string {
		const date = new Date();
		if (localDay(iso) === localDay(date.toISOString())) return 'hari ini';
		date.setDate(date.getDate() + 1);
		if (localDay(iso) === localDay(date.toISOString())) return 'besok';
		return formatDateTime(iso).replace(/(\d{4}).*$/, '$1');
	}

	function schedule(sess: ExamSession): string {
		const end = localDay(sess.waktu_mulai) === localDay(sess.waktu_selesai) ? clock(sess.waktu_selesai) : formatDateTime(sess.waktu_selesai);
		return `${formatDateTime(sess.waktu_mulai)} – ${end}`;
	}

	// One short reason why an exam cannot be started. Only states what the data says.
	function blockedReason(sess: ExamSession): string {
		const receipt = receipts[sess.id]?.receipt;
		if (receipt && receiptBlocksStart(receipt)) return receiptLabel(receipt.state);
		if (sess.submitted) return 'Jawaban sudah dikumpulkan';
		if (sess.status === 'selesai') return 'Ujian sudah berakhir';
		if (sess.status === 'dibatalkan') return 'Ujian dibatalkan';
		if (sess.has_package === false) return 'Soal belum tersedia. Panggil pengawas';
		const start = new Date(sess.waktu_mulai).getTime();
		if (start > Date.now()) return `Mulai ${dayName(sess.waktu_mulai)}, ${clock(sess.waktu_mulai)}`;
		if (new Date(sess.waktu_selesai).getTime() <= Date.now()) return 'Waktu ujian sudah berakhir';
		return 'Belum bisa dibuka. Panggil pengawas';
	}

	function canCheckReceipt(sess: ExamSession): boolean {
		return Boolean(receipts[sess.id]?.receipt) || wasOpened(sess) || Boolean(sess.submitted) || sess.status === 'selesai';
	}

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
			errorMsg = getErrorMessage(err, 'Gagal memuat jadwal ujian.');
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
				receipts[id] = { receipt, message: receipt ? '' : 'Belum ada tanda terima untuk ujian ini.' };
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
				message: 'Ujian belum dimulai karena penyimpanan di perangkat ini penuh atau diblokir. Panggil pengawas.'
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
				toastState.info('Ujian dilanjutkan. Periksa sisa waktu.');
			}
		} catch (err: unknown) {
			startError = { id: sess.id, message: getErrorMessage(err, 'Tidak dapat memulai ujian.', 'exam') };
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
	<title>Ujian Anda | Aether CBT</title>
</svelte:head>

{#snippet notes(sess: ExamSession)}
	{@const receipt = receipts[sess.id]?.receipt}
	{#if receipt}
		<p class="t-sm mt-2 text-[var(--text-secondary)]" role="status">{receiptLabel(receipt.state)}. Tanda terima: <strong class="tabular">{receipt.id}</strong></p>
	{/if}
	{#if receipts[sess.id]?.message}
		<p class="t-sm mt-2 text-[var(--text-secondary)]" role="status">{receipts[sess.id]?.message}</p>
	{/if}
{/snippet}

{#snippet receiptButton(sess: ExamSession)}
	{#if canCheckReceipt(sess)}
		<Button variant="ghost" size="sm" class="-ml-3.5" onclick={() => void checkReceipt(sess.id)}
			loading={checkingReceipt === sess.id} disabled={checkingReceipt !== null && checkingReceipt !== sess.id}>
			Cek tanda terima
		</Button>
	{/if}
{/snippet}

<div class="flex min-h-dvh flex-col bg-[var(--bg-canvas)] text-[var(--text-primary)]">
	<header class="border-b border-[var(--border-default)] bg-[var(--bg-surface)]">
		<div class="mx-auto flex min-h-16 max-w-2xl items-center justify-between gap-2 px-4">
			<BrandMark size="sm" />
			<AccountMenu name={authState.user?.nama_peserta ?? 'Siswa'} onlogout={handleLogout} logoutDisabled={startingId !== null} />
		</div>
	</header>

	<main class="mx-auto w-full max-w-2xl px-4 py-8 [overflow-wrap:anywhere] sm:py-12">
		{#if loading}
			<h1 class="sr-only">Ujian Anda</h1>
			<Spinner label="Memuat jadwal ujian…" />
		{:else if errorMsg}
			<h1 class="t-section">Ujian Anda</h1>
			<div role="alert" class="mt-5 rounded-xl bg-[var(--status-danger-soft)] p-4">
				<p class="t-body font-medium text-[var(--status-danger)]">{errorMsg}</p>
				<div class="mt-3">
					<Button variant="secondary" onclick={loadSessions}>Coba lagi</Button>
				</div>
			</div>
		{:else if sessions.length === 0}
			<h1 class="sr-only">Ujian Anda</h1>
			<EmptyState icon="calendar" title="Belum ada jadwal ujian untuk Anda" description="Tanyakan jadwal kelas dan ruang Anda kepada pengawas.">
				{#snippet action()}
					<Button variant="secondary" onclick={loadSessions}>Muat ulang</Button>
				{/snippet}
			</EmptyState>
		{:else}
			{#if current}
				{@const ready = canEnter(current)}
				<section aria-labelledby="current-exam" class="card overflow-hidden">
					<div class="lead">
						<h1 id="current-exam" class="t-section">{sessionTitle(current)}</h1>
						{#if examInfo?.exam_title && examInfo.exam_title !== current.exam_nama}
							<p class="mt-1.5">{examInfo.exam_title}</p>
						{/if}
						<p class="tabular mt-4 flex flex-wrap items-center gap-x-5 gap-y-1.5">
							<span class="flex items-center gap-2"><Icon name="calendar" size={16} />{schedule(current)}</span>
							{#if current.durasi_menit}<span class="flex items-center gap-2"><Icon name="clock" size={16} />{current.durasi_menit} menit</span>{/if}
						</p>
					</div>
					<div class="p-5 sm:p-7">
						<div class="flex items-center gap-3">
							<Avatar name={authState.user?.nama_peserta ?? 'Siswa'} />
							<p class="t-body min-w-0">
								<strong class="font-semibold">{authState.user?.nama_peserta ?? 'Siswa'}</strong>
								<span class="t-sm tabular block text-[var(--text-muted)]">Nomor peserta {authState.user?.no_id}</span>
							</p>
						</div>
						<div class="mt-5">
							{#if ready}
								<Button size="lg" fullWidth disabled={startingId !== null} loading={startingId === current.id} onclick={() => startSession(current)}>
									{wasOpened(current) ? 'Lanjutkan ujian' : 'Mulai ujian'}
								</Button>
							{:else}
								<p class="t-body rounded-lg bg-[var(--bg-subtle)] p-4 font-medium" role="status">{blockedReason(current)}.</p>
							{/if}
						</div>
						{#if startError?.id === current.id}
							<p class="t-body mt-3 font-medium text-[var(--status-danger)]" role="alert">{startError.message}</p>
						{/if}
						{@render notes(current)}
						<div class="mt-1">{@render receiptButton(current)}</div>
					</div>
				</section>
			{:else}
				<h1 class="t-section">Ujian Anda</h1>
				<p class="t-body mt-3">
					<strong class="font-semibold">{authState.user?.nama_peserta ?? 'Siswa'}</strong>
					<span class="tabular block text-[var(--text-muted)]">Nomor peserta {authState.user?.no_id}</span>
				</p>
				<div class="mt-5 rounded-xl bg-[var(--status-warning-soft)] p-4">
					<p class="t-body font-medium text-[var(--status-warning)]">Ujian untuk token Anda tidak ada di jadwal. Panggil pengawas atau masukkan token lain.</p>
					<div class="mt-3"><Button variant="secondary" onclick={tokenForAnotherSession}>Masukkan token</Button></div>
				</div>
			{/if}

			{#if others.length > 0}
				<section aria-labelledby="other-exams" class="mt-8">
					<h2 id="other-exams" class="card-title">Jadwal lain</h2>
					<ul class="card mt-3 divide-y divide-[var(--border-default)]">
						{#each others as sess (sess.id)}
							<li class="px-5 py-3.5">
								<div class="flex flex-wrap items-center justify-between gap-x-4 gap-y-2">
									<div class="min-w-0">
										<h3 class="t-body font-medium">{sessionTitle(sess)}</h3>
										<p class="t-sm tabular text-[var(--text-muted)]">{schedule(sess)}{#if sess.durasi_menit}, {sess.durasi_menit} menit{/if}</p>
										{#if !canEnter(sess)}<p class="t-sm text-[var(--text-secondary)]">{blockedReason(sess)}</p>{/if}
									</div>
									{#if canEnter(sess)}
										<Button variant="secondary" size="sm" disabled={startingId !== null} aria-label={`Masukkan token untuk ${sessionTitle(sess)}`} onclick={tokenForAnotherSession}>Masukkan token</Button>
									{/if}
								</div>
								{@render notes(sess)}
								{@render receiptButton(sess)}
							</li>
						{/each}
					</ul>
				</section>
			{/if}

			<div class="mt-6">
				<Button variant="ghost" size="sm" class="-ml-3.5" onclick={loadSessions} disabled={loading || startingId !== null}>
					<Icon name="refresh" size={16} /> Muat ulang jadwal
				</Button>
			</div>
		{/if}
	</main>
</div>

<style>
	.lead { padding: 1.5rem 1.25rem; color: #C9D4EE; background: radial-gradient(130% 140% at 0% 0%, #2B4585 0%, transparent 62%), var(--night); }
	.lead h1 { color: #fff; }
	@media (min-width: 40rem) { .lead { padding: 1.75rem; } }
</style>
