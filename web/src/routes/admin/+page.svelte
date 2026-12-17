<script lang="ts">
	import { onMount } from 'svelte';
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
	import { loadSchoolTimezone } from '#lib/api/school.js';
	import { formatDateTime, formatTime, toLocalDateTimeInput, schoolZoneLabel, type SchoolTimezone } from '#lib/utils/format.js';
	import LoginPortal from '#lib/components/domain/LoginPortal.svelte';
	import SubmissionFailuresBanner from '#lib/components/domain/SubmissionFailuresBanner.svelte';
	import Button from '#lib/components/ui/Button.svelte';
	import Icon, { type IconName } from '#lib/components/ui/Icon.svelte';
	import LinkButton from '#lib/components/ui/LinkButton.svelte';
	import Select, { type SelectOption } from '#lib/components/ui/Select.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';
	import StatusBadge from '#lib/components/ui/StatusBadge.svelte';

	let loading = $state(true);
	let zone = $state<SchoolTimezone>('Asia/Jakarta');
	let loadError = $state('');
	let now = $state(Date.now());
	let banner = $state<ReturnType<typeof SubmissionFailuresBanner>>();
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
				!s.blocking_reason && Date.parse(s.waktu_selesai) > now &&
				s.has_package !== false &&
				(s.kelas_ids?.length ?? 0) > 0
		);
		return eligible.sort((a, b) => {
			return Date.parse(a.waktu_mulai) - Date.parse(b.waktu_mulai);
		});
	});

	const activeHandoverSession = $derived(
		readySessions.find((s) => s.id === selectedSessionId) ?? readySessions[0] ?? null
	);

	const handoverSessionOptions = $derived<SelectOption<number>[]>(
		readySessions.map((s) => ({
			value: s.id,
			label: (s.exam_nama && s.nama && s.exam_nama.toLowerCase() !== s.nama.toLowerCase()
					? `${s.exam_nama} (${s.nama})`
					: s.exam_nama || s.nama || 'Gelombang') + ' · ' + formatDateTime(s.waktu_mulai, zone) + ' ' + schoolZoneLabel(zone)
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

	const activeCount = $derived(readySessions.filter((s) => Date.parse(s.waktu_mulai) <= now).length);
	const needsAttention = $derived(sessions.filter((s) => s.blocking_reason && !['selesai','dibatalkan'].includes(s.status)).length);
	const dataLinks = $derived<{ href: string; icon: IconName; label: string; count: number; step: string }[]>([
		{ href: '/admin/mapel', icon: 'book', label: 'Mata pelajaran', count: subjects.length, step: 'Tambahkan mata pelajaran' },
		{ href: '/admin/classes', icon: 'layers', label: 'Kelas', count: classes.length, step: 'Buat kelas dan pilih mata pelajaran' },
		{ href: '/admin/rooms', icon: 'building', label: 'Ruang ujian', count: rooms.length, step: 'Tambahkan ruang ujian' },
		{ href: '/admin/students', icon: 'users', label: 'Peserta', count: students.length, step: 'Daftarkan peserta atau impor dari CSV' },
		{ href: '/admin/soal-packages', icon: 'archive', label: 'Paket soal', count: packages.length, step: 'Unggah paket soal' },
		{ href: '/admin/exams', icon: 'file-text', label: 'Ujian dengan paket', count: linkedExams.length, step: 'Pilih paket untuk ujian' }
	]);
	const nextStep = $derived(dataLinks.find((link) => !link.count) ?? {
		href: '/admin/exam-sessions', step: needsAttention ? 'Periksa gelombang yang belum lengkap' : 'Jadwalkan gelombang dan pilih kelas'
	});
	const session = $derived(activeHandoverSession);
	const summaryLinks = [
		{ href: '/admin/results', label: 'Rekap nilai', icon: 'file-text' },
		{ href: '/admin/results/essays', label: 'Koreksi esai', icon: 'edit' },
		{ href: '/admin/results/analysis', label: 'Analisis butir soal', icon: 'bar-chart' }
	] as const;

	function timeRange(s: ExamSession) {
		const sameDay = toLocalDateTimeInput(s.waktu_mulai, zone).slice(0, 10) === toLocalDateTimeInput(s.waktu_selesai, zone).slice(0, 10);
		return formatDateTime(s.waktu_mulai, zone) + ' – ' + (sameDay ? formatTime(s.waktu_selesai, zone).slice(0, 5) : formatDateTime(s.waktu_selesai, zone)) + ' ' + schoolZoneLabel(zone);
	}

	onMount(() => {
		const timer = setInterval(() => (now = Date.now()), 15000);
		return () => clearInterval(timer);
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
		loadError = '';
		const requestToken = authState.token;
		try {
			const [stRes, clRes, rmRes, mpRes, pkgRes, exRes, sessRes, setRes, loadedZone] = await Promise.all([
				apiRequest<Student[]>('/students'),
				apiRequest<ClassRoom[]>('/classes'),
				apiRequest<ExamRoom[]>('/rooms'),
				apiRequest<Subject[]>('/mapel'),
				apiRequest<SoalPackage[]>('/admin/soal-packages'),
				apiRequest<Exam[]>('/admin/exams'),
				apiRequest<ExamSession[]>('/admin/exam-sessions'),
				apiRequest<ExamSettings>('/admin/settings'),
				loadSchoolTimezone()
			]);
			if (authState.token !== requestToken) return;
			now = Date.now();
			students = Array.isArray(stRes.data) ? stRes.data : [];
			classes = Array.isArray(clRes.data) ? clRes.data : [];
			rooms = Array.isArray(rmRes.data) ? rmRes.data : [];
			subjects = Array.isArray(mpRes.data) ? mpRes.data : [];
			packages = Array.isArray(pkgRes.data) ? pkgRes.data : [];
			exams = Array.isArray(exRes.data) ? exRes.data : [];
			sessions = Array.isArray(sessRes.data) ? sessRes.data : [];
			settings = setRes.data;
			zone = loadedZone;
			if (selectedSessionId === 0 && readySessions[0]) {
				selectedSessionId = readySessions[0].id;
			}
		} catch (err: unknown) {
			if (authState.token === requestToken) loadError = getErrorMessage(err, 'Dasbor belum dapat dimuat.');
		} finally {
			if (authState.token === requestToken) loading = false;
		}
	}

	async function copyHandoverToken(): Promise<void> {
		const tok = activeHandoverSession?.token;
		if (!tok) return;
		if (await copyText(tok)) {
			toastState.success('Token ujian disalin.');
		} else {
			toastState.error('Salin token secara manual.');
		}
	}
</script>

<svelte:head>
	<title>{isLoggedIn ? 'Dasbor Administrator' : 'Masuk Administrator'} | Aether CBT</title>
</svelte:head>

{#if !isLoggedIn}
	<LoginPortal initialRole="admin" />
{:else}
	<div class="flex flex-col gap-5">
		<div class="flex flex-wrap items-center justify-between gap-3">
			<h1 class="t-section">{settings?.exam_title || 'Dasbor ujian'}</h1>
			<Button variant="secondary" size="sm" onclick={() => { void loadDashboard(); void banner?.refresh(); }} disabled={loading}>
				<Icon name="refresh" size={16} /> Segarkan
			</Button>
		</div>
		{#if authState.role === 'admin'}
			<SubmissionFailuresBanner bind:this={banner} {zone} />
		{/if}
		{#if loading}
			<Spinner label="Memuat data ujian…" />
		{:else if loadError}
			<p role="alert" class="text-[var(--status-danger)]">{loadError}</p>
		{:else}
			{#if settings?.is_exam_active === false}
				<a class="attention" href="/admin/settings"><Icon name="lock" size={16} />Peserta baru belum diizinkan masuk. Buka pengaturan <Icon name="arrow-right" size={15} /></a>
			{/if}
			{#if needsAttention}
				<a class="attention" href="/admin/exam-sessions"><Icon name="alert" size={16} />{needsAttention} gelombang perlu diperiksa <Icon name="arrow-right" size={15} /></a>
			{/if}
			<div class="workspace">
				<section class="panel">
					<div class="flex flex-wrap items-center justify-between gap-3">
						<h2>Gelombang ujian</h2>
						<a class="jump" href="/admin/exam-sessions">Kelola jadwal <Icon name="arrow-right" size={15} /></a>
					</div>
					{#if session}
						<div class="t-sm mb-5 mt-1 flex flex-wrap gap-3 text-[var(--text-secondary)]">
							<span>{activeCount} dalam waktu ujian</span><span>·</span><span>{readySessions.length - activeCount} akan datang</span>
						</div>
						{#if readySessions.length > 1}
							<Select ariaLabel="Pilih gelombang" options={handoverSessionOptions}
								value={session.id} onchange={(id) => (selectedSessionId = id)} />
						{/if}
						<div class="mt-5 flex flex-wrap items-center gap-2">
							<h3 class="text-xl font-semibold">{session.exam_nama || session.nama}</h3>
							<StatusBadge tone={session.status === 'aktif' ? 'success' : 'accent'}>
								{session.status === 'aktif' ? 'Aktif' : 'Terjadwal'}
							</StatusBadge>
						</div>
						{#if session.nama && session.nama !== session.exam_nama}
							<p class="t-sm mt-1 text-[var(--text-secondary)]">{session.nama}</p>
						{/if}
						<p class="t-sm tabular mt-2 flex items-center gap-2 text-[var(--text-secondary)]"><Icon name="clock" size={15} />{timeRange(session)}</p>
						<div class="token">
							<div>
								<span class="t-sm font-medium">Token ujian</span>
								<strong class="tabular mb-3 block">{session.token}</strong>
								<Button variant="secondary" size="sm" onclick={copyHandoverToken}>
									<Icon name="copy" size={15} /> Salin token
								</Button>
							</div>
							{#key session.token}
								<img src={studentLoginQrUrl(session.token)} alt="Kode QR token ujian" class="size-32 rounded-lg bg-white p-1" />
							{/key}
						</div>
						<p class="t-sm font-semibold">Kelas peserta</p>
						<p class="t-sm mt-1 text-[var(--text-secondary)]">{session.kelas_names?.join(', ') || 'Nama kelas belum tersedia'}</p>
						<div class="mt-5 flex items-center justify-between border-b border-[var(--border-default)] pb-2">
							<h3 class="t-sm font-semibold">Ruang ({handoverRooms.length})</h3>
							<a class="jump t-sm" href="/admin/staffing">Jadwal pengawas <Icon name="arrow-right" size={15} /></a>
						</div>
						<ul class="max-h-48 divide-y divide-[var(--border-default)] overflow-y-auto">
							{#each handoverRooms as room (room.id)}
								<li class="t-sm py-2 [overflow-wrap:anywhere]">{room.nama_ruang}</li>
							{:else}
								<li class="t-sm mt-3"><a class="jump" href="/admin/students">Tentukan ruang peserta <Icon name="arrow-right" size={15} /></a></li>
							{/each}
						</ul>
					{:else}
						<div class="next-step">
							<Icon name="calendar" size={30} />
							<p class="t-sm mt-5">Belum ada gelombang aktif atau mendatang yang siap.</p>
							<h3 class="mb-5 mt-1 text-xl font-semibold">{nextStep.step}</h3>
							<LinkButton href={nextStep.href}>Lanjutkan <Icon name="arrow-right" size={16} /></LinkButton>
						</div>
					{/if}
				</section>
				<div class="grid content-start gap-5">
					<section class="panel">
						<h2 class="mb-3">Persiapan</h2>
						{#each dataLinks as item (item.href)}
							<a class="data-link" href={item.href}>
								<Icon name={item.icon} size={17} />{item.label}
								<strong class="ml-auto tabular text-[var(--text-primary)]">{item.count}</strong>
							</a>
						{/each}
					</section>
					<section class="panel">
						<h2 class="mb-3">Penilaian</h2>
						{#each summaryLinks as item (item.href)}
							<a class="data-link" href={item.href}>
								<Icon name={item.icon} size={17} />{item.label}
								<Icon name="arrow-right" size={16} class="ml-auto" />
							</a>
						{/each}
					</section>
				</div>
			</div>
		{/if}
	</div>
{/if}

<style>
	.workspace { display: grid; align-items: start; gap: 1.25rem; }
	@media (min-width: 52rem) {
		.workspace { grid-template-columns: minmax(0, 1.8fr) minmax(17rem, 1fr); }
	}
	.panel { min-width: 0; border: 1px solid var(--border-default); border-radius: .875rem; padding: clamp(1rem, 2vw, 1.65rem); background: var(--bg-surface); }
	h2 { font-size: 1.075rem; line-height: 1.3; font-weight: 650; letter-spacing: -.02em; }
	.jump, .data-link, .attention { display: flex; align-items: center; gap: .6rem; font-size: .875rem; font-weight: 550; }
	.jump { color: var(--accent); }
	.jump:hover { text-decoration: underline; }
	.data-link { min-height: 2.88rem; color: var(--text-secondary); border-top: 1px solid var(--border-default); }
	.data-link:hover { color: var(--accent); background: var(--accent-soft); }
	.attention { background: var(--status-warning-soft); color: var(--status-warning); padding: .8rem 1rem; border-radius: .5rem; }
	.token, .next-step { background: var(--accent-soft); color: var(--accent); border-radius: .625rem; margin: 1.3rem 0; padding: clamp(1rem, 2vw, 1.6rem); }
	.token { display: flex; align-items: center; flex-wrap: wrap; justify-content: space-between; gap: 1rem; }
	.token strong { font-size: clamp(1.55rem, 3vw, 2.4rem); letter-spacing: .12em; }
	.next-step { margin-bottom: 0; }
</style>
