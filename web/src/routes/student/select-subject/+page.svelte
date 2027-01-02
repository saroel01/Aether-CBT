<script lang="ts">
	import { onDestroy, onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { apiRequest } from '#lib/api/client.js';
	import { readStudentReceipt, receiptBlocksStart, receiptLabel, type StudentReceipt } from '#lib/exam/studentReceipt.js';
	import { authState } from '#lib/stores/auth.svelte.js';
	import { toastState } from '#lib/stores/toast.svelte.js';
	import { EXAM_KIND_LABEL, type ActiveExamInfo, type ExamSession, type StartSessionData } from '#lib/types/api.js';
	import { getErrorMessage } from '#lib/utils/errors.js';
	import { normalizeSchoolTimezone } from '#lib/api/school.js';
	import { formatDateTime, formatTime, toLocalDateTimeInput } from '#lib/utils/format.js';
	import { formatHMS } from '#lib/timer.js';
	import { leaveRule } from '#lib/exam/leaving.js';
	import { unsentExam } from '#lib/exam/unsentExam.js';
	import { duePart } from '#lib/utils/tryout.js';
	import AccountMenu from '#lib/components/ui/AccountMenu.svelte';
	import Avatar from '#lib/components/ui/Avatar.svelte';
	import BrandMark from '#lib/components/ui/BrandMark.svelte';
	import Button from '#lib/components/ui/Button.svelte';
	import EmptyState from '#lib/components/ui/EmptyState.svelte';
	import Icon from '#lib/components/ui/Icon.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';
	import StatusBadge from '#lib/components/ui/StatusBadge.svelte';
	import SubjectMark from '#lib/components/ui/SubjectMark.svelte';

	function sessionTitle(sess: ExamSession): string {
		if (sess.tryout_id && sess.mapel_nama) return sess.mapel_nama;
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
	let stale = $state(false);
	let lastLoad = 0;
	let loadedAt = $state(Date.now());
	let poll: ReturnType<typeof setInterval> | undefined;
	let startError = $state<{ id: number; message: string } | null>(null);
	let receipts = $state<Record<number, StudentReceipt>>({});

	// The exam that belongs to the token the student typed is the one this page is about.
	// The token of a tryout covers all its subjects, so the page moves on to the one that is due.
	const entered = $derived(sessions.find((s) => s.id === authState.examSessionId) ?? null);
	const series = $derived(entered?.tryout_id ? sessions.filter((s) => s.tryout_id === entered.tryout_id) : []);
	const current = $derived(series.length ? duePart(series, canEnter, loadedAt) ?? null : entered);
	const others = $derived(sessions.filter((s) => s.id !== entered?.id && !series.includes(s)).sort((a, b) =>
		Number(Boolean(b.enterable)) - Number(Boolean(a.enterable)) || Number(Boolean(a.submitted)) - Number(Boolean(b.submitted))
	));

	// In a tryout whose parts follow each other the student starts once. After that this page
	// is only the pause in between: it counts down and opens the next part.
	const sequential = $derived(Boolean(current?.berurutan));
	const underway = $derived(sequential && series.some((s) => s.submitted || wasOpened(s) || receiptBlocksStart(receipts[s.id])));
	const opensAt = $derived(sequential && current?.mulai_dalam ? loadedAt + current.mulai_dalam * 1000 : 0);
	let now = $state(Date.now());
	const wait = $derived(opensAt ? Math.max(0, Math.ceil((opensAt - now) / 1000)) : 0);
	const tried = new Set<number>();

	$effect(() => {
		if (!opensAt) return;
		now = Date.now();
		const tick = setInterval(() => (now = Date.now()), 1000);
		// Not everybody at the same moment.
		const open = setTimeout(() => void loadSessions(true), Math.min(opensAt - Date.now() + 300 + Math.random() * 2500, 2_000_000_000));
		return () => { clearInterval(tick); clearTimeout(open); };
	});
	$effect(() => {
		if (!current || !underway || loading || startingId !== null || !canEnter(current) || wasOpened(current) || tried.has(current.id)) return;
		tried.add(current.id);
		void startSession(current);
	});

	/** Answers of an exam that ended while this device was off still have to be sent, also when
	 * the server already handed in the copy it had. */
	function unsent(): boolean {
		const exam = sessions.find(wasOpened);
		if (!exam) return false;
		const receipt = receipts[exam.id];
		if (!receipt?.savedCopy && (exam.submitted || Date.parse(exam.waktu_selesai) > Date.now() || receiptBlocksStart(receipt))) return false;
		return unsentExam(authState.tenantId, authState.attempt);
	}

	function canEnter(sess: ExamSession): boolean {
		return Boolean(sess.enterable) && sess.has_package !== false && !sess.submitted && !receiptBlocksStart(receipts[sess.id]);
	}

	function wasOpened(sess: ExamSession): boolean {
		return authState.attempt?.sessionId === sess.id && authState.attempt?.pesertaId === authState.user?.id;
	}

	// Times follow the school, as on the token card, not the clock setting of the phone.
	const zone = $derived(normalizeSchoolTimezone(examInfo?.timezone));
	const clock = (iso: string) => formatTime(iso, zone).slice(0, 5);
	const localDay = (iso: string) => toLocalDateTimeInput(iso, zone).slice(0, 10);

	function dayName(iso: string): string {
		const date = new Date();
		if (localDay(iso) === localDay(date.toISOString())) return 'hari ini';
		date.setDate(date.getDate() + 1);
		if (localDay(iso) === localDay(date.toISOString())) return 'besok';
		return formatDateTime(iso, zone).replace(/(\d{4}).*$/, '$1');
	}

	// The school's own title names the semester exam; a quiz or tryout must not carry it.
	function occasion(s: ExamSession): string {
		return !s.jenis || s.jenis === 'semester' ? (examInfo?.exam_title ?? '') : EXAM_KIND_LABEL[s.jenis];
	}

	function schedule(sess: ExamSession): string {
		const end = localDay(sess.waktu_mulai) === localDay(sess.waktu_selesai) ? clock(sess.waktu_selesai) : formatDateTime(sess.waktu_selesai, zone);
		return `${formatDateTime(sess.waktu_mulai, zone)} – ${end}`;
	}

	// One short reason why an exam cannot be started. Only states what the data says.
	function blockedReason(sess: ExamSession): string {
		const receipt = receipts[sess.id];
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

	/** A quiet refresh keeps the page as it is and never replaces it with an error. */
	async function loadSessions(quiet = false): Promise<void> {
		lastLoad = Date.now();
		if (!quiet) {
			loading = true;
			startError = null;
			errorMsg = '';
		}
		try {
			const [infoRes, sessRes] = await Promise.all([
				apiRequest<ActiveExamInfo>('/student/active-info'),
				apiRequest<ExamSession[]>('/student/my-sessions')
			]);
			examInfo = infoRes.data;
			sessions = Array.isArray(sessRes.data) ? sessRes.data : [];
			loadedAt = Date.now();
			errorMsg = '';
			stale = false;
			if (unsent()) {
				await goto('/student/exam', { replaceState: true });
				return;
			}
			// The receipt of an exam that was opened or handed in shows by itself.
			for (const sess of sessions) {
				if (wasOpened(sess) || (sess.submitted && (sess.id === authState.examSessionId || series.includes(sess)))) void checkReceipt(sess.id);
			}
		} catch (err: unknown) {
			if (quiet) stale = !errorMsg;
			else errorMsg = getErrorMessage(err, 'Gagal memuat jadwal ujian.');
		} finally {
			loading = false;
		}
	}

	// A student who can start needs no refresh; one who waits sees the exam open by itself.
	function refresh(every = 25_000): void {
		if (document.hidden || loading || startingId !== null || Date.now() - lastLoad < every) return;
		if (current && !stale && (canEnter(current) || receipts[current.id]?.state === 'graded')) return;
		void loadSessions(true);
	}
	const refreshNow = (): void => refresh(3_000);

	async function checkReceipt(id: number): Promise<void> {
		try {
			const res = await apiRequest<unknown>(`/student/submission-status?session_id=${id}`, { timeoutMs: 4000 });
			const receipt = readStudentReceipt(res.data);
			if (!receipt) return;
			receipts[id] = receipt;
			if (receipt.savedCopy && unsent()) await goto('/student/exam', { replaceState: true });
		} catch {
			// The next refresh asks again.
		}
	}

	async function startSession(sess: ExamSession): Promise<void> {
		const user = authState.user;
		if (!user) {
			await goto('/student/login', { replaceState: true });
			return;
		}
		if (startingId !== null || receiptBlocksStart(receipts[sess.id]) || sess.id !== current?.id || !sess.enterable || sess.has_package === false || sess.submitted) return;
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
				examLabel: sess.tryout_id ? (sess.exam_nama ?? sessionTitle(sess)) : sessionTitle(sess),
				next: sess.berurutan ? series.find((s) => Date.parse(s.waktu_mulai) > Date.parse(sess.waktu_mulai))?.mapel_nama : undefined,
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
		// Spread over a few seconds, so a full room does not ask at the same moment.
		poll = setInterval(() => refresh(), 27_000 + Math.random() * 6_000);
	});
	onDestroy(() => clearInterval(poll));
</script>

<svelte:window ononline={refreshNow} />
<svelte:document onvisibilitychange={refreshNow} />

<svelte:head>
	<title>Ujian Anda | Aether CBT</title>
</svelte:head>

{#snippet notes(sess: ExamSession)}
	{@const receipt = receipts[sess.id]}
	{#if receipt}
		<p class="t-sm mt-2 text-[var(--text-secondary)]" role="status">{#if !receiptBlocksStart(receipt)}{receiptLabel(receipt.state)}. {/if}Tanda terima: <strong class="tabular">{receipt.id}</strong></p>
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
					<Button variant="secondary" onclick={() => loadSessions()}>Coba lagi</Button>
				</div>
			</div>
		{:else if sessions.length === 0}
			<h1 class="sr-only">Ujian Anda</h1>
			<EmptyState icon="calendar" title="Belum ada jadwal ujian untuk Anda" description="Tanyakan jadwal kelas dan ruang Anda kepada pengawas.">
				{#snippet action()}
					<Button variant="secondary" onclick={() => loadSessions()}>Muat ulang</Button>
				{/snippet}
			</EmptyState>
		{:else}
			{#if current}
				{@const ready = canEnter(current)}
				<section aria-labelledby="current-exam" class="card overflow-hidden">
					<div class="lead">
						<h1 id="current-exam" class="t-section">{sessionTitle(current)}</h1>
						{#if occasion(current) && occasion(current) !== current.exam_nama}
							<p class="mt-1.5">{current.tryout_nama || occasion(current)}</p>
						{/if}
						<p class="tabular mt-4 flex flex-wrap items-center gap-x-5 gap-y-1.5">
							<span class="flex items-center gap-2"><Icon name="calendar" size={16} />{schedule(current)}</span>
							{#if current.durasi_menit}<span class="flex items-center gap-2"><Icon name="clock" size={16} />{current.durasi_menit} menit</span>{/if}
							{#if current.question_count}<span class="flex items-center gap-2"><Icon name="file-text" size={16} />{current.question_count} soal</span>{/if}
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
						{#if ready || (wait && wait < 3600)}
							<ul class="rules t-body mt-5">
								<li><Icon name="lock" size={18} /><span><strong>Tetap di layar ujian.</strong> Membuka aplikasi lain, pindah tab, atau mematikan layar dicatat sebagai keluar. {leaveRule(examInfo?.infraction_limit ?? 0)}</span></li>
								<li><Icon name="wifi-off" size={18} /><span>{#if current.practice}<strong>Soal diberikan satu per satu.</strong> Kalau sambungan putus, tunggu sampai tersambung lagi. Jawaban yang sudah ditulis tidak hilang.{:else}<strong>Kalau sambungan putus, tetap kerjakan.</strong> Jawaban Anda disimpan di perangkat ini.{/if}</span></li>
								<li><Icon name="clock" size={18} /><span><strong>Saat waktu habis,</strong> jawaban dikumpulkan otomatis.</span></li>
							</ul>
						{/if}
						<div class="mt-5">
							{#if ready}
								<Button size="lg" fullWidth disabled={startingId !== null} loading={startingId === current.id} onclick={() => startSession(current)}>
									{wasOpened(current) ? 'Lanjutkan ujian' : 'Mulai ujian'}
								</Button>
							{:else if wait && wait < 3600}
								<div class="rounded-lg bg-[var(--bg-subtle)] p-4 text-center">
									<p class="t-body font-medium">{underway ? 'Bagian berikutnya dimulai dalam' : 'Tryout dimulai dalam'}</p>
									<p class="clock tabular" role="timer">{formatHMS(wait)}</p>
									<p class="t-sm text-[var(--text-secondary)]">{underway ? 'Tunggu di halaman ini. Soalnya terbuka sendiri.' : 'Tunggu di halaman ini. Tombol Mulai ujian muncul saat waktunya tiba.'}</p>
								</div>
							{:else}
								<p class="t-body rounded-lg bg-[var(--bg-subtle)] p-4 font-medium" role="status">{underway && series.every((s) => s.submitted || Date.parse(s.waktu_selesai) <= loadedAt) ? 'Semua bagian tryout ini sudah selesai' : blockedReason(current)}.</p>
							{/if}
						</div>
						{#if startError?.id === current.id}
							<p class="t-body mt-3 font-medium text-[var(--status-danger)]" role="alert">{startError.message}</p>
							{#if current.tryout_id}<div class="mt-3"><Button variant="secondary" onclick={tokenForAnotherSession}>Masukkan token baru</Button></div>{/if}
						{/if}
						{@render notes(current)}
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

			{#if current && series.length > 1}
				<section aria-labelledby="series" class="mt-8">
					<h2 id="series" class="card-title">{sequential ? 'Bagian tryout ini' : 'Mapel Anda di tryout ini'}</h2>
					<ol class="card mt-3 divide-y divide-[var(--border-default)]">
						{#each series as sess (sess.id)}
							{@const done = sess.submitted || receiptBlocksStart(receipts[sess.id])}
							<li class="flex items-center gap-3.5 px-5 py-3.5" aria-current={sess.id === current.id ? 'step' : undefined}>
								<SubjectMark name={sessionTitle(sess)} />
								<div class="flex min-w-0 flex-1 flex-col items-start gap-x-4 gap-y-1.5 sm:flex-row sm:items-center sm:justify-between">
									<div class="min-w-0">
										<h3 class="t-body font-medium">{sessionTitle(sess)}</h3>
										<p class="t-sm tabular text-[var(--text-muted)]">{schedule(sess)}</p>
									</div>
									<StatusBadge tone={done ? 'success' : canEnter(sess) ? 'accent' : 'neutral'}>{done ? 'Sudah dikumpulkan' : canEnter(sess) ? 'Bisa dimulai' : Date.parse(sess.waktu_selesai) <= loadedAt || sess.status === 'selesai' ? 'Terlewat' : 'Belum dibuka'}</StatusBadge>
								</div>
							</li>
						{/each}
					</ol>
					<p class="t-sm mt-3 text-[var(--text-muted)]">{sequential ? 'Setiap bagian punya waktu sendiri. Bagian yang sudah lewat tidak bisa dibuka lagi.' : 'Token Anda berlaku untuk semua mapel di atas. Halaman ini membuka mapel berikutnya dengan sendirinya.'}</p>
				</section>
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
							</li>
						{/each}
					</ul>
				</section>
			{/if}

			{#if stale}
				<div class="mt-6 flex flex-wrap items-center justify-between gap-3" role="status">
					<p class="t-sm text-[var(--text-secondary)]">Jadwal belum bisa diperbarui. Periksa sambungan Wi-Fi.</p>
					<Button variant="secondary" size="sm" onclick={() => loadSessions(true)} disabled={startingId !== null}>Coba lagi</Button>
				</div>
			{/if}
		{/if}
	</main>
</div>

<style>
	.lead { padding: 1.5rem 1.25rem; color: #C9D4EE; background: radial-gradient(130% 140% at 0% 0%, #2B4585 0%, transparent 62%), var(--night); }
	.lead h1 { color: #fff; }
	.rules { display: grid; gap: .625rem; color: var(--text-secondary); }
	.rules li { display: flex; gap: .625rem; }
	.rules li > :global(svg) { flex: none; margin-top: .2rem; color: var(--text-muted); }
	.rules strong { font-weight: 600; color: var(--text-primary); }
	.clock { font-size: 2.5rem; font-weight: 600; line-height: 1.3; letter-spacing: -.02em; }
	@media (min-width: 40rem) { .lead { padding: 1.75rem; } }
</style>
