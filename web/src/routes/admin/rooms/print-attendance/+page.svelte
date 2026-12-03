<script lang="ts">
	import { onMount } from 'svelte';
	import { apiRequest } from '#lib/api/client.js';
	import type { ClassRoom, ExamRoom, ExamSettings, Student } from '#lib/types/api.js';
	import { getErrorMessage } from '#lib/utils/errors.js';
	import { printShortcutLabel } from '#lib/utils/platform.js';
	import Button from '#lib/components/ui/Button.svelte';
	import Icon from '#lib/components/ui/Icon.svelte';
	import LinkButton from '#lib/components/ui/LinkButton.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';

	let loading = $state(true);
	let errorMsg = $state('');
	let roomName = $state('Semua Ruang');
	let students = $state<Student[]>([]);
	let classes = $state<ClassRoom[]>([]);
	let settings = $state<ExamSettings | null>(null);

	const classMap = $derived(new Map(classes.map((c) => [c.id, c.nama_kelas])));
	const shortcut = $derived(printShortcutLabel());

	onMount(async () => {
		try {
			const params = new URLSearchParams(window.location.search);
			const rawRoomId = params.get('room_id');
			const roomId = rawRoomId ? Number(rawRoomId) : 0;
			const [stRes, clRes, rmRes, setRes] = await Promise.all([
				apiRequest<Student[]>('/students'),
				apiRequest<ClassRoom[]>('/classes'),
				apiRequest<ExamRoom[]>('/rooms'),
				apiRequest<ExamSettings>('/admin/settings')
			]);
			const allStudents = Array.isArray(stRes.data) ? stRes.data : [];
			const allRooms = Array.isArray(rmRes.data) ? rmRes.data : [];
			classes = Array.isArray(clRes.data) ? clRes.data : [];
			settings = setRes.data;

			if (rawRoomId !== null) {
				const found = Number.isInteger(roomId) && roomId > 0 ? allRooms.find((r) => r.id === roomId) : undefined;
				if (!found) {
					roomName = 'Ruang tidak ditemukan';
					errorMsg = 'Ruang ujian yang diminta tidak ditemukan. Kembali ke halaman Ruang dan pilih ruang yang valid.';
					return;
				}
				roomName = found.nama_ruang;
				students = allStudents.filter((s) => s.ruang_id === roomId);
			} else {
				students = allStudents;
			}
		} catch (err: unknown) {
			errorMsg = getErrorMessage(err, 'Gagal memuat daftar hadir.');
		} finally {
			loading = false;
		}
	});
</script>

<svelte:head>
	<title>Daftar Hadir {roomName} | Aether CBT</title>
</svelte:head>

<div class="min-h-dvh bg-[var(--bg-canvas)] text-[var(--text-primary)]">
	<div class="no-print sticky top-0 z-20 flex flex-wrap items-center justify-between gap-3 border-b border-[var(--border-default)] bg-[var(--bg-surface)] px-6 py-3">
		<div class="flex items-center gap-3">
			<LinkButton href="/admin/rooms" variant="secondary" size="sm">
				<Icon name="arrow-left" size={15} />
				<span>Kembali</span>
			</LinkButton>
			<div>
				<h1 class="t-body font-semibold text-[var(--text-primary)]">Daftar hadir peserta: {roomName}</h1>
				<p class="t-sm text-[var(--text-muted)]">Cetak pada kertas A4 potret ({shortcut}).</p>
			</div>
		</div>
		<Button variant="primary" size="sm" disabled={loading || Boolean(errorMsg)} onclick={() => window.print()}>
			<Icon name="printer" size={15} />
			<span>Cetak daftar hadir</span>
		</Button>
	</div>

	<div class="mx-auto my-6 max-w-[210mm] bg-white p-8 text-black shadow-[var(--shadow-surface)] print:my-0 print:max-w-none print:p-0 print:shadow-none">
		{#if loading}
			<Spinner label="Menyiapkan daftar hadir..." />
		{:else if errorMsg}
			<p class="t-body text-[var(--status-danger)]">{errorMsg}</p>
		{:else}
			<header class="border-b-2 border-black pb-3 text-center">
				<h2 class="text-base font-bold text-black">DAFTAR HADIR PESERTA UJIAN</h2>
				<p class="text-sm font-medium text-gray-800">{settings?.exam_title || 'Ujian Sekolah'}</p>
				<p class="mt-1 text-xs text-gray-700">Ruang: {roomName} | Jumlah peserta: {students.length}</p>
			</header>

			<table class="mt-4 w-full border-collapse text-left text-xs">
				<thead>
					<tr class="bg-gray-100">
						<th class="w-10 border border-black px-2 py-2 text-center font-semibold">No</th>
						<th class="w-28 border border-black px-2 py-2 font-semibold">No. peserta</th>
						<th class="border border-black px-2 py-2 font-semibold">Nama peserta</th>
						<th class="w-28 border border-black px-2 py-2 font-semibold">Kelas</th>
						<th class="w-48 border border-black px-2 py-2 text-center font-semibold">Tanda tangan</th>
					</tr>
				</thead>
				<tbody>
					{#each students as s, idx (s.id)}
						<tr>
							<td class="tabular border border-black px-2 py-2.5 text-center">{idx + 1}</td>
							<td class="tabular border border-black px-2 py-2.5">{s.no_id}</td>
							<td class="border border-black px-2 py-2.5 font-medium">{s.nama_peserta}</td>
							<td class="border border-black px-2 py-2.5">{classMap.get(s.kelas_id) ?? '-'}</td>
							<td class="border border-black px-2 py-2.5">
								<div class="grid grid-cols-2 gap-2 text-[11px] text-gray-700">
									<div>{#if idx % 2 === 0}{idx + 1}. ............{/if}</div>
									<div>{#if idx % 2 === 1}{idx + 1}. ............{/if}</div>
								</div>
							</td>
						</tr>
					{/each}
				</tbody>
			</table>

			<div class="mt-8 grid grid-cols-2 gap-8 text-xs">
				<div>
					<p>Keterangan:</p>
					<p class="mt-1">Jumlah peserta seharusnya: {students.length}</p>
					<p>Jumlah peserta hadir: ............</p>
					<p>Jumlah peserta tidak hadir: ............</p>
				</div>
				<div class="text-center">
					<p>Pengawas Ruang {roomName},</p>
					<div class="h-16"></div>
					<p class="font-semibold">( ............................................ )</p>
					<p class="text-[11px] text-gray-600">NIP / NUPTK.</p>
				</div>
			</div>
		{/if}
	</div>
</div>

<style>
	@page {
		size: A4 portrait;
		margin: 12mm;
	}
</style>
