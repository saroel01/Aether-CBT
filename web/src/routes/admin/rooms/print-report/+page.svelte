<script lang="ts">
	import { onMount } from 'svelte';
	import { apiRequest } from '#lib/api/client.js';
	import type { ExamRoom, ExamSession, ExamSettings, Student } from '#lib/types/api.js';
	import { getErrorMessage } from '#lib/utils/errors.js';
	import { formatTime } from '#lib/utils/format.js';
	import PrintBar from '#lib/components/admin/PrintBar.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';

	let loading = $state(true);
	let errorMsg = $state('');
	let roomName = $state('Semua Ruang');
	let participantCount = $state(0);
	let settings = $state<ExamSettings | null>(null);
	let autoSubjectSession = $state('');
	let autoTimeRange = $state('');

	let reportDate = $state(new Date());
	const dateFormatter = new Intl.DateTimeFormat('id-ID', {
		weekday: 'long',
		day: 'numeric',
		month: 'long',
		year: 'numeric'
	});

	onMount(async () => {
		try {
			const params = new URLSearchParams(window.location.search);
			const rawRoomId = params.get('room_id');
			const roomId = rawRoomId ? Number(rawRoomId) : 0;
			const [stRes, rmRes, setRes, sessRes] = await Promise.all([
				apiRequest<Student[]>('/students'),
				apiRequest<ExamRoom[]>('/rooms'),
				apiRequest<ExamSettings>('/admin/settings'),
				apiRequest<ExamSession[]>('/admin/exam-sessions')
			]);
			const allStudents = Array.isArray(stRes.data) ? stRes.data : [];
			const allRooms = Array.isArray(rmRes.data) ? rmRes.data : [];
			const allSessions = Array.isArray(sessRes.data) ? sessRes.data : [];
			settings = setRes.data;

			if (rawRoomId !== null) {
				const found = Number.isInteger(roomId) && roomId > 0 ? allRooms.find((r) => r.id === roomId) : undefined;
				if (!found) {
					roomName = 'Ruang tidak ditemukan';
					errorMsg = 'Ruang ujian yang diminta tidak ditemukan. Kembali ke halaman Ruang dan pilih ruang yang valid.';
					return;
				}
				roomName = found.nama_ruang;
				const roomStudents = allStudents.filter((s) => s.ruang_id === roomId);
				participantCount = roomStudents.length;

				const roomClassSet = new Set(roomStudents.map((s) => s.kelas_id).filter((id) => id > 0));
				const matchingSessions = allSessions.filter((s) => {
					if (s.status !== 'aktif' && s.status !== 'terjadwal') return false;
					const explicitRooms = s.ruang_ids ?? [];
					if (explicitRooms.length > 0) {
						return explicitRooms.includes(roomId);
					}
					return (s.kelas_ids ?? []).some((cid) => roomClassSet.has(cid));
				});
				if (matchingSessions.length === 1 && matchingSessions[0]) {
					const single = matchingSessions[0];
					const start = new Date(single.waktu_mulai);
					if (!Number.isNaN(start.getTime())) reportDate = start;
					const examLabel = (single.exam_nama ?? '').trim();
					const waveLabel = (single.nama ?? '').trim();
					autoSubjectSession =
						examLabel && waveLabel && examLabel.toLowerCase() !== waveLabel.toLowerCase()
							? `${examLabel} (${waveLabel})`
							: examLabel || waveLabel;
					autoTimeRange = `Pukul ${formatTime(single.waktu_mulai)} s.d. ${formatTime(single.waktu_selesai)}`;
				}
			} else {
				participantCount = allStudents.length;
			}
		} catch (err: unknown) {
			errorMsg = getErrorMessage(err, 'Gagal memuat berita acara.');
		} finally {
			loading = false;
		}
	});
</script>

<svelte:head>
	<title>Berita Acara {roomName} | Aether CBT</title>
</svelte:head>

