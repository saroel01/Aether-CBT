<script lang="ts">
	import { onMount, tick } from 'svelte';
	import { apiRequest } from '#lib/api/client.js';
	import { loadSchoolTimezone } from '#lib/api/school.js';
	import type { ExamSession } from '#lib/types/api.js';
	import type { Duty, Timetable } from '#lib/types/staffing.js';
	import { getErrorMessage } from '#lib/utils/errors.js';
	import { formatTime, schoolZoneLabel, toLocalDateTimeInput, type SchoolTimezone } from '#lib/utils/format.js';
	import { dutySubject, MAKEUP_NAME, subjectHue } from '#lib/utils/subject.js';
	import LoadIssue from '#lib/components/admin/LoadIssue.svelte';
	import EmptyState from '#lib/components/ui/EmptyState.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';

	interface Props {
		sessions: ReadonlyArray<ExamSession>;
		/** Changes whenever the schedule was saved, so the board reloads. */
		version: number;
		onincomplete: () => void;
	}

	let { sessions, version, onincomplete }: Props = $props();

	let loading = $state(true);
	let error = $state('');
	let zone = $state<SchoolTimezone>('Asia/Jakarta');
	let rows = $state<Duty[]>([]);
	let chosen = $state('');
	let strip = $state<HTMLElement>();

	const order = new Intl.Collator('id-ID', { numeric: true });
	const dayKey = (iso: string) => toLocalDateTimeInput(iso, zone).slice(0, 10);
	const clock = (iso: string) => formatTime(iso, zone).slice(0, 5);

	const days = $derived.by(() => {
		const found = new Map<string, { key: string; iso: string; exams: Set<number> }>();
		for (const row of rows) {
			const key = dayKey(row.start_at);
			const day = found.get(key) ?? { key, iso: row.start_at, exams: new Set<number>() };
			day.exams.add(row.session_id);
			found.set(key, day);
		}
		return [...found.values()].sort((a, b) => a.key.localeCompare(b.key));
	});
	const today = $derived(dayKey(new Date().toISOString()));
	const selected = $derived(
		days.find((day) => day.key === chosen) ?? days.find((day) => day.key >= today) ?? days.at(-1)
	);
	const shown = $derived(rows.filter((row) => dayKey(row.start_at) === selected?.key));
	const times = $derived([...new Set(shown.map((row) => Date.parse(row.start_at)))].sort((a, b) => a - b));
	const rooms = $derived(
		[...new Map(shown.map((row) => [row.room_id, row.room_name])).entries()].sort((a, b) => order.compare(a[1], b[1]))
	);
	const cells = $derived(Map.groupBy(shown, (row) => `${row.room_id}:${Date.parse(row.start_at)}`));
	const incomplete = $derived(
		sessions.filter((s) => s.blocking_reason && s.status !== 'dibatalkan' && dayKey(s.waktu_mulai) === selected?.key).length
	);

	const weekday = $derived(new Intl.DateTimeFormat('id-ID', { weekday: 'short', timeZone: zone }));
	const date = $derived(new Intl.DateTimeFormat('id-ID', { day: 'numeric', month: 'short', timeZone: zone }));

	function supervisors(row: Duty): string {
		if (row.state !== 'published' || row.stale) return '';
		return [row.teacher1_name, row.teacher2_name].filter(Boolean).join(' dan ');
	}

	async function load(): Promise<void> {
		error = '';
		try {
			const [{ data }, loadedZone] = await Promise.all([apiRequest<Timetable>('/admin/staffing'), loadSchoolTimezone()]);
			zone = loadedZone;
			rows = data.rooms ?? [];
		} catch (err: unknown) {
			error = getErrorMessage(err, 'Papan ujian belum dapat dimuat.');
		} finally {
			loading = false;
		}
		await tick();
		const active = strip?.querySelector<HTMLElement>('[aria-pressed="true"]');
		if (strip && active) strip.scrollLeft = active.offsetLeft - strip.offsetLeft - 20;
	}

	let ready = false;
	onMount(() => { ready = true; void load(); });
	$effect(() => {
		if (version > 0 && ready) void load();
	});
</script>

