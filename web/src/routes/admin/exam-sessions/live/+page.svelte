<script lang="ts">
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import { apiRequest } from '#lib/api/client.js';
	import { loadSchoolTimezone } from '#lib/api/school.js';
	import type { LiveStudentStatus, RoomSessionSummary, SupervisorRoomStatusData } from '#lib/types/api.js';
	import { getErrorMessage } from '#lib/utils/errors.js';
	import { formatTime, type SchoolTimezone } from '#lib/utils/format.js';
	import LoadIssue from '#lib/components/admin/LoadIssue.svelte';
	import LiveLayout from '#lib/components/supervision/LiveLayout.svelte';
	import RoomFilter from '#lib/components/supervision/RoomFilter.svelte';
	import StudentBoard from '#lib/components/supervision/StudentBoard.svelte';
	import TokenCard from '#lib/components/supervision/TokenCard.svelte';
	import Button from '#lib/components/ui/Button.svelte';
	import Icon from '#lib/components/ui/Icon.svelte';
	import LinkButton from '#lib/components/ui/LinkButton.svelte';
	import PageHead from '#lib/components/ui/PageHead.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';

	const id = $derived(Number(page.url.searchParams.get('session_id')) || 0);

	let zone = $state<SchoolTimezone | null>(null);
	let session = $state<RoomSessionSummary | null>(null);
	let hasRooms = $state(false);
	let students = $state<LiveStudentStatus[]>([]);
	let loading = $state(true);
	let error = $state('');
	let lastUpdated = $state('');
	let room = $state('');

	let inFlight = false;
	let queued = false;

	const order = new Intl.Collator('id-ID', { numeric: true });
	const label = $derived.by(() => {
		if (!session) return 'Pantau ujian';
		const { exam_nama: exam, nama: name } = session;
		return exam && name && exam.toLowerCase() !== name.toLowerCase() ? `${exam} (${name})` : exam || name;
	});
	const roomKey = (s: LiveStudentStatus) => s.placement ?? String(s.ruang_id ?? 0);
	const shown = $derived(room ? students.filter((s) => roomKey(s) === room) : students);
	const over = $derived(session?.status === 'selesai');
	const noRoom = $derived(students.filter((s) => s.placement === 'no_room').length);
	const otherRoom = $derived(students.filter((s) => s.placement === 'other_room').length);

	async function load(afterAction = false): Promise<void> {
		if (inFlight) {
			if (afterAction) queued = true;
			return;
		}
		inFlight = true;
		try {
			const [{ data }, loadedZone] = await Promise.all([
				apiRequest<SupervisorRoomStatusData>(`/admin/exam-sessions/${id}/live`),
				zone ? Promise.resolve(zone) : loadSchoolTimezone()
			]);
			zone = loadedZone;
			session = data.active_sessions[0] ?? null;
			hasRooms = Boolean(data.has_rooms);
			students = [...data.students].sort((a, b) => order.compare(a.no_id, b.no_id));
			if (room && !students.some((s) => roomKey(s) === room)) room = '';
			lastUpdated = formatTime(new Date().toISOString(), zone);
			error = '';
		} catch (err: unknown) {
			error = getErrorMessage(err, 'Status ujian belum dapat dimuat.');
		} finally {
			inFlight = false;
			loading = false;
			if (queued) {
				queued = false;
				void load();
			}
		}
	}

	onMount(() => {
		void load();
		const timer = setInterval(() => { if (!document.hidden) void load(); }, 5000);
		return () => clearInterval(timer);
	});
</script>

<svelte:head>
	<title>Pantau ujian | Aether CBT</title>
</svelte:head>

<PageHead title={label} detail={lastUpdated ? `Diperbarui ${lastUpdated}` : ''}>
	<LinkButton variant="secondary" href="/admin/exam-sessions"><Icon name="arrow-left" size={16} /> Jadwal ujian</LinkButton>
	<Button variant="secondary" disabled={loading} onclick={() => void load()}><Icon name="refresh" size={16} /> Muat ulang</Button>
</PageHead>

{#if loading}
	<Spinner label="Memuat status siswa…" />
{:else if !session}
	<div class="card mt-5 overflow-hidden"><LoadIssue message={error || 'Jadwal ujian tidak ditemukan.'} retry={() => load()} /></div>
{:else}
	{#if error}
		<p role="alert" class="t-body mt-4 rounded-xl bg-[var(--status-warning-soft)] p-4 text-[var(--status-warning)]">
			{error} Data belum diperbarui. Tindakan untuk siswa dijeda.
		</p>
	{/if}
	{#if !over && (noRoom || otherRoom)}
		<div class="mt-5 flex flex-wrap items-center justify-between gap-3 rounded-xl bg-[var(--status-warning-soft)] px-5 py-4 text-[var(--status-warning)]">
			<div class="t-body">
				{#if noRoom}
					<p>
						<strong class="font-semibold">{noRoom} siswa belum punya ruang.</strong>
						{hasRooms ? 'Mereka belum bisa masuk.' : 'Mereka tetap bisa mengerjakan, tetapi tidak terlihat oleh pengawas ruang.'}
					</p>
				{/if}
				{#if otherRoom}
					<p><strong class="font-semibold">{otherRoom} siswa punya ruang yang tidak ada di jadwal ini.</strong> Mereka belum bisa masuk.</p>
				{/if}
			</div>
			<LinkButton variant="secondary" size="sm" href="/admin/students">Atur ruang siswa</LinkButton>
		</div>
	{/if}
	<LiveLayout sideLabel="Token dan ruang">
		{#snippet main()}
			<StudentBoard students={shown} sessionId={id} makeup={session?.susulan === true} showRoom canAct={!error}
				emptyHint="Pilih kelas untuk jadwal ini, lalu pastikan siswanya sudah terdaftar." onchanged={() => load(true)} />
		{/snippet}
		{#snippet side()}
			{#if session && !over}<TokenCard {session} {label} {zone} disabled={Boolean(error)} />{/if}
			<RoomFilter {students} keyOf={roomKey} bind:value={room} />
		{/snippet}
	</LiveLayout>
{/if}
