<script lang="ts">
	import { onMount } from 'svelte';
	import { apiRequest } from '#lib/api/client.js';
	import type { ClassRoom, ExamRoom, ExamSettings, Student } from '#lib/types/api.js';
	import { getErrorMessage } from '#lib/utils/errors.js';
	import PrintBar from '#lib/components/admin/PrintBar.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';

	let loading = $state(true);
	let errorMsg = $state('');
	let roomName = $state('Semua Ruang');
	let students = $state<Student[]>([]);
	let classes = $state<ClassRoom[]>([]);
	let settings = $state<ExamSettings | null>(null);

	const classMap = $derived(new Map(classes.map((c) => [c.id, c.nama_kelas])));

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

<div class="min-h-dvh print:min-h-0 bg-[var(--bg-canvas)] text-[var(--text-primary)]">
	<PrintBar back="/admin/rooms" title={`Daftar hadir · ${roomName}`} action="Cetak daftar hadir"
		disabled={loading || Boolean(errorMsg)} />

	<div class="sheet-viewport">
		<div class="sheet mx-auto my-6 max-w-[210mm] bg-white p-8 text-black shadow-[var(--shadow-surface)] print:my-0 print:max-w-none print:p-0 print:shadow-none">
			{#if loading}
				<Spinner label="Menyiapkan daftar hadir..." />
			{:else if errorMsg}
				<p class="t-body text-[var(--status-danger)]">{errorMsg}</p>
			{:else}
				<header class="border-b-2 border-slate-800 pb-3 text-center">
					<h2 class="text-base font-bold tracking-wide text-slate-900">DAFTAR HADIR PESERTA UJIAN</h2>
					<p class="mt-0.5 text-sm font-medium text-slate-700">{settings?.exam_title || 'Ujian Sekolah'}</p>
					<p class="mt-1 text-xs text-slate-600">Ruang: <strong class="text-slate-900">{roomName}</strong> · Terdaftar: <strong class="text-slate-900">{students.length}</strong> peserta</p>
				</header>

				<table class="mt-4 w-full table-fixed border-collapse text-left text-xs">
					<thead>
						<tr class="bg-slate-100 text-slate-900">
							<th class="w-[9mm] border border-slate-400 px-1.5 py-2 text-center font-semibold">No.</th>
							<th class="w-[26mm] border border-slate-400 px-2 py-2 font-semibold">No. peserta</th>
							<th class="border border-slate-400 px-2 py-2 font-semibold">Nama peserta</th>
							<th class="w-[20mm] border border-slate-400 px-2 py-2 font-semibold">Kelas</th>
							<th colspan="2" class="w-[66mm] border border-slate-400 px-2 py-2 text-center font-semibold">Tanda tangan</th>
						</tr>
					</thead>
					<tbody>
						{#each students as s, idx (s.id)}
							<tr>
								<td class="tabular border border-slate-400 px-1.5 py-2 text-center">{idx + 1}</td>
								<td class="tabular border border-slate-400 px-2 py-2">{s.no_id}</td>
								<td class="border border-slate-400 px-2 py-2 font-medium text-slate-900">{s.nama_peserta}</td>
								<td class="border border-slate-400 px-2 py-2">{classMap.get(s.kelas_id) ?? '-'}</td>
								{#each [0, 1] as col}
									<td class:unused={idx % 2 !== col} class="signature-cell tabular w-[33mm] border border-slate-400 px-2 text-[10px] text-slate-600">
										{#if idx % 2 === col}{idx + 1}.{/if}
									</td>
								{/each}
							</tr>
						{/each}
					</tbody>
				</table>

				<div class="signatures mt-8 grid grid-cols-2 gap-8 text-xs">
					<div>
						<p>Keterangan:</p>
						<p class="mt-1">Jumlah peserta seharusnya: {students.length}</p>
						<p>Jumlah peserta hadir: ............</p>
						<p>Jumlah peserta tidak hadir: ............</p>
					</div>
					<div class="text-center">
						<p>Pengawas {roomName},</p>
						<div class="h-16"></div>
						<p class="font-semibold">( ............................................ )</p>
						<p class="text-[11px] text-gray-600">NIP / NUPTK.</p>
					</div>
				</div>
			{/if}
		</div>
	</div>
</div>

<style>
	@page {
		size: A4 portrait;
		margin: 12mm;
	}
	.sheet { overflow-wrap: anywhere; }
	tr, .signatures { break-inside: avoid; }
 thead { display:table-header-group; }
 .signature-cell { height:12.5mm; vertical-align:top; padding-top:1.5mm; }
 .unused { background:#f1f1f1; print-color-adjust:exact; -webkit-print-color-adjust:exact; }
	@media screen {
		.sheet-viewport { overflow-x: auto; }
		.sheet { min-width: 42rem; }
	}
</style>
