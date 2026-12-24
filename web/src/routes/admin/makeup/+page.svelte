<script lang="ts">
	import { onMount } from 'svelte';
	import { apiRequest } from '#lib/api/client.js';
	import { loadSchoolTimezone } from '#lib/api/school.js';
	import { toastState } from '#lib/stores/toast.svelte.js';
	import type { ExamRoom } from '#lib/types/api.js';
	import { copyText } from '#lib/utils/clipboard.js';
	import { getErrorMessage } from '#lib/utils/errors.js';
	import { formatTime, localInputToRFC3339, schoolZoneLabel, toLocalDateTimeInput, type SchoolTimezone } from '#lib/utils/format.js';
	import { subjectCounts, type MakeupData, type MakeupPlan, type MakeupSitting } from '#lib/utils/makeup.js';
	import LoadIssue from '#lib/components/admin/LoadIssue.svelte';
	import Button from '#lib/components/ui/Button.svelte';
	import ConfirmDialog from '#lib/components/ui/ConfirmDialog.svelte';
	import EmptyState from '#lib/components/ui/EmptyState.svelte';
	import Icon from '#lib/components/ui/Icon.svelte';
	import Input from '#lib/components/ui/Input.svelte';
	import LinkButton from '#lib/components/ui/LinkButton.svelte';
	import Modal from '#lib/components/ui/Modal.svelte';
	import PageHead from '#lib/components/ui/PageHead.svelte';
	import RowMenu, { type RowAction } from '#lib/components/ui/RowMenu.svelte';
	import Select from '#lib/components/ui/Select.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';
	import StatusBadge from '#lib/components/ui/StatusBadge.svelte';
	import SubjectMark from '#lib/components/ui/SubjectMark.svelte';

	let loading = $state(true);
	let loadError = $state('');
	let zone = $state<SchoolTimezone>('Asia/Jakarta');
	let data = $state<MakeupData>({ missing: [], sittings: [] });
	let rooms = $state<ExamRoom[]>([]);
	let now = $state(Date.now());

	const owed = $derived(data.missing.filter((exam) => exam.students.length > 0));
	const waiting = $derived(data.missing.reduce((sum, exam) => sum + exam.waiting, 0));
	const people = $derived(new Set(owed.flatMap((exam) => exam.students.map((student) => student.id))).size);

	const order = new Intl.Collator('id-ID', { numeric: true });
	const day = $derived(new Intl.DateTimeFormat('id-ID', { weekday: 'long', day: 'numeric', month: 'long', timeZone: zone }));
	const clock = (iso: string) => formatTime(iso, zone).slice(0, 5);
	const over = (sitting: MakeupSitting) => Date.parse(sitting.end) <= now;
	const sittings = $derived([...data.sittings].sort((a, b) => Number(over(a)) - Number(over(b)) || Date.parse(a.start) - Date.parse(b.start)));

	let open = $state(false);
	let start = $state('');
	let rest = $state(15);
	let examIds = $state<number[]>([]);
	let roomIds = $state<number[]>([]);
	let plan = $state<MakeupPlan | null>(null);
	let planError = $state('');
	let planning = $state(false);
	let saving = $state(false);
	let request = 0;
	let timer: ReturnType<typeof setTimeout> | undefined;

	const rests = [0, 10, 15, 30, 45, 60].map((value) => ({ value, label: value ? `${value} menit` : 'Tanpa jeda' }));

	let cancelling = $state<MakeupSitting | null>(null);
	let busy = $state(false);

	async function load(): Promise<void> {
		loadError = '';
		try {
			const [makeup, roomList, loadedZone] = await Promise.all([
				apiRequest<MakeupData>('/admin/makeup'),
				apiRequest<ExamRoom[]>('/rooms'),
				loadSchoolTimezone()
			]);
			data = makeup.data;
			rooms = [...(roomList.data ?? [])].sort((a, b) => order.compare(a.nama_ruang, b.nama_ruang));
			zone = loadedZone;
			now = Date.now();
		} catch (err: unknown) {
			loadError = getErrorMessage(err, 'Data ujian susulan belum dapat dimuat.');
		} finally {
			loading = false;
		}
	}

	const body = () => ({
		start: localInputToRFC3339(start, zone),
		break_minutes: rest,
		room_ids: roomIds,
		exam_ids: examIds
	});

	function openPlanner(): void {
		const tomorrow = toLocalDateTimeInput(new Date(Date.now() + 86_400_000).toISOString(), zone).slice(0, 10);
		start = `${tomorrow}T07:30`;
		examIds = owed.map((exam) => exam.exam_id);
		roomIds = [];
		plan = null;
		planError = '';
		open = true;
	}

	/** The timetable follows every choice, so what is confirmed is what was shown. */
	function replan(delay = 300): void {
		clearTimeout(timer);
		const current = ++request;
		plan = null;
		planError = '';
		planning = Boolean(start && examIds.length && roomIds.length);
		if (!planning) return;
		timer = setTimeout(async () => {
			try {
				const result = await apiRequest<MakeupPlan>('/admin/makeup/plan', { method: 'POST', body: body() });
				if (current === request) plan = result.data;
			} catch (err: unknown) {
				if (current === request) planError = getErrorMessage(err, 'Pembagian jadwal belum dapat dibuat.');
			} finally {
				if (current === request) planning = false;
			}
		}, delay);
	}

	function closePlanner(): void {
		request++;
		clearTimeout(timer);
		open = false;
	}

	function toggle(list: number[], id: number): number[] {
		return list.includes(id) ? list.filter((item) => item !== id) : [...list, id];
	}

	async function create(): Promise<void> {
		if (!plan || saving) return;
		saving = true;
		try {
			await apiRequest('/admin/makeup', { method: 'POST', body: { ...body(), digest: plan.digest } });
			toastState.success('Jadwal susulan dibuat. Siswa sudah terhubung ke ujiannya.');
			closePlanner();
			await load();
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Jadwal susulan belum dibuat.'));
			await load();
			examIds = examIds.filter((id) => owed.some((exam) => exam.exam_id === id));
			replan(0);
		} finally {
			saving = false;
		}
	}

	async function changeToken(sitting: MakeupSitting): Promise<void> {
		try {
			await apiRequest(`/admin/exam-sessions/${sitting.id}/rotate-token`, { method: 'POST', body: {} });
			toastState.success('Token diganti.');
			await load();
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Token belum diganti.'));
		}
	}

	async function cancel(): Promise<void> {
		if (!cancelling || busy) return;
		busy = true;
		try {
			await apiRequest(`/admin/makeup/${cancelling.id}`, { method: 'DELETE' });
			toastState.success('Jadwal susulan dibatalkan.');
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Jadwal susulan belum dibatalkan.'));
		} finally {
			cancelling = null;
			busy = false;
			await load();
		}
	}

	function actions(sitting: MakeupSitting): RowAction[] {
		if (over(sitting)) return [];
		return [
			{ label: 'Ganti token', icon: 'ticket', onselect: () => void changeToken(sitting) },
			...(sitting.cancelable ? [{ label: 'Batalkan', icon: 'ban' as const, danger: true, onselect: () => (cancelling = sitting) }] : [])
		];
	}

	onMount(() => {
		void load();
		const tick = setInterval(() => (now = Date.now()), 30_000);
		return () => { clearInterval(tick); clearTimeout(timer); };
	});
