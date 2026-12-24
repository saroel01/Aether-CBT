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
	import { subjectHue } from '#lib/utils/subject.js';
	import { copyText } from '#lib/utils/clipboard.js';
	import { getErrorMessage } from '#lib/utils/errors.js';
	import { loadSchoolTimezone } from '#lib/api/school.js';
	import { formatDateTime, formatTime, toLocalDateTimeInput, schoolZoneLabel, type SchoolTimezone } from '#lib/utils/format.js';
	import { foldSittings, type MakeupData } from '#lib/utils/makeup.js';
	import LoginPortal from '#lib/components/domain/LoginPortal.svelte';
	import SubmissionFailuresBanner from '#lib/components/domain/SubmissionFailuresBanner.svelte';
	import Button from '#lib/components/ui/Button.svelte';
	import Icon from '#lib/components/ui/Icon.svelte';
	import LinkButton from '#lib/components/ui/LinkButton.svelte';
	import Select, { type SelectOption } from '#lib/components/ui/Select.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';
	import SubjectMark from '#lib/components/ui/SubjectMark.svelte';
	import StatusBadge, { type StatusTone } from '#lib/components/ui/StatusBadge.svelte';

	let owing = $state(0);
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
				!s.blocking_reason && !s.guru_nama && Date.parse(s.waktu_selesai) > now &&
				s.has_package !== false &&
				(Boolean(s.susulan_id) || (s.kelas_ids?.length ?? 0) > 0)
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
					: s.exam_nama || s.nama || 'Ujian') + ', ' + formatDateTime(s.waktu_mulai, zone) + ' ' + schoolZoneLabel(zone)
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

	const DAY = 86_400_000;
	const dayKey = (time: number) => toLocalDateTimeInput(new Date(time).toISOString(), zone).slice(0, 10);
	const clock = (iso: string) => formatTime(iso, zone).slice(0, 5);
	const examName = (s: ExamSession) => s.exam_nama || s.nama || 'Ujian terjadwal';
	const isOpen = (s: ExamSession) => s.status !== 'draft' && s.status !== 'dibatalkan';

	const schedule = $derived(sessions.filter(isOpen).sort((a, b) => Date.parse(a.waktu_mulai) - Date.parse(b.waktu_mulai)));
	const today = $derived(schedule.filter((s) => dayKey(Date.parse(s.waktu_mulai)) === dayKey(now)));
	const nextExam = $derived(schedule.find((s) => Date.parse(s.waktu_mulai) > now));
	const week = $derived(Array.from({ length: 7 }, (_, index) => {
		const time = now + index * DAY;
		return {
			key: dayKey(time),
			weekday: new Intl.DateTimeFormat('id-ID', { weekday: 'short', timeZone: zone }).format(time),
			date: new Intl.DateTimeFormat('id-ID', { day: 'numeric', timeZone: zone }).format(time),
			exams: schedule.filter((s) => dayKey(Date.parse(s.waktu_mulai)) === dayKey(time))
		};
	}));

	// Same rule as student entry: the class must be listed, and the room too when rooms are chosen.
	function takers(s: ExamSession): Student[] {
		const classIds = new Set(s.kelas_ids ?? []);
		const roomIds = new Set(s.ruang_ids ?? []);
		if (s.susulan_id || s.pilihan) {
			const named = new Set(s.peserta_ids ?? []);
			return students.filter((st) => named.has(st.id));
		}
		return students.filter((st) => classIds.has(st.kelas_id) && (roomIds.size === 0 || roomIds.has(st.ruang_id)));
	}

	const roomCount = (s: ExamSession) => s.ruang_ids?.length || new Set(takers(s).map((st) => st.ruang_id).filter((id) => id > 0)).size;
	const todayStudents = $derived(new Set(today.flatMap((s) => takers(s).map((st) => st.id))).size);
	const todayRooms = $derived(new Set(today.flatMap((s) => s.ruang_ids?.length ? s.ruang_ids : takers(s).map((st) => st.ruang_id))
		.filter((id) => id > 0)).size);

	type Phase = 'running' | 'later' | 'done' | 'blocked';
	function phase(s: ExamSession): Phase {
		if (s.status === 'selesai' || Date.parse(s.waktu_selesai) <= now) return 'done';
		if (s.blocking_reason || s.has_package === false) return 'blocked';
		return Date.parse(s.waktu_mulai) <= now ? 'running' : 'later';
	}
	const phaseLabel: Record<Phase, string> = { running: 'Berlangsung', later: 'Nanti', done: 'Selesai', blocked: 'Belum siap' };
	const phaseTone: Record<Phase, StatusTone> = { running: 'success', later: 'accent', done: 'neutral', blocked: 'warning' };
	const running = $derived(today.filter((s) => phase(s) === 'running').length);
	const later = $derived(today.filter((s) => phase(s) === 'later').length);

	function elapsed(s: ExamSession): number {
		const start = Date.parse(s.waktu_mulai);
		return Math.min(100, Math.max(0, ((now - start) / (Date.parse(s.waktu_selesai) - start)) * 100));
	}

	const blocked = $derived(sessions.filter((s) => s.blocking_reason && !['selesai', 'dibatalkan'].includes(s.status)).length);
	const withoutPackage = $derived(exams.length - linkedExams.length);
	const withoutRoom = $derived(students.filter((st) => !st.ruang_id).length);

	interface Check { href: string; done: boolean; label: string }
	const checks = $derived<Check[]>([
		{ href: '/admin/mapel', done: subjects.length > 0, label: subjects.length ? `${subjects.length} mata pelajaran` : 'Belum ada mata pelajaran' },
		{ href: '/admin/classes', done: classes.length > 0, label: classes.length ? `${classes.length} kelas` : 'Belum ada kelas' },
		{ href: '/admin/students', done: students.length > 0 && !withoutRoom, label: !students.length ? 'Belum ada siswa' : withoutRoom ? `${withoutRoom} siswa belum punya ruang` : `${students.length} siswa sudah punya ruang` },
		{ href: '/admin/exams', done: exams.length > 0 && !withoutPackage, label: !exams.length ? 'Belum ada ujian' : withoutPackage ? `${withoutPackage} ujian belum punya soal` : `${exams.length} ujian sudah punya soal` },
		{ href: '/admin/exam-sessions', done: schedule.length > 0 && !blocked, label: !sessions.length ? 'Belum ada jadwal ujian' : blocked ? `${blocked} jadwal ujian belum siap` : 'Semua jadwal ujian siap' },
		...(owing ? [{ href: '/admin/makeup', done: false, label: `${owing} siswa perlu ujian susulan` }] : []),
		{ href: '/admin/settings', done: settings?.is_exam_active !== false, label: settings?.is_exam_active === false ? 'Siswa belum diizinkan masuk' : 'Siswa diizinkan masuk' }
	]);
	const undone = $derived(checks.filter((check) => !check.done).length);
	const orderedChecks = $derived([...checks].sort((a, b) => Number(a.done) - Number(b.done)));
	const session = $derived(activeHandoverSession);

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
			const [stRes, clRes, rmRes, mpRes, pkgRes, exRes, sessRes, setRes, loadedZone, makeupRes] = await Promise.all([
				apiRequest<Student[]>('/students'),
				apiRequest<ClassRoom[]>('/classes'),
				apiRequest<ExamRoom[]>('/rooms'),
				apiRequest<Subject[]>('/mapel'),
				apiRequest<SoalPackage[]>('/admin/soal-packages'),
				apiRequest<Exam[]>('/admin/exams'),
				apiRequest<ExamSession[]>('/admin/exam-sessions'),
				apiRequest<ExamSettings>('/admin/settings'),
				loadSchoolTimezone(),
				apiRequest<MakeupData>('/admin/makeup')
			]);
			if (authState.token !== requestToken) return;
			owing = new Set(makeupRes.data.missing.flatMap((exam) => exam.students.map((st) => st.id))).size;
			now = Date.now();
			students = Array.isArray(stRes.data) ? stRes.data : [];
			classes = Array.isArray(clRes.data) ? clRes.data : [];
			rooms = Array.isArray(rmRes.data) ? rmRes.data : [];
			subjects = Array.isArray(mpRes.data) ? mpRes.data : [];
			packages = Array.isArray(pkgRes.data) ? pkgRes.data : [];
			exams = Array.isArray(exRes.data) ? exRes.data : [];
			sessions = Array.isArray(sessRes.data) ? foldSittings(sessRes.data) : [];
			settings = setRes.data;
			zone = loadedZone;
			if (selectedSessionId === 0 && readySessions[0]) {
				selectedSessionId = readySessions[0].id;
			}
		} catch (err: unknown) {
			if (authState.token === requestToken) loadError = getErrorMessage(err, 'Beranda belum dapat dimuat.');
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
	<title>{isLoggedIn ? 'Beranda' : 'Masuk sebagai admin'} | Aether CBT</title>
</svelte:head>

{#if !isLoggedIn}
	<LoginPortal initialRole="admin" />
{:else}
	<div class="flex flex-col gap-6">
		<div class="flex flex-wrap items-center justify-between gap-3">
			<h1 class="t-section min-w-0">{settings?.exam_title || 'Beranda'}</h1>
			<div class="flex gap-2">
				<Button variant="secondary" onclick={() => { void loadDashboard(); void banner?.refresh(); }} disabled={loading}>
					<Icon name="refresh" size={16} /> Muat ulang
				</Button>
				<LinkButton href="/admin/exam-sessions"><Icon name="calendar" size={16} /> Atur jadwal</LinkButton>
			</div>
		</div>
		{#if authState.role === 'admin'}
			<SubmissionFailuresBanner bind:this={banner} {zone} />
		{/if}
		{#if loading}
			<Spinner label="Memuat data ujian…" />
		{:else if loadError}
			<p role="alert" class="card p-5 text-[var(--status-danger)]">{loadError}</p>
		{:else}
			<dl class="stats">
				<div class="card stat">
					<dt><Icon name="calendar" size={17} /> Ujian hari ini</dt>
					<dd>{today.length}</dd>
					<p>{today.length ? `${running} berlangsung, ${later} nanti` : 'Tidak ada jadwal'}</p>
				</div>
				<div class="card stat">
					<dt><Icon name="users" size={17} /> Siswa hari ini</dt>
					<dd>{todayStudents}</dd>
					<p>dari {students.length} siswa</p>
				</div>
				<div class="card stat">
					<dt><Icon name="building" size={17} /> Ruang dipakai</dt>
					<dd>{todayRooms}</dd>
					<p>dari {rooms.length} ruang</p>
				</div>
				<div class="card stat" class:warn={undone > 0}>
					<dt><Icon name={undone ? 'alert' : 'check'} size={17} /> Perlu disiapkan</dt>
					<dd>{undone}</dd>
					<p>{undone ? 'belum lengkap' : 'semua sudah siap'}</p>
				</div>
			</dl>

			<div class="workspace">
				<div class="grid min-w-0 grid-cols-[minmax(0,1fr)] content-start gap-5">
					<section class="card" aria-labelledby="today">
						<header class="head">
							<h2 id="today" class="card-title">Jadwal hari ini</h2>
							<a class="jump" href="/admin/exam-sessions">Semua jadwal <Icon name="arrow-right" size={15} /></a>
						</header>
						{#if today.length}
							<ul>
								{#each today as s (s.id)}
									{@const state = phase(s)}
									{@const room = roomCount(s)}
									<li class="exam">
										<p class="time tabular">{clock(s.waktu_mulai)}<span>{clock(s.waktu_selesai)}</span></p>
										<div class="flex min-w-0 items-center gap-3">
											<SubjectMark name={s.mapel_nama || examName(s)} />
											<div class="min-w-0">
												<h3>{examName(s)}</h3>
												<p class="meta">{s.susulan_id ? `${takers(s).length} siswa` : s.kelas_names?.join(', ') || 'Kelas belum dipilih'}</p>
											</div>
										</div>
										<p class="meta count tabular">{room} ruang, {takers(s).length} siswa</p>
										<div class="state">
											<StatusBadge tone={phaseTone[state]}>{phaseLabel[state]}</StatusBadge>
										</div>
										{#if state === 'running'}
											<div class="track" aria-hidden="true"><span style:transform="scaleX({elapsed(s) / 100})"></span></div>
										{/if}
									</li>
								{/each}
							</ul>
						{:else}
							<div class="px-5 py-10 text-center">
								<p class="t-body font-medium">Tidak ada ujian hari ini</p>
								{#if nextExam}
									<p class="t-sm mt-1 text-[var(--text-muted)]">Berikutnya {examName(nextExam)}, {formatDateTime(nextExam.waktu_mulai, zone)} {schoolZoneLabel(zone)}.</p>
								{/if}
							</div>
						{/if}
					</section>

					<section class="card" aria-labelledby="week">
						<header class="head"><h2 id="week" class="card-title">Tujuh hari ke depan</h2></header>
						<ol class="week">
							{#each week as day, index (day.key)}
								<li class:now={index === 0} class:empty={!day.exams.length}>
									<p class="day">{day.weekday}<strong class="tabular">{day.date}</strong></p>
									<div class="slots">
										{#each day.exams.slice(0, 4) as s (s.id)}
											<p class="slot subject-tint" style:--hue={subjectHue(s.mapel_nama || examName(s))} title={examName(s)}><span class="tabular">{clock(s.waktu_mulai)}</span>{s.mapel_nama || examName(s)}</p>
										{:else}
											<p class="t-dense text-[var(--text-muted)]">Tidak ada ujian</p>
										{/each}
										{#if day.exams.length > 4}<p class="t-dense text-[var(--text-muted)]">{day.exams.length - 4} ujian lagi</p>{/if}
									</div>
								</li>
							{/each}
						</ol>
					</section>
				</div>

				<div class="grid min-w-0 grid-cols-[minmax(0,1fr)] content-start gap-5">
					{#if session}
						<section class="token" aria-labelledby="token">
							<div class="flex items-start justify-between gap-4">
								<div class="min-w-0">
									<h2 id="token" class="label">Token ujian</h2>
									<strong class="tabular">{session.token}</strong>
								</div>
								{#key session.token}
									<img src={studentLoginQrUrl(session.token)} alt="Kode QR token ujian" />
								{/key}
							</div>
							<h3>{examName(session)}</h3>
							<p class="label tabular">{timeRange(session)}</p>
							<p class="label">{handoverRooms.map((room) => room.nama_ruang).join(', ') || 'Ruang siswa belum ditentukan'}</p>
							<div class="mt-4 flex flex-wrap items-center gap-2">
								<button type="button" class="pressable ui-transition copy" onclick={copyHandoverToken}><Icon name="copy" size={15} /> Salin token</button>
							</div>
						</section>
						{#if readySessions.length > 1}
							<Select ariaLabel="Pilih ujian untuk menampilkan token" options={handoverSessionOptions}
								value={session.id} onchange={(id) => (selectedSessionId = id)} />
						{/if}
					{/if}
					<section class="card" aria-labelledby="ready">
						<header class="head">
							<h2 id="ready" class="card-title">Kesiapan</h2>
							<span class="t-sm tabular text-[var(--text-muted)]">{checks.length - undone} dari {checks.length}</span>
						</header>
						<div class="segments" aria-hidden="true">
							{#each orderedChecks.toReversed() as check (check.href)}<span class:done={check.done}></span>{/each}
						</div>
						<ul class="pb-2">
							{#each orderedChecks as check (check.href)}
								<li><a class="check" href={check.href}>
									<span class="mark" class:done={check.done}><Icon name={check.done ? 'check' : 'alert'} size={13} /></span>
									<span class="min-w-0 flex-1 {check.done ? '' : 'font-medium text-[var(--text-primary)]'}">{check.label}</span>
									<Icon name="arrow-right" size={15} class="opacity-50" />
								</a></li>
							{/each}
						</ul>
					</section>
				</div>
			</div>
		{/if}
	</div>
{/if}

<style>
	.stats { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: .75rem; }
	.stat { padding: 1rem 1.125rem; }
	.stat dt { display: flex; align-items: center; gap: .5rem; font-size: var(--text-sm); font-weight: 500; color: var(--text-secondary); }
	.stat dt :global(svg) { color: var(--accent-vivid); }
	.stat dd { margin-top: .625rem; font-size: 1.875rem; line-height: 1.1; font-weight: 600; letter-spacing: -.03em; }
	.stat p { margin-top: .25rem; font-size: var(--text-sm); color: var(--text-muted); }
	.stat.warn dt :global(svg) { color: var(--status-warning-vivid); }
	.stat.warn dd { color: var(--status-warning); }

	.workspace { display: grid; align-items: start; gap: 1.25rem; }
	.head { display: flex; align-items: center; justify-content: space-between; gap: .75rem; min-height: 3.25rem; padding: .5rem 1.25rem; }
	.jump { display: inline-flex; align-items: center; gap: .375rem; min-height: 2.25rem; font-size: var(--text-sm); font-weight: 500; color: var(--accent); }
	.jump:hover { text-decoration: underline; }

	.exam { position: relative; display: grid; grid-template-columns: 3.5rem minmax(0, 1fr) auto; align-items: center; gap: .5rem 1rem; padding: .875rem 1.25rem; border-top: 1px solid var(--border-default); }
	.exam h3 { font-size: var(--text-body); font-weight: 600; line-height: 1.35; }
	.time { font-weight: 600; line-height: 1.35; }
	.time span { display: block; font-size: var(--text-sm); font-weight: 400; color: var(--text-muted); }
	.meta { font-size: var(--text-sm); color: var(--text-muted); }
	.exam > :nth-child(2) { grid-column: 2 / -1; }
	.count { grid-column: 2; grid-row: 2; }
	.state { grid-column: 3; grid-row: 2; }
	.track { grid-column: 2 / -1; height: .25rem; margin-top: .5rem; border-radius: 9px; overflow: hidden; background: var(--bg-subtle); }
	.track span { display: block; height: 100%; border-radius: inherit; background: var(--status-success-vivid); transform-origin: left; }

	.week { display: grid; border-top: 1px solid var(--border-default); }
	.week li { display: grid; grid-template-columns: 4.5rem minmax(0, 1fr); gap: .75rem; padding: .625rem 1.25rem; }
	.week li + li { border-top: 1px solid var(--border-default); }
	.day { font-size: var(--text-sm); color: var(--text-muted); }
	.day strong { margin-left: .375rem; font-weight: 600; color: var(--text-primary); }
	.now .day, .now .day strong { color: var(--accent); }
	.slots { display: grid; align-content: start; gap: .375rem; min-width: 0; }
	.slot { overflow: hidden; border-radius: .4rem; padding: .3rem .5rem; font-size: var(--text-dense); font-weight: 500; line-height: 1.35; }
	.slot span { margin-right: .375rem; font-weight: 400; }

	.token { min-width: 0; border-radius: .875rem; padding: 1.25rem; color: var(--night-text); background: radial-gradient(130% 120% at 0% 0%, #2B4585 0%, transparent 62%), var(--night); box-shadow: var(--shadow-card); }
	.token strong { display: block; margin-top: .25rem; font-size: 1.875rem; line-height: 1.15; letter-spacing: .1em; }
	.token h3 { margin-top: .75rem; color: #fff; font-weight: 600; }
	.token .label { font-size: var(--text-sm); color: #BECAE6; }
	.token img { width: 5.5rem; height: 5.5rem; flex-shrink: 0; border-radius: .5rem; padding: .3rem; background: #fff; }
	.copy { display: inline-flex; align-items: center; gap: .5rem; min-height: 2.25rem; padding-inline: .875rem; border-radius: .5rem; font-size: var(--text-sm); font-weight: 500; background: rgb(255 255 255 / 13%); }
	.copy:hover { background: rgb(255 255 255 / 20%); }
	.copy:focus-visible { outline-color: #9DB8F5; }

	.segments { display: flex; gap: .25rem; padding: 0 1.25rem .75rem; }
	.segments span { flex: 1; height: .375rem; border-radius: 9px; background: var(--status-warning-vivid); }
	.segments .done { background: var(--status-success-vivid); }
	.check { display: flex; align-items: center; gap: .75rem; min-height: 2.5rem; padding: .25rem 1.25rem; font-size: var(--text-sm); color: var(--text-secondary); }
	.check:hover { background: var(--bg-subtle); }
	.check:focus-visible { outline-offset: -2px; }
	.mark { display: grid; place-items: center; width: 1.375rem; height: 1.375rem; border-radius: 50%; background: var(--status-warning-soft); color: var(--status-warning); }
	.mark.done { background: var(--status-success-soft); color: var(--status-success); }

	@media (pointer: coarse) { .check, .copy, .jump { min-height: 2.75rem; } }
	@media (min-width: 48rem) {
		.stats { grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 1rem; }
		.exam { grid-template-columns: 3.5rem minmax(0, 1fr) 9rem 7rem; }
		.exam > :nth-child(2) { grid-column: 2; }
		.count { grid-column: 3; grid-row: 1; }
		.state { grid-column: 4; grid-row: 1; justify-self: end; }
		.week { grid-template-columns: repeat(7, minmax(0, 1fr)); }
		.week li { display: block; min-height: 9rem; padding: .75rem .625rem; }
		.week li + li { border-top: 0; border-left: 1px solid var(--border-default); }
		.day { margin-bottom: .625rem; }
		.day strong { display: block; margin: 0; font-size: 1.125rem; letter-spacing: -.02em; }
		.slot span { display: block; }
		.now { background: color-mix(in srgb, var(--accent-soft) 45%, transparent); }
	}
	@media (min-width: 76rem) {
		.workspace { grid-template-columns: minmax(0, 1fr) 21rem; }
	}
</style>
