<script lang="ts">
 import { onMount } from 'svelte';
 import { apiDownloadBlob, apiRequest } from '#lib/api/client.js';
 import { SCHOOL_TIMEZONES, type SchoolProfile } from '#lib/api/school.js';
 import type { ExamRoom, ExamSettings, Student } from '#lib/types/api.js';
 import { getErrorMessage } from '#lib/utils/errors.js';
 import PrintBar from '#lib/components/admin/PrintBar.svelte';
 import Spinner from '#lib/components/ui/Spinner.svelte';
 import { paperFormPath, readPaperFormSelection, type PaperFormPreview } from '#lib/components/documents/paper-preview.js';

 let loading = $state(true);
 let errorMsg = $state('');
 let downloadError = $state('');
 let downloading = $state(false);
 let roomName = $state('Semua Ruang');
 let schoolName = $state('');
 let schoolAddress = $state('');
 let schoolZone = $state('');
 let title = $state('');
 let participantCount = $state(0);
 let preview = $state<PaperFormPreview>();
 let pdfPath = $state('');

 async function download() {
  downloading = true;
  downloadError = '';
  try { await apiDownloadBlob(pdfPath + '&inline=1', 'berita-acara.pdf'); }
  catch (err) { downloadError = getErrorMessage(err,'Berita acara gagal diunduh. Coba lagi.'); }
  finally { downloading = false; }
 }

 async function loadProfile() {
  let profile: SchoolProfile;
  try { profile = (await apiRequest<SchoolProfile>('/admin/school-profile')).data; }
  catch { throw new Error('Profil sekolah gagal dimuat. Muat ulang sebelum mencetak.'); }
  const zone = SCHOOL_TIMEZONES.find((z) => z.value === profile?.timezone);
  if (!zone) {
   throw new Error('Zona waktu sekolah tidak tersedia. Periksa profil sekolah sebelum mencetak.');
  }
  schoolName = profile.name;
  schoolAddress = profile.address;
  schoolZone = zone.short;
 }

 onMount(async () => {
  try {
   const { room, session } = readPaperFormSelection(new URLSearchParams(window.location.search));
   if (session) {
    pdfPath = paperFormPath('report', room, session);
    const { data } = await apiRequest<PaperFormPreview>(pdfPath + '&preview=1');
    preview = data;
    roomName = data.room;
    schoolName = data.school;
    schoolAddress = data.address;
    title = data.title;
    participantCount = data.registered;
    return;
   }
   // No exam selected: this is a generic manual form, never infer a date.
   await loadProfile();
   const [stRes, rmRes, setRes] = await Promise.all([
    apiRequest<Student[]>('/students'),
    apiRequest<ExamRoom[]>('/rooms'),
    apiRequest<ExamSettings>('/admin/settings')
   ]);
   title = setRes.data.exam_title || 'Ujian Sekolah';
   if (room) {
    const found = rmRes.data.find((r) => r.id === room);
    if (!found) throw new Error('Ruang ujian tidak ditemukan. Pilih ruang yang valid.');
    roomName = found.nama_ruang;
   }
   participantCount = stRes.data.filter((s) => !room || s.ruang_id === room).length;
  } catch (err) {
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
	<PrintBar back="/admin/rooms" title={`Berita acara · ${roomName}`} action={pdfPath ? 'Unduh PDF' : 'Cetak berita acara'}
  onPrint={pdfPath ? download : undefined} {downloading} disabled={loading || downloading || Boolean(errorMsg)} />
 {#if downloadError}<p role="alert" class="mx-auto max-w-5xl p-3 text-[var(--status-danger)]">{downloadError}</p>{/if}

	<div class="sheet-viewport">
		<div class="sheet mx-auto my-6 max-w-[210mm] bg-white p-10 text-black shadow-[var(--shadow-surface)] print:my-0 print:max-w-none print:p-0 print:shadow-none">
			{#if loading}
				<Spinner label="Menyiapkan berita acara..." />
			{:else if errorMsg}
				<p role="alert" class="t-body text-[var(--status-danger)]">{errorMsg}</p>
			{:else}
				<header class="border-b-2 border-slate-800 pb-4 text-center">
					{#if schoolName}
						<p class="text-sm font-bold uppercase tracking-wide text-slate-900">{schoolName}</p>
						{#if schoolAddress}<p class="text-xs text-slate-600">{schoolAddress}</p>{/if}
					{/if}
					<h2 class="mt-2 text-base font-bold tracking-wide text-slate-900">BERITA ACARA PELAKSANAAN UJIAN</h2>
					<p class="mt-0.5 text-sm font-medium text-slate-700">{title}</p>
				</header>

				<div class="mt-6 space-y-4 text-sm leading-relaxed text-black">
					<table class="w-full border-collapse text-sm">
						<tbody>
							<tr>
								<td class="w-56 py-1.5 text-slate-700">{preview ? 'Jadwal ujian' : 'Hari / Tanggal'}</td>
								<td class="py-1.5">
									: {#if preview}<strong>{preview.schedule}</strong>{:else}......................................................................{/if}
								</td>
							</tr>
							<tr>
								<td class="py-1.5 text-slate-700">Ruang ujian</td>
								<td class="py-1.5">: <strong>{roomName}</strong></td>
							</tr>
							{#if preview?.exam && preview.exam.trim().toLowerCase() !== preview.subject.trim().toLowerCase()}
								<tr>
									<td class="py-1.5 text-slate-700">Ujian</td>
									<td class="py-1.5">: <strong>{preview.exam}</strong></td>
								</tr>
							{/if}
							<tr>
								<td class="py-1.5 text-slate-700">Mata pelajaran / Gelombang</td>
								<td class="py-1.5">
									: {#if preview}<strong>{preview.subject} · {preview.wave}</strong>{:else}......................................................................{/if}
								</td>
							</tr>
							{#if preview?.present == null}<tr>
								<td class="py-1.5 text-slate-700">Waktu pelaksanaan</td>
								<td class="py-1.5">
									: Pukul ............ s.d. ............{schoolZone ? ' ' + schoolZone : ''}
								</td>
							</tr>{/if}
							<tr>
								<td class="py-1.5 text-slate-700">Jumlah peserta terdaftar</td>
								<td class="tabular py-1.5">: <strong>{participantCount}</strong> orang</td>
							</tr>
							<tr>
								<td class="py-1.5 text-slate-700">Jumlah peserta hadir</td>
								<td class="py-1.5">: {preview?.present ?? '............'} orang</td>
							</tr>
							<tr>
								<td class="py-1.5 text-slate-700">Jumlah peserta tidak hadir</td>
								<td class="py-1.5">: {preview?.present == null ? '............' : participantCount - preview.present} orang</td>
							</tr>
						</tbody>
					</table>

					<div class="pt-2">
						<p class="font-semibold text-slate-900">1. Peserta tidak hadir (nomor peserta / nama):</p>
      {#if preview?.absences}
       {#if preview.absences.length}
        <ul class="mt-2 list-none">
         {#each preview.absences as person (person.id)}
          <li>{person.number} · {person.name} · {person.class_name}</li>
         {/each}
        </ul>
       {:else}
        <p class="mt-2">Tidak ada. Semua peserta hadir.</p>
       {/if}
      {:else}
						<div class="mt-2 space-y-6 pt-3">
							<div class="border-b border-slate-400"></div>
							<div class="border-b border-slate-400"></div>
							<div class="border-b border-slate-400"></div>
							<div class="border-b border-slate-400"></div>
						</div>
      {/if}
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

					{#if preview?.present == null}<p class="pt-2 text-slate-700">
						Tanggal penandatanganan : ............................................................
					</p>{/if}
				</div>

				<div class="signatures mt-8 grid grid-cols-2 gap-8 text-center text-sm">
					<div>
						<p>{preview?.supervisors.length === 1 ? 'Pengawas,' : 'Pengawas I,'}</p>
						<div class="h-20"></div>
						<p class="font-semibold">{preview?.supervisors[0] || '( ...................................... )'}</p>
					</div>
					{#if preview?.supervisors.length !== 1}
					<div>
						<p>Pengawas II,</p>
      <div class="h-20"></div>
      <p class="font-semibold">{preview?.supervisors[1] || '( ...................................... )'}</p>
					</div>
					{/if}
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