</script>

<svelte:head>
	<title>Ujian susulan | Aether CBT</title>
</svelte:head>

<div class="flex flex-col gap-6">
	<PageHead title="Ujian susulan">
		<Button disabled={loading || Boolean(loadError) || owed.length === 0} onclick={openPlanner}>
			<Icon name="calendar-next" size={16} /> Jadwalkan susulan
		</Button>
	</PageHead>

	{#if loading}
		<section class="card"><Spinner label="Memuat ujian susulan…" /></section>
	{:else if loadError}
		<section class="card"><LoadIssue message={loadError} retry={load} /></section>
	{:else}
		{#if sittings.length}
			<section class="card overflow-hidden" aria-labelledby="sittings-title">
				<h2 id="sittings-title" class="card-title head">Jadwal susulan</h2>
				<ul>
					{#each sittings as sitting (sitting.id)}
						{@const menu = actions(sitting)}
						{@const done = sitting.students.filter((student) => student.done).length}
						<li class="item">
							<details>
								<summary class="line sitting">
									<span class="when"><strong>{day.format(new Date(sitting.start))}</strong><span class="t-sm tabular block text-[var(--text-muted)]">{clock(sitting.start)}–{clock(sitting.end)} {schoolZoneLabel(zone)}</span></span>
									<span class="subjects">
										{#each subjectCounts(sitting.students) as item (item.subject)}
											<span class="subject"><SubjectMark name={item.subject} /><span><span class="block font-medium">{item.subject}</span><span class="t-sm block text-[var(--text-muted)]">{item.count} siswa</span></span></span>
										{/each}
									</span>
									<span class="status">
										{#if over(sitting)}
											<StatusBadge tone={done === sitting.students.length ? 'success' : 'neutral'}>{done} dari {sitting.students.length} selesai</StatusBadge>
										{:else if sitting.staffed < sitting.rooms}
											<StatusBadge tone="warning">Pengawas belum lengkap</StatusBadge>
										{:else}
											<StatusBadge tone="accent">Siap</StatusBadge>
										{/if}
									</span>
									<Icon name="chevron-down" size={16} class="chevron" />
								</summary>
								<ul class="people">
									{#each sitting.students as student (student.subject + student.number)}
										<li><span class="min-w-0"><span class="block font-medium">{student.name}</span><span class="t-sm block text-[var(--text-muted)]">{student.number}, {student.class_name}</span></span><span class="t-sm text-[var(--text-secondary)]">{student.subject}</span><span class="t-sm text-[var(--text-secondary)]">{student.room_name}</span></li>
									{/each}
								</ul>
							</details>
							{#if !over(sitting)}
								<div class="tools">
									<button type="button" class="copy pressable ui-transition tabular" aria-label="Salin token {sitting.token}"
										onclick={async () => { if (await copyText(sitting.token)) toastState.success('Token ujian disalin.'); }}>
										{sitting.token}<Icon name="copy" size={14} />
									</button>
									{#if sitting.staffed < sitting.rooms}<LinkButton variant="secondary" size="sm" href="/admin/staffing">Atur pengawas</LinkButton>{/if}
									<RowMenu label={sitting.name} actions={menu} />
								</div>
							{/if}
						</li>
					{/each}
				</ul>
			</section>
		{/if}

		<section class="card overflow-hidden" aria-labelledby="owed-title">
			{#if owed.length === 0}
				<h2 id="owed-title" class="sr-only">Perlu disusulkan</h2>
				{#if sittings.some((sitting) => !over(sitting))}
					<p class="px-5 py-4 text-[var(--text-secondary)]">Semua siswa yang perlu susulan sudah dijadwalkan.</p>
				{:else}
					<EmptyState icon="check" title="Tidak ada siswa yang perlu disusulkan" />
				{/if}
			{:else}
				<div class="head flex flex-wrap items-baseline justify-between gap-x-4">
					<h2 id="owed-title" class="card-title">Perlu disusulkan</h2>
					<p class="t-sm text-[var(--text-muted)]">{people} siswa, {owed.length} ujian</p>
				</div>
				<ul>
					{#each owed as exam (exam.exam_id)}
						{@const lost = exam.students.filter((student) => student.reason === 'nilai_belum_masuk').length}
						<li class="item">
							<details>
								<summary class="line">
									<SubjectMark name={exam.subject} />
									<span class="min-w-0 flex-1"><strong>{exam.exam_name}</strong><span class="t-sm block text-[var(--text-muted)]">{day.format(new Date(exam.held_at))}</span></span>
									<span class="text-right"><span class="tabular block font-medium">{exam.students.length} siswa</span>{#if lost}<span class="t-sm block text-[var(--status-warning)]">{lost} nilai belum masuk</span>{/if}</span>
									<Icon name="chevron-down" size={16} class="chevron" />
								</summary>
								<ul class="people">
									{#each exam.students as student (student.id)}
										<li><span class="min-w-0"><span class="block font-medium">{student.name}</span><span class="t-sm block text-[var(--text-muted)]">{student.number}, {student.class_name}</span></span><span class="reason">{#if student.reason === 'belum_ikut'}<StatusBadge>Belum ikut</StatusBadge>{:else}<StatusBadge tone="warning">Nilai belum masuk</StatusBadge>{/if}</span></li>
									{/each}
								</ul>
							</details>
						</li>
					{/each}
				</ul>
			{/if}
			{#if waiting}
				<p class="t-sm border-t border-[var(--border-default)] px-5 py-3 text-[var(--text-muted)]">{waiting} jawaban masih diproses atau menunggu keputusan pengawas, jadi belum masuk daftar ini.</p>
			{/if}
		</section>
	{/if}
</div>

<Modal {open} title="Jadwalkan susulan" size="lg" closeOnBackdrop={!saving} onclose={closePlanner}>
	<div class="planner">
		<div class="grid gap-4 sm:grid-cols-[minmax(0,1fr)_12rem]">
			<Input label="Mulai ({schoolZoneLabel(zone)})" type="datetime-local" bind:value={start} oninput={() => replan()} />
			<Select label="Jeda antar jam" options={rests} bind:value={rest} onchange={() => replan()} />
		</div>
		<fieldset>
			<legend>Ujian</legend>
			<div class="choices">
				{#each owed as exam (exam.exam_id)}
					<label class="choice"><input type="checkbox" checked={examIds.includes(exam.exam_id)} onchange={() => { examIds = toggle(examIds, exam.exam_id); replan(); }} />
						<span class="min-w-0 flex-1">{exam.exam_name}</span><span class="t-sm tabular text-[var(--text-muted)]">{exam.students.length} siswa</span></label>
				{/each}
			</div>
		</fieldset>
		<fieldset>
			<legend>Ruang</legend>
			<div class="choices rooms">
				{#each rooms as room (room.id)}
					<label class="choice"><input type="checkbox" checked={roomIds.includes(room.id)} onchange={() => { roomIds = toggle(roomIds, room.id); replan(); }} />
						<span class="min-w-0 flex-1">{room.nama_ruang}</span></label>
				{/each}
			</div>
		</fieldset>
		<div class="result" aria-live="polite">
			{#if planning}
				<p class="t-sm text-[var(--text-muted)]">Menyusun jadwal…</p>
			{:else if planError}
				<p class="t-sm font-medium text-[var(--status-danger)]">{planError}</p>
			{:else if plan}
				<ol>
					{#each plan.rounds as round (round.start)}
						<li>
							<p class="tabular font-semibold">{clock(round.start)}–{clock(round.end)}</p>
							<div class="min-w-0">
								<p>{round.exams.map((exam) => `${exam.exam_name} (${exam.count})`).join(', ')}</p>
								<p class="t-sm text-[var(--text-muted)]">{round.rooms.map((room) => `${room.name}: ${room.count} siswa`).join(', ')}</p>
							</div>
						</li>
					{/each}
				</ol>
			{:else}
				<p class="t-sm text-[var(--text-muted)]">{examIds.length ? 'Pilih ruang untuk melihat pembagian jadwal.' : 'Pilih minimal satu ujian.'}</p>
			{/if}
		</div>
	</div>
	{#snippet footer()}
		<Button variant="secondary" disabled={saving} onclick={closePlanner}>Batal</Button>
		<Button disabled={!plan} loading={saving} onclick={() => void create()}>Buat jadwal</Button>
	{/snippet}
</Modal>

<ConfirmDialog open={cancelling !== null} title="Batalkan jadwal susulan?"
	message="Siswa di jadwal ini kembali ke daftar yang perlu disusulkan."
	confirmLabel="Batalkan jadwal" loading={busy} onconfirm={cancel} oncancel={() => (cancelling = null)} />

<style>
	.head { padding: 1rem 1.25rem; }
	.item { position: relative; border-top: 1px solid var(--border-default); }
	.line { display: flex; align-items: center; gap: .875rem; padding: .875rem 1.25rem; cursor: pointer; list-style: none; }
	.line::-webkit-details-marker { display: none; }
	.line:hover { background: var(--bg-canvas); }
	.line:focus-visible { outline-offset: -2px; }
	.line strong { display: block; font-weight: 600; overflow-wrap: anywhere; }
	.line :global(.chevron) { flex-shrink: 0; color: var(--text-muted); }
	details[open] .line :global(.chevron) { transform: rotate(180deg); }
	.sitting { flex-wrap: wrap; }
	.when { flex: 1 1 100%; }
	.subjects { display: flex; flex: 1 1 16rem; flex-wrap: wrap; gap: .5rem 1.25rem; }
	.sitting :global(.chevron) { margin-left: auto; }
	.subject { display: flex; align-items: center; gap: .625rem; }
	.tools { display: flex; flex-wrap: wrap; align-items: center; gap: .5rem; padding: 0 1.25rem .875rem; }
	.copy { display: inline-flex; align-items: center; gap: .5rem; min-height: 2.25rem; margin-left: -.5rem; margin-right: auto; padding-inline: .5rem; border-radius: .5rem; font-weight: 600; letter-spacing: .04em; color: var(--accent); }
	.copy:hover { background: var(--accent-soft); }
	.people { padding: .25rem 1.25rem .75rem; background: var(--bg-canvas); border-top: 1px solid var(--border-default); }
	.people li { display: grid; grid-template-columns: minmax(0, 1fr) auto; align-items: center; gap: .125rem 1rem; padding: .625rem 0; }
	.people li + li { border-top: 1px solid var(--border-default); }

	.planner { display: grid; gap: 1.25rem; }
	legend { margin-bottom: .375rem; font-size: var(--text-sm); font-weight: 500; color: var(--text-secondary); }
	.choices { display: grid; max-height: 13rem; overflow-y: auto; border: 1px solid var(--border-default); border-radius: .5rem; }
	.choice { display: flex; align-items: center; gap: .75rem; min-height: 2.75rem; padding: .375rem .875rem; cursor: pointer; }
	.choice:hover { background: var(--bg-subtle); }
	.choice input { width: 1rem; height: 1rem; flex-shrink: 0; accent-color: var(--accent); }
	.result { padding: 1rem; border-radius: .625rem; background: var(--bg-subtle); }
	.result li { display: grid; grid-template-columns: 6.5rem minmax(0, 1fr); gap: .75rem; }
	.result li + li { margin-top: .75rem; }

	@media (pointer: coarse) { .copy { min-height: 2.75rem; } }
	@media (min-width: 40rem) {
		.rooms { grid-template-columns: repeat(2, minmax(0, 1fr)); }
		.people li:has(> :nth-child(3)) { grid-template-columns: minmax(0, 2fr) minmax(0, 1fr) minmax(0, 1fr); }
	}
	@media (min-width: 64rem) {
		.sitting { flex-wrap: nowrap; }
		.sitting :global(.chevron) { margin-left: 0; }
		.when { flex: 0 0 13rem; }
	}
</style>
