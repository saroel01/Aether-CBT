<script lang="ts">
	import { apiRequest, studentLoginQrUrl } from '#lib/api/client.js';
	import { authState } from '#lib/stores/auth.svelte.js';
	import { toastState } from '#lib/stores/toast.svelte.js';
	import type {
		ClassRoom,
		Exam,
		ExamRoom,
		ExamSession,
		ExamSettings,
		SoalPackage,
		Student,
		Subject
	} from '#lib/types/api.js';
	import { copyText } from '#lib/utils/clipboard.js';
	import { getErrorMessage } from '#lib/utils/errors.js';
	import { formatDateTime, formatTime } from '#lib/utils/format.js';
	import LoginPortal from '#lib/components/domain/LoginPortal.svelte';
	import SubmissionFailuresBanner from '#lib/components/domain/SubmissionFailuresBanner.svelte';
	import Button from '#lib/components/ui/Button.svelte';
	import Icon from '#lib/components/ui/Icon.svelte';
	import LinkButton from '#lib/components/ui/LinkButton.svelte';
	import Select, { type SelectOption } from '#lib/components/ui/Select.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';
	import StatusBadge from '#lib/components/ui/StatusBadge.svelte';

	type NextStepAction =
		| {
				kind: 'todo';
				stepNumber: number;
				title: string;
				description: string;
				ctaLabel: string;
				href: string;
		  }
		| {
				kind: 'ready';
				session: ExamSession;
		  };

	let loading = $state(false);
	let students = $state<Student[]>([]);
	let classes = $state<ClassRoom[]>([]);
	let rooms = $state<ExamRoom[]>([]);
	let subjects = $state<Subject[]>([]);
	let packages = $state<SoalPackage[]>([]);
	let exams = $state<Exam[]>([]);
	let sessions = $state<ExamSession[]>([]);
	let settings = $state<ExamSettings | null>(null);
	let selectedSessionId = $state<number>(0);

	const isLoggedIn = $derived(
		authState.isAuthenticated && (authState.role === 'admin' || authState.role === 'superadmin')
	);

	const linkedExams = $derived(exams.filter((ex) => Boolean(ex.soal_package_id)));

	const readySessions = $derived.by(() => {
		const eligible = sessions.filter(
			(s) =>
				(s.status === 'aktif' || s.status === 'terjadwal') &&
				s.has_package !== false &&
				(s.kelas_ids?.length ?? 0) > 0
		);
		return eligible.sort((a, b) => {
			if (a.status === 'aktif' && b.status !== 'aktif') return -1;
			if (b.status === 'aktif' && a.status !== 'aktif') return 1;
			return a.waktu_mulai.localeCompare(b.waktu_mulai);
		});
	});

	const activeHandoverSession = $derived(
		readySessions.find((s) => s.id === selectedSessionId) ?? readySessions[0] ?? null
	);

	const handoverSessionOptions = $derived<SelectOption<number>[]>(
		readySessions.map((s) => ({
			value: s.id,
			label:
				s.exam_nama && s.nama && s.exam_nama.toLowerCase() !== s.nama.toLowerCase()
					? `${s.exam_nama} (${s.nama})`
					: s.exam_nama || s.nama || `Gelombang #${s.id}`
		}))
	);

	const handoverRooms = $derived.by(() => {
		const sess = activeHandoverSession;
		if (!sess) return [] as ExamRoom[];
		const explicitRoomIds = sess.ruang_ids ?? [];
		if (explicitRoomIds.length > 0) {
			const set = new Set(explicitRoomIds);
			return rooms.filter((r) => set.has(r.id));
		}
		const linkedClassSet = new Set(sess.kelas_ids ?? []);
		const usedRoomIds = new Set(
			students
				.filter((st) => st.ruang_id > 0 && linkedClassSet.has(st.kelas_id))
				.map((st) => st.ruang_id)
		);
		return rooms.filter((r) => usedRoomIds.has(r.id));
	});

	const nextStep = $derived.by<NextStepAction>(() => {
		if (subjects.length === 0) {
			return {
				kind: 'todo',
				stepNumber: 1,
				title: 'Buat mata pelajaran yang akan diujikan',
				description: 'Mulai dengan mendaftarkan mata pelajaran agar dapat ditautkan ke kelas dan definisi ujian.',
				ctaLabel: 'Tambah mapel',
				href: '/admin/mapel'
			};
		}
		if (classes.length === 0) {
			return {
				kind: 'todo',
				stepNumber: 2,
				title: 'Buat kelas, lalu centang mapelnya',
				description: 'Kelompokkan peserta berdasarkan kelas agar jadwal gelombang bisa diarahkan dengan tepat.',
				ctaLabel: 'Buka kelas',
				href: '/admin/classes'
			};
		}
		if (rooms.length === 0) {
			return {
				kind: 'todo',
				stepNumber: 3,
				title: 'Buat ruang dan akun pengawasnya',
				description: 'Setiap ruang memiliki nama pengguna pengawas sendiri untuk memproyeksikan token dan memantau meja.',
				ctaLabel: 'Buka ruang',
				href: '/admin/rooms'
			};
		}
		if (students.length === 0) {
			return {
				kind: 'todo',
				stepNumber: 4,
				title: 'Masukkan peserta ke kelas dan ruang',
				description: 'Tambah peserta satu per satu atau impor sekaligus lewat berkas CSV.',
				ctaLabel: 'Tambah atau impor',
				href: '/admin/students'
			};
		}
		if (packages.length === 0) {
			return {
				kind: 'todo',
				stepNumber: 5,
				title: 'Unggah paket soal',
				description: 'Unggah arsip ZIP hasil terbit HTML5 agar bisa dipasang ke definisi ujian.',
				ctaLabel: 'Unggah paket',
				href: '/admin/soal-packages'
			};
		}
		if (linkedExams.length === 0) {
			return {
				kind: 'todo',
				stepNumber: 6,
				title: 'Hubungkan paket ke mata pelajaran',
				description: 'Buat definisi ujian dan tempelkan paket soal yang sudah diunggah.',
				ctaLabel: 'Buat ujian',
				href: '/admin/exams'
			};
		}
		if (!activeHandoverSession) {
			return {
				kind: 'todo',
				stepNumber: 7,
				title: 'Buat gelombang, masukkan kelas, baru aktifkan',
				description: 'Jadwalkan gelombang dari ujian yang sudah berpakaian paket soal, tautkan minimal satu kelas, lalu aktifkan.',
				ctaLabel: 'Buat gelombang',
				href: '/admin/exam-sessions'
			};
		}
		return {
			kind: 'ready',
			session: activeHandoverSession
		};
	});

	let loadedForToken = '';

	$effect(() => {
		const token = authState.token ?? '';
		if (isLoggedIn && token && token !== loadedForToken) {
			loadedForToken = token;
			void loadDashboard();
		}
	});

	async function loadDashboard(): Promise<void> {
		loading = true;
		try {
			const [stRes, clRes, rmRes, mpRes, pkgRes, exRes, sessRes, setRes] = await Promise.all([
				apiRequest<Student[]>('/students'),
				apiRequest<ClassRoom[]>('/classes'),
				apiRequest<ExamRoom[]>('/rooms'),
				apiRequest<Subject[]>('/mapel'),
				apiRequest<SoalPackage[]>('/admin/soal-packages'),
				apiRequest<Exam[]>('/admin/exams'),
				apiRequest<ExamSession[]>('/admin/exam-sessions'),
				apiRequest<ExamSettings>('/admin/settings')
			]);
			students = Array.isArray(stRes.data) ? stRes.data : [];
			classes = Array.isArray(clRes.data) ? clRes.data : [];
			rooms = Array.isArray(rmRes.data) ? rmRes.data : [];
			subjects = Array.isArray(mpRes.data) ? mpRes.data : [];
			packages = Array.isArray(pkgRes.data) ? pkgRes.data : [];
			exams = Array.isArray(exRes.data) ? exRes.data : [];
			sessions = Array.isArray(sessRes.data) ? sessRes.data : [];
			settings = setRes.data;
			if (selectedSessionId === 0 && readySessions[0]) {
				selectedSessionId = readySessions[0].id;
			}
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Gagal memuat ringkasan dasbor.'));
		} finally {
			loading = false;
		}
	}

	async function copyHandoverToken(): Promise<void> {
		const tok = activeHandoverSession?.token;
		if (!tok) return;
		if (await copyText(tok)) {
			toastState.success('Token ujian disalin ke papan klip.');
		}
	}