{#snippet exam(row: Duty)}
	{@const names = supervisors(row)}
	<div class="exam subject-tint" style:--hue={subjectHue(dutySubject(row))}>
		<p class="name">{row.exam_name || row.subject}</p>
		{#if row.exam_name === MAKEUP_NAME}<p class="line">{row.subject}</p>{/if}
		<p class="line tabular">{clock(row.start_at)}–{clock(row.end_at)}</p>
		<p class="line">{names || 'Pengawas belum ada'}</p>
	</div>
{/snippet}

<section class="card overflow-hidden">
	{#if loading}
		<Spinner label="Memuat papan ujian…" />
	{:else if error}
		<LoadIssue message={error} retry={load} />
	{:else if !selected}
		<EmptyState icon="calendar" title="Belum ada ujian di papan" />
	{:else}
		<div class="days" bind:this={strip} role="group" aria-label="Pilih hari">
			{#each days as day (day.key)}
				<button type="button" class="day ui-transition pressable" aria-pressed={day.key === selected.key} onclick={() => (chosen = day.key)}>
					<span class="t-sm">{weekday.format(new Date(day.iso))}</span>
					<strong class="tabular">{date.format(new Date(day.iso))}</strong>
					<span class="t-dense">{day.exams.size} ujian</span>
				</button>
			{/each}
		</div>

		{#if incomplete}
			<p class="notice t-sm">
				{incomplete} jadwal hari ini belum lengkap, jadi belum tampil di sini.
				<button type="button" class="font-semibold underline" onclick={onincomplete}>Lihat di daftar</button>
			</p>
		{/if}

		<div class="wide">
			<table>
				<thead>
					<tr>
						<th scope="col">Ruang</th>
						{#each times as time (time)}
							<th scope="col" class="tabular">{clock(new Date(time).toISOString())} {schoolZoneLabel(zone)}</th>
						{/each}
					</tr>
				</thead>
				<tbody>
					{#each rooms as [id, name] (id)}
						<tr>
							<th scope="row">{name}</th>
							{#each times as time (time)}
								<td>
									{#each cells.get(`${id}:${time}`) ?? [] as row (row.session_id)}{@render exam(row)}{/each}
								</td>
							{/each}
						</tr>
					{/each}
				</tbody>
			</table>
		</div>

		<div class="narrow">
			{#each times as time (time)}
				<h2 class="tabular">{clock(new Date(time).toISOString())} {schoolZoneLabel(zone)}</h2>
				<ul>
					{#each rooms as [id, name] (id)}
						{#each cells.get(`${id}:${time}`) ?? [] as row (row.session_id)}
							<li><span class="room">{name}</span>{@render exam(row)}</li>
						{/each}
					{/each}
				</ul>
			{/each}
		</div>
	{/if}
</section>

<style>
	.days { display: flex; gap: .5rem; overflow-x: auto; padding: 1rem 1.25rem; border-bottom: 1px solid var(--border-default); }
	.day { display: grid; flex: 0 0 auto; min-width: 5.5rem; padding: .5rem .875rem; text-align: left; border-radius: .625rem; color: var(--text-muted); }
	.day strong { font-size: var(--text-body); font-weight: 600; color: var(--text-primary); }
	.day:hover { background: var(--bg-subtle); }
	.day[aria-pressed='true'] { background: var(--accent-soft); color: var(--accent); }
	.day[aria-pressed='true'] strong { color: var(--accent); }
	.notice { padding: .75rem 1.25rem; color: var(--status-warning); background: var(--status-warning-soft); }
	.exam { max-width: 20rem; padding: .625rem .75rem; border-radius: .625rem; }
	.exam + .exam { margin-top: .375rem; }
	.name { font-weight: 600; line-height: 1.35; }
	.line { font-size: var(--text-sm); line-height: 1.45; overflow-wrap: anywhere; }

	.wide { display: none; }
	.narrow { padding-bottom: 1rem; }
	@media (max-width: 47.99rem) { .exam { max-width: none; } }
	h2 { padding: 1rem 1.25rem .5rem; font-size: var(--text-body); font-weight: 600; }
	li { display: grid; grid-template-columns: 5rem minmax(0, 1fr); gap: .75rem; padding: .25rem 1.25rem; }
	.room { padding-top: .625rem; font-size: var(--text-sm); font-weight: 500; overflow-wrap: anywhere; }

	@media (min-width: 48rem) {
		.wide { display: block; overflow-x: auto; }
		.narrow { display: none; }
		table { width: 100%; border-collapse: collapse; table-layout: fixed; }
		th, td { padding: .5rem; vertical-align: top; text-align: left; }
		thead th { min-width: 11rem; width: 13rem; padding-block: .75rem; font-size: var(--text-sm); font-weight: 600; color: var(--text-secondary); background: var(--bg-canvas); border-bottom: 1px solid var(--border-default); }
		th:first-child { position: sticky; left: 0; width: 8.5rem; padding-left: 1.25rem; background: var(--bg-surface); }
		thead th:first-child { background: var(--bg-canvas); }
		tbody th { padding-top: 1.125rem; font-size: var(--text-sm); font-weight: 600; }
		tbody tr + tr > * { border-top: 1px solid var(--border-default); }
		thead th:last-child, td:last-child { width: auto; padding-right: 1.25rem; }
	}
</style>
