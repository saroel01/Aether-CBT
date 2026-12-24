<script lang="ts">
	import Button from '../lib/components/Button.svelte';
	import DataTable, { type Column } from '../lib/components/DataTable.svelte';
	import Icon from '../lib/components/Icon.svelte';
	import PageHead from '../lib/components/PageHead.svelte';
	import SegmentedControl, { type SegmentOption } from '../lib/components/SegmentedControl.svelte';
	import Select, { type SelectOption } from '../lib/components/Select.svelte';
	import StatusBadge from '../lib/components/StatusBadge.svelte';
	import type { ActiveParticipant, ConnectedClientsSnapshot, LANDevice, ServerStatus } from '../lib/types';
	import { formatRelativeSeconds } from '../lib/utils/format';
	import { compareText, hasStatus, urgency, type StudentStatus } from '../lib/utils/listing';
	import { subjectHue } from '../lib/utils/subject';

	interface Props {
		clients: ConnectedClientsSnapshot;
		clientError: boolean;
		status: ServerStatus;
		onRefresh: () => Promise<void>;
	}

	let { clients, clientError, status, onRefresh }: Props = $props();

	type Tab = 'sessions' | 'devices';
	const tabs: ReadonlyArray<SegmentOption<Tab>> = [
		{ value: 'sessions', label: 'Siswa', icon: 'users' },
		{ value: 'devices', label: 'Perangkat', icon: 'laptop' }
	];
	let tab = $state<Tab>('sessions');
	let refreshing = $state(false);
	let refreshed = $state(0);

	async function refresh(): Promise<void> {
		refreshing = true;
		await onRefresh();
		refreshed += 1;
		refreshing = false;
	}

	// Students
	const students = $derived(clients.activeSessions);
	let room = $state('');
	let className = $state('');
	let subject = $state('');
	let condition = $state<StudentStatus | ''>('');

	/** Only offers a choice when there is one, and never drops the value that is in use. */
	function choices(all: string, values: string[], chosen: string): SelectOption<string>[] {
		const known = [...new Set(chosen ? [...values, chosen] : values)].sort(compareText);
		return known.length > 1 || chosen
			? [{ value: '', label: all }, ...known.map((value) => ({ value, label: value === '-' ? 'Belum ada' : value }))] : [];
	}
	const rooms = $derived(choices('Semua ruang', students.map((row) => row.roomName), room));
	const classes = $derived(choices('Semua kelas', students.map((row) => row.className), className));
	const subjects = $derived(choices('Semua ujian', students.map((row) => row.subjectName), subject));
	function connection(rows: ActiveParticipant[]): string {
		const connected = rows.filter((row) => row.connected).length;
		return rows.length ? `${connected} terhubung, ${rows.length - connected} terputus` : '';
	}
	const statusLabels: Record<StudentStatus, string> = {
		working: 'Mengerjakan', offline: 'Terputus', locked: 'Terkunci', left: 'Pernah keluar layar'
	};
	const inPlace = (row: ActiveParticipant) => (!room || row.roomName === room) &&
		(!className || row.className === className) && (!subject || row.subjectName === subject);
	const placed = $derived(students.filter(inPlace));
	const statuses = $derived<SelectOption<StudentStatus | ''>[]>([
		{ value: '', label: 'Semua status' },
		...(Object.keys(statusLabels) as StudentStatus[]).map((value) => ({
			value, label: `${statusLabels[value]} (${placed.filter((row) => hasStatus(row, value)).length})`
		}))
	]);

	const name = (a: ActiveParticipant, b: ActiveParticipant) => compareText(a.fullName, b.fullName) || compareText(a.noId, b.noId);
	const hasProgress = $derived(students.some((row) => row.totalQuestions > 0));
	const share = (row: ActiveParticipant) => (row.totalQuestions ? row.answeredCount / row.totalQuestions : 0);
	const studentColumns = $derived<Column<ActiveParticipant>[]>([
		{ key: 'name', width: '23%', label: 'Siswa', compare: name },
		{ key: 'class', width: '11%', label: 'Kelas', compare: (a, b) => compareText(a.className, b.className) },
		{ key: 'room', width: '13%', label: 'Ruang', compare: (a, b) => compareText(a.roomName, b.roomName) },
		{ key: 'subject', width: '15%', label: 'Ujian', compare: (a, b) => compareText(a.subjectName, b.subjectName) },
		...(hasProgress ? [{ key: 'answered', width: '14%', label: 'Dijawab', live: true, compare: (a: ActiveParticipant, b: ActiveParticipant) => share(a) - share(b) }] : []),
		{ key: 'status', width: '24%', label: 'Status', live: true, compare: (a, b) => urgency(a) - urgency(b) }
	]);

	// Devices
	let browser = $state('');
	const browsers = $derived(choices('Semua peramban', clients.lanDevices.map((row) => row.clientLabel), browser));
	const deviceColumns: Column<LANDevice>[] = [
		{ key: 'ip', width: '28%', label: 'Alamat perangkat', compare: (a, b) => compareText(a.ip, b.ip) },
		{ key: 'browser', width: '22%', label: 'Peramban', compare: (a, b) => compareText(a.clientLabel, b.clientLabel) },
		{ key: 'path', width: '28%', label: 'Halaman terakhir', live: true, compare: (a, b) => compareText(a.lastPath, b.lastPath) },
		{ key: 'seen', width: '22%', label: 'Terakhir aktif', live: true, first: 'desc', compare: (a, b) => a.lastSeenUnix - b.lastSeenUnix }
	];