</script>

<svelte:head>
	<title>{isLoggedIn ? 'Dasbor Administrator' : 'Masuk Administrator'} | Aether CBT</title>
</svelte:head>

{#if !isLoggedIn}
	<LoginPortal initialRole="admin" onAdminSuccess={() => void loadDashboard()} />
{:else}
	<div class="flex flex-col gap-6">
		<div class="flex flex-wrap items-end justify-between gap-4">
			<div>
				<h1 class="t-section text-[var(--text-primary)]">
					{settings?.exam_title || 'Dasbor ujian'}
				</h1>
				<p class="t-sm mt-1 text-[var(--text-muted)]">
					Status kesiapan ujian dan serah-terima token ke pengawas ruang.
				</p>
			</div>
			<Button variant="secondary" size="sm" onclick={loadDashboard} disabled={loading}>
				<Icon name="refresh" size={15} />
				<span>Segarkan</span>
			</Button>
		</div>

		<SubmissionFailuresBanner />

		{#if loading}
			<Spinner label="Memeriksa kesiapan ujian..." />
		{:else}
			<!-- Primary Next-Step or Handover Card -->
			{#if nextStep.kind === 'todo'}
				<section class="rounded-2xl border border-[var(--accent)]/35 bg-[var(--bg-surface)] p-6 shadow-[var(--shadow-card)]">
					<div class="flex flex-col justify-between gap-5 sm:flex-row sm:items-center">
						<div class="min-w-0">
							<p class="t-sm font-medium text-[var(--accent)]">Langkah persiapan berikutnya ({nextStep.stepNumber} dari 7)</p>
							<h2 class="t-section mt-1 text-[var(--text-primary)]">{nextStep.title}</h2>
							<p class="t-body prose-measure mt-1.5 text-[var(--text-secondary)]">{nextStep.description}</p>
						</div>
						<div class="shrink-0">
							<LinkButton href={nextStep.href} variant="primary" size="lg">
								<span>{nextStep.ctaLabel}</span>
								<Icon name="arrow-right" size={16} />
							</LinkButton>
						</div>
					</div>
				</section>
			{:else}
				<section class="rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface)] p-6 shadow-[var(--shadow-card)]">
					<div class="flex flex-wrap items-start justify-between gap-4 border-b border-[var(--border-default)] pb-4">
						<div>
							<div class="flex flex-wrap items-center gap-2.5">
								<h2 class="t-section text-[var(--text-primary)]">
									{nextStep.session.exam_nama || nextStep.session.nama || 'Gelombang siap'}
								</h2>
								<StatusBadge tone={nextStep.session.status === 'aktif' ? 'success' : 'accent'}>
									{nextStep.session.status === 'aktif' ? 'Aktif' : 'Terjadwal'}
								</StatusBadge>
							</div>
							<p class="t-sm tabular mt-1 text-[var(--text-muted)]">
								{#if nextStep.session.nama && nextStep.session.nama !== nextStep.session.exam_nama}
									{nextStep.session.nama} ·
								{/if}
								{formatDateTime(nextStep.session.waktu_mulai)} sampai {formatTime(nextStep.session.waktu_selesai)}
							</p>
						</div>

						{#if readySessions.length > 1}
							<div class="w-64">
								<Select
									options={handoverSessionOptions}
									value={activeHandoverSession?.id ?? 0}
									onchange={(id) => (selectedSessionId = id)}
									placeholder="Pilih gelombang"
								/>
							</div>
						{/if}
					</div>

					<div class="mt-5 grid grid-cols-1 gap-6 lg:grid-cols-12">
						<div class="flex flex-col justify-between gap-4 lg:col-span-7">
							<div>
								<p class="t-sm text-[var(--text-muted)]">Token ujian</p>
								<div class="mt-1.5 flex flex-wrap items-center gap-3">
									<span class="tabular font-display text-4xl font-extrabold tracking-[0.2em] text-[var(--accent)]">
										{nextStep.session.token}
									</span>
									<Button variant="primary" size="sm" onclick={copyHandoverToken}>
										<Icon name="copy" size={15} />
										<span>Salin token ujian</span>
									</Button>
									<LinkButton href="/admin/exam-sessions" variant="secondary" size="sm">
										Kelola gelombang
									</LinkButton>
								</div>
								<p class="t-sm prose-measure mt-3 text-[var(--text-secondary)]">
									Serahkan token ujian ini kepada pengawas ruang. Alamat LAN untuk komputer peserta tersedia di Panel Proktor.
								</p>
							</div>

							<div class="border-t border-[var(--border-default)] pt-4">
								<p class="t-sm font-medium text-[var(--text-primary)]">Ruang tertaut dan akun pengawas</p>
								{#if handoverRooms.length === 0}
									<p class="t-sm mt-1 text-[var(--text-muted)]">
										Kelas tertaut: {(nextStep.session.kelas_names ?? []).join(', ') || '-'}. Pastikan peserta kelas tersebut sudah ditempatkan di ruang ujian.
									</p>
								{:else}
									<div class="mt-2 flex flex-wrap gap-2">
										{#each handoverRooms as rm (rm.id)}
											<span class="t-sm rounded-lg border border-[var(--border-default)] bg-[var(--bg-subtle)]/60 px-3 py-1 text-[var(--text-primary)]">
												{rm.nama_ruang} · <span class="text-[var(--text-muted)]">{rm.username}</span>
											</span>
										{/each}
									</div>
								{/if}
							</div>
						</div>

						<div class="flex flex-col items-center justify-center rounded-xl border border-[var(--border-default)] bg-[var(--bg-subtle)]/35 p-4 lg:col-span-5">
							<div class="rounded-lg border border-[var(--border-default)] bg-white p-3">
								<img
									src={studentLoginQrUrl(nextStep.session.token)}
									alt="Kode QR token ujian"
									class="h-36 w-36 object-contain"
								/>
							</div>
							<p class="t-sm mt-2 text-center text-[var(--text-muted)]">
								Token yang sama tampil di Panel Proktor dan meja Pengawas.
							</p>
						</div>
					</div>
				</section>
			{/if}

			<!-- Clickable Master Data summary rail in workflow order -->
			<section
				aria-label="Ringkasan master data"
				class="grid grid-cols-2 divide-y divide-[var(--border-default)] overflow-hidden rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface)] shadow-[var(--shadow-card)] sm:grid-cols-4 sm:divide-x sm:divide-y-0"
			>
				<a href="/admin/mapel" class="ui-transition block px-6 py-5 no-underline hover:bg-[var(--bg-subtle)]/50">
					<p class="t-sm text-[var(--text-muted)]">Mata pelajaran</p>
					<p class="t-section tabular mt-1.5 text-[var(--text-primary)]">{subjects.length}</p>
				</a>
				<a href="/admin/classes" class="ui-transition block px-6 py-5 no-underline hover:bg-[var(--bg-subtle)]/50">
					<p class="t-sm text-[var(--text-muted)]">Kelas aktif</p>
					<p class="t-section tabular mt-1.5 text-[var(--text-primary)]">{classes.length}</p>
				</a>
				<a href="/admin/rooms" class="ui-transition block px-6 py-5 no-underline hover:bg-[var(--bg-subtle)]/50">
					<p class="t-sm text-[var(--text-muted)]">Ruang ujian</p>
					<p class="t-section tabular mt-1.5 text-[var(--text-primary)]">{rooms.length}</p>
				</a>
				<a href="/admin/students" class="ui-transition block px-6 py-5 no-underline hover:bg-[var(--bg-subtle)]/50">
					<p class="t-sm text-[var(--text-muted)]">Peserta terdaftar</p>
					<p class="t-section tabular mt-1.5 text-[var(--text-primary)]">{students.length}</p>
				</a>
			</section>

			<!-- Direct link to unified Results page (exports live in /admin/results) -->
			<section class="flex flex-wrap items-center justify-between gap-4 rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface)] px-6 py-5 shadow-[var(--shadow-card)]">
				<div>
					<h2 class="t-body font-semibold text-[var(--text-primary)]">Hasil ujian dan unduhan</h2>
					<p class="t-sm mt-1 text-[var(--text-muted)]">
						Lihat daftar nilai peserta, koreksi esai, dan unduh rekap CSV, Excel, atau PDF di halaman Hasil ujian.
					</p>
				</div>
				<LinkButton href="/admin/results" variant="secondary">
					<span>Buka Hasil ujian</span>
					<Icon name="arrow-right" size={16} />
				</LinkButton>
			</section>
		{/if}
	</div>
{/if}
