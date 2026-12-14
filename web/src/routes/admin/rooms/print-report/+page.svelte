<script lang="ts">
	import { onMount } from 'svelte';
	import { apiRequest } from '#lib/api/client.js';
	import { normalizeSchoolTimezone, schoolZoneLabel, type SchoolProfile, type SchoolTimezone } from '#lib/api/school.js';
	import type { ExamRoom, ExamSession, ExamSettings, Student } from '#lib/types/api.js';
	import { getErrorMessage } from '#lib/utils/errors.js';
	import PrintBar from '#lib/components/admin/PrintBar.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';

	let loading = $state(true);
	let errorMsg = $state('');
	let roomName = $state('Semua Ruang');
	let schoolName = $state('');
	let schoolAddress = $state('');
	let schoolTz = $state<SchoolTimezone>('Asia/Jakarta');
	let participantCount = $state(0);
	let settings = $state<ExamSettings | null>(null);
	let autoSubjectSession = $state('');
	let autoDateLabel = $state('');
	let autoTimeRange = $state('');

	const zoneLabel = $derived(schoolZoneLabel(schoolTz));

	function formatSessionInZone(startIso: string, endIso: string, tz: SchoolTimezone): { date: string; time: string } {
		const start = new Date(startIso);
		const end = new Date(endIso);
		if (Number.isNaN(start.getTime()) || Number.isNaN(end.getTime())) {
			return { date: '', time: '' };
		}
		const dFmt = new Intl.DateTimeFormat('id-ID', {
			timeZone: tz,
			weekday: 'long',
			day: 'numeric',
			month: 'long',
			year: 'numeric'
		});
		const tFmt = new Intl.DateTimeFormat('id-ID', {
			timeZone: tz,
			hour: '2-digit',
			minute: '2-digit',
			hourCycle: 'h23'
		});
		const z = schoolZoneLabel(tz);
		const startDay = dFmt.format(start);
		const endDay = dFmt.format(end);
		if (startDay === endDay) {
			return {
				date: startDay,
				time: `Pukul ${tFmt.format(start)} s.d. ${tFmt.format(end)} ${z}`
			};
		}
		return {
			date: `${startDay} – ${endDay}`,
			time: `${startDay} ${tFmt.format(start)} ${z} s.d. ${endDay} ${tFmt.format(end)} ${z}`
		};
	}

	onMount(async () => {
		try {
			const params = new URLSearchParams(window.location.search);
			const rawRoomId = params.get('room_id');
			const rawSessionId = params.get('session_id');
			const roomId = rawRoomId ? Number(rawRoomId) : 0;
			const sessionId = rawSessionId ? Number(rawSessionId) : 0;
			const [stRes, rmRes, setRes, sessRes, profRes] = await Promise.all([
				apiRequest<Student[]>('/students'),
				apiRequest<ExamRoom[]>('/rooms'),
				apiRequest<ExamSettings>('/admin/settings'),
				apiRequest<ExamSession[]>('/admin/exam-sessions'),
				apiRequest<SchoolProfile>('/admin/school-profile').catch(() => null)
			]);
			const allStudents = Array.isArray(stRes.data) ? stRes.data : [];
			const allRooms = Array.isArray(rmRes.data) ? rmRes.data : [];
			const allSessions = Array.isArray(sessRes.data) ? sessRes.data : [];
			settings = setRes.data;
			if (profRes?.data) {
				schoolName = profRes.data.name || '';
				schoolAddress = profRes.data.address || '';
				schoolTz = normalizeSchoolTimezone(profRes.data.timezone);
			}

			let matchedSession: ExamSession | undefined;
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
				const roomSessions = allSessions.filter((s) => {
					const explicitRooms = s.ruang_ids ?? [];
					if (explicitRooms.length > 0) {
						return explicitRooms.includes(roomId);
					}
					return (s.kelas_ids ?? []).some((cid) => roomClassSet.has(cid));
				});

				if (Number.isInteger(sessionId) && sessionId > 0) {
					matchedSession = roomSessions.find((s) => s.id === sessionId);
				} else {
					const activeSessions = roomSessions.filter((s) => s.status === 'aktif' || s.status === 'terjadwal');
					if (activeSessions.length === 1) {
						matchedSession = activeSessions[0];
					}
				}
			} else {
				participantCount = allStudents.length;
				if (Number.isInteger(sessionId) && sessionId > 0) {
					matchedSession = allSessions.find((s) => s.id === sessionId);
				}
			}

			if (matchedSession) {
				const examLabel = (matchedSession.exam_nama ?? '').trim();
				const waveLabel = (matchedSession.nama ?? '').trim();
				autoSubjectSession =
					examLabel && waveLabel && examLabel.toLowerCase() !== waveLabel.toLowerCase()
						? `${examLabel} (${waveLabel})`
						: examLabel || waveLabel;
				const formatted = formatSessionInZone(matchedSession.waktu_mulai, matchedSession.waktu_selesai, schoolTz);
				autoDateLabel = formatted.date;
				autoTimeRange = formatted.time;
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
				<header class="border-b-2 border-slate-800 pb-4 text-center">
					{#if schoolName}
						<p class="text-sm font-bold uppercase tracking-wide text-slate-900">{schoolName}</p>
						{#if schoolAddress}<p class="text-xs text-slate-600">{schoolAddress}</p>{/if}
					{/if}
					<h2 class="mt-2 text-base font-bold tracking-wide text-slate-900">BERITA ACARA PELAKSANAAN UJIAN</h2>
					<p class="mt-0.5 text-sm font-medium text-slate-700">{settings?.exam_title || 'Ujian Sekolah'}</p>
				</header>

				<div class="mt-6 space-y-4 text-sm leading-relaxed text-black">
					<table class="w-full border-collapse text-sm">
						<tbody>
							<tr>
								<td class="w-56 py-1.5 text-slate-700">Hari / Tanggal</td>
								<td class="py-1.5">
									: {#if autoDateLabel}<strong>{autoDateLabel}</strong>{:else}......................................................................{/if}
								</td>
							</tr>
							<tr>
								<td class="py-1.5 text-slate-700">Ruang ujian</td>
								<td class="py-1.5">: <strong>{roomName}</strong></td>
							</tr>
							<tr>
								<td class="py-1.5 text-slate-700">Mata pelajaran / Gelombang</td>
								<td class="py-1.5">
									: {#if autoSubjectSession}<strong>{autoSubjectSession}</strong>{:else}......................................................................{/if}
								</td>
							</tr>
							<tr>
								<td class="py-1.5 text-slate-700">Waktu pelaksanaan</td>
								<td class="py-1.5">
									: {#if autoTimeRange}<strong>{autoTimeRange}</strong>{:else}Pukul ............ s.d. ............ <strong>{zoneLabel}</strong>{/if}
								</td>
							</tr>
							<tr>
								<td class="py-1.5 text-slate-700">Jumlah peserta terdaftar</td>
								<td class="tabular py-1.5">: <strong>{participantCount}</strong> orang</td>
							</tr>
							<tr>
								<td class="py-1.5 text-slate-700">Jumlah peserta hadir</td>
								<td class="py-1.5">: ............ orang</td>
							</tr>
							<tr>
								<td class="py-1.5 text-slate-700">Jumlah peserta tidak hadir</td>
								<td class="py-1.5">: ............ orang</td>
							</tr>
						</tbody>
					</table>

					<div class="pt-2">
						<p class="font-semibold text-slate-900">1. Peserta tidak hadir (nomor peserta / nama):</p>
						<div class="mt-2 space-y-6 pt-3">
							<div class="border-b border-slate-400"></div>
							<div class="border-b border-slate-400"></div>
							<div class="border-b border-slate-400"></div>
							<div class="border-b border-slate-400"></div>
						</div>
					</div>

					<div class="pt-2">
						<p class="font-semibold text-slate-900">2. Catatan pelaksanaan dan tindak lanjut:</p>
						<div class="mt-2 space-y-6 pt-3">
							<div class="border-b border-slate-400"></div>
							<div class="border-b border-slate-400"></div>
							<div class="border-b border-slate-400"></div>
							<div class="border-b border-slate-400"></div>
						</div>
					</div>

					<p class="pt-2 text-slate-700">
						Tanggal penandatanganan : ............................................................
					</p>
				</div>

				<div class="signatures mt-8 grid grid-cols-2 gap-8 text-center text-sm">
					<div>
						<p>Pengawas I,</p>
						<div class="h-20"></div>
						<p class="font-semibold">( ...................................... )</p>
					</div>
					<div>
						<p>Pengawas II,</p>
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