<div class="min-h-dvh print:min-h-0 bg-[var(--bg-canvas)] text-[var(--text-primary)]">
	<PrintBar back="/admin/rooms" title={`Berita acara · ${roomName}`} action="Cetak berita acara"
		disabled={loading || Boolean(errorMsg)} />

	<div class="sheet-viewport">
		<div class="sheet mx-auto my-6 max-w-[210mm] bg-white p-10 text-black shadow-[var(--shadow-surface)] print:my-0 print:max-w-none print:p-0 print:shadow-none">
			{#if loading}
				<Spinner label="Menyiapkan berita acara..." />
			{:else if errorMsg}
				<p class="t-body text-[var(--status-danger)]">{errorMsg}</p>
			{:else}
				<header class="border-b-2 border-black pb-4 text-center">
					<h2 class="text-base font-bold text-black">BERITA ACARA PELAKSANAAN UJIAN BERBASIS KOMPUTER</h2>
					<p class="mt-1 text-sm font-medium text-gray-800">{settings?.exam_title || 'Ujian Sekolah'}</p>
				</header>

				<div class="mt-6 space-y-4 text-sm leading-relaxed text-black">
					<p>
						Pada hari ini, <strong>{dateFormatter.format(reportDate)}</strong>, telah diselenggarakan ujian berbasis komputer dengan rincian pelaksanaan sebagai berikut:
					</p>

					<table class="w-full border-collapse text-sm">
						<tbody>
							<tr>
								<td class="w-56 py-1.5">Ruang ujian</td>
								<td class="py-1.5">: <strong>{roomName}</strong></td>
							</tr>
							<tr>
								<td class="py-1.5">Mata pelajaran / Gelombang</td>
								<td class="py-1.5">
									: {#if autoSubjectSession}<strong>{autoSubjectSession}</strong>{:else}......................................................................{/if}
								</td>
							</tr>
							<tr>
								<td class="py-1.5">Waktu pelaksanaan</td>
								<td class="py-1.5">
									: {#if autoTimeRange}<strong>{autoTimeRange}</strong>{:else}Pukul ............ s.d. ............ WIB/WITA/WIT{/if}
								</td>
							</tr>
							<tr>
								<td class="py-1.5">Jumlah peserta seharusnya</td>
								<td class="tabular py-1.5">: <strong>{participantCount}</strong> orang</td>
							</tr>
							<tr>
								<td class="py-1.5">Jumlah peserta hadir</td>
								<td class="py-1.5">: ............ orang</td>
							</tr>
							<tr>
								<td class="py-1.5">Jumlah peserta tidak hadir</td>
								<td class="py-1.5">: ............ orang</td>
							</tr>
						</tbody>
					</table>

					<div class="pt-2">
						<p class="font-semibold">Nomor peserta tidak hadir:</p>
						<div class="mt-2 h-14 border border-black p-2"></div>
					</div>

					<div class="pt-2">
						<p class="font-semibold">Catatan kejadian selama ujian berlangsung:</p>
						<div class="mt-2 h-24 border border-black p-2"></div>
					</div>

					<p class="pt-2">
						Demikian berita acara ini dibuat dengan sesungguhnya untuk dipergunakan sebagaimana mestinya.
					</p>
				</div>

				<div class="signatures mt-8 grid grid-cols-2 gap-8 text-center text-sm">
					<div>
						<p>Proktor Utama,</p>
						<div class="h-20"></div>
						<p class="font-semibold">({settings?.proctor_name || '......................................'})</p>
					</div>
					<div>
						<p>Pengawas {roomName},</p>
						<div class="h-20"></div>
						<p class="font-semibold">( ...................................... )</p>
					</div>
				</div>
			{/if}
		</div>
	</div>
</div>

<style>
	@page {
		size: A4 portrait;
		margin: 15mm;
	}
	.sheet { overflow-wrap: anywhere; }
	tr, .signatures { break-inside: avoid; }
	@media screen {
		.sheet-viewport { overflow-x: auto; }
		.sheet { min-width: 42rem; }
	}
</style>