</script>

{#snippet lead()}<SegmentedControl options={tabs} value={tab} ariaLabel="Yang ditampilkan" compact onchange={(next) => (tab = next)} />{/snippet}

{#snippet studentFilters()}
	{#if rooms.length}<Select class="w-40" size="sm" ariaLabel="Ruang" options={rooms} bind:value={room} />{/if}
	{#if classes.length}<Select class="w-40" size="sm" ariaLabel="Kelas" options={classes} bind:value={className} />{/if}
	{#if subjects.length}<Select class="w-40" size="sm" ariaLabel="Ujian" options={subjects} bind:value={subject} />{/if}
	<Select class="w-52" size="sm" ariaLabel="Status" options={statuses} bind:value={condition} />
{/snippet}

{#snippet deviceFilters()}
	{#if browsers.length}<Select class="w-48" size="sm" ariaLabel="Peramban" options={browsers} bind:value={browser} />{/if}
{/snippet}

{#snippet studentCells(row: ActiveParticipant)}
	<td><strong>{row.fullName}</strong><span>{row.noId}</span></td>
	<td>{row.className}</td>
	<td>{row.roomName}</td>
	<td><i class="subject-tint" style:--hue={subjectHue(row.subjectName)}>{row.subjectName}</i></td>
	{#if hasProgress}<td class="tabular whitespace-nowrap">{row.totalQuestions ? `${row.answeredCount} dari ${row.totalQuestions}` : '-'}</td>{/if}
	<td>
		{#if row.locked}<StatusBadge tone="danger">Terkunci</StatusBadge>{/if}
		{#if !row.connected}<StatusBadge tone="neutral">Terputus</StatusBadge>
		{:else if !row.locked}<StatusBadge tone="accent">Mengerjakan</StatusBadge>{/if}
		{#if !row.connected && row.lastSeenUnix}<span class="mt-1 block">Terakhir {formatRelativeSeconds(row.lastSeenUnix).toLowerCase()}</span>{/if}
		{#if row.tabSwitchCount > 0}<span class="mt-1 block">{row.tabSwitchCount} kali keluar layar</span>{/if}
	</td>
{/snippet}

{#snippet deviceCells(row: LANDevice)}
	<td class="tabular"><strong>{row.ip}</strong></td>
	<td>{row.clientLabel}</td>
	<td>{row.lastPath}</td>
	<td class="tabular whitespace-nowrap">{formatRelativeSeconds(row.lastSeenUnix)}</td>
{/snippet}

<div class="flex flex-col gap-5">
	<PageHead title="Siswa terhubung">
		<Button variant="secondary" loading={refreshing} onclick={refresh}><Icon name="refresh" size={16} /> Muat ulang</Button>
	</PageHead>

	<section class="card overflow-hidden">
		{#if clientError}<p class="notice m-5 mb-0">Daftar terbaru belum dapat dibaca. Muat ulang untuk mencoba lagi.</p>{/if}
		<!-- Both stay in place, so going back and forth keeps the order, the search and the page. -->
		<div hidden={tab !== 'sessions'}>
			<DataTable rows={students} id={(row) => `${row.noId}\n${row.sessionName}`} columns={studentColumns} unit="siswa"
				placeholder="Cari nama atau nomor" searchText={(row) => `${row.fullName} ${row.noId}`}
				matches={(row) => inPlace(row) && (!condition || hasStatus(row, condition))}
				filterKey={[room, className, subject, condition].some(Boolean) ? [room, className, subject, condition].join('\n') : ''}
				onClearFilters={() => { room = className = subject = condition = ''; }}
				{refreshed} {lead} filters={students.length ? studentFilters : undefined}
				summary={connection} cells={studentCells}
				empty={status.state === 'running' ? 'Belum ada siswa yang mengerjakan ujian.' : 'Server belum menyala.'} />
		</div>
		<div hidden={tab !== 'devices'}>
			<DataTable rows={clients.lanDevices} id={(row) => row.ip} columns={deviceColumns} unit="perangkat"
				placeholder="Cari alamat" searchText={(row) => row.ip}
				matches={(row) => !browser || row.clientLabel === browser} filterKey={browser} onClearFilters={() => (browser = '')}
				{refreshed} {lead} filters={browsers.length ? deviceFilters : undefined} cells={deviceCells}
				empty={status.state === 'running' ? 'Belum ada perangkat yang membuka ujian dalam 10 menit terakhir.' : 'Server belum menyala.'} />
		</div>
	</section>
</div>
