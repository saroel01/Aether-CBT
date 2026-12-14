<script lang="ts">
 import { onMount } from 'svelte';
 import { apiDownloadBlob, apiRequest } from '#lib/api/client.js';
 import type { ClassRoom, ExamRoom, ExamSettings, Student } from '#lib/types/api.js';
 import { getErrorMessage } from '#lib/utils/errors.js';
 import PrintBar from '#lib/components/admin/PrintBar.svelte';
 import Spinner from '#lib/components/ui/Spinner.svelte';
 import { paperFormPath, readPaperFormSelection, type PaperFormPreview, type PaperStudent } from '#lib/components/documents/paper-preview.js';

 let loading = $state(true);
 let errorMsg = $state('');
 let downloadError = $state('');
 let downloading = $state(false);
 let roomName = $state('Semua Ruang');
 let students = $state<PaperStudent[]>([]);
 let title = $state('');
 let preview = $state<PaperFormPreview>();
 let pdfPath = $state('');

 async function download() {
  downloading = true;
  downloadError = '';
  try { await apiDownloadBlob(pdfPath + '&inline=1', 'daftar-hadir.pdf'); }
  catch (err) { downloadError = getErrorMessage(err,'Daftar hadir gagal diunduh. Coba lagi.'); }
  finally { downloading = false; }
 }

 onMount(async () => {
  try {
   const { room, session } = readPaperFormSelection(new URLSearchParams(window.location.search));
   if (session) {
    pdfPath = paperFormPath('attendance', room, session);
    const { data } = await apiRequest<PaperFormPreview>(pdfPath + '&preview=1');
    preview = data;
    roomName = data.room;
    students = data.students ?? [];
    title = data.title;
    return;
   }
   const [stRes, clRes, rmRes, setRes] = await Promise.all([
    apiRequest<Student[]>('/students'),
    apiRequest<ClassRoom[]>('/classes'),
    apiRequest<ExamRoom[]>('/rooms'),
    apiRequest<ExamSettings>('/admin/settings')
   ]);
   const classMap = new Map(clRes.data.map((c) => [c.id, c.nama_kelas]));
   title = setRes.data.exam_title || 'Ujian Sekolah';
   if (room) {
    const found = rmRes.data.find((r) => r.id === room);
    if (!found) throw new Error('Ruang ujian tidak ditemukan. Pilih ruang yang valid.');
    roomName = found.nama_ruang;
   }
   students = stRes.data.filter((s) => !room || s.ruang_id === room).map((s) => ({
    id: s.id, number: s.no_id, name: s.nama_peserta, class_name: classMap.get(s.kelas_id) ?? '-'
   }));
  } catch (err) {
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
	<PrintBar back="/admin/rooms" title={`Daftar hadir · ${roomName}`} action={pdfPath ? 'Unduh PDF' : 'Cetak daftar hadir'}
  onPrint={pdfPath ? download : undefined} {downloading} disabled={loading || downloading || Boolean(errorMsg)} />
 {#if downloadError}<p role="alert" class="mx-auto max-w-5xl p-3 text-[var(--status-danger)]">{downloadError}</p>{/if}

	<div class="sheet-viewport">
		<div class="sheet mx-auto my-6 max-w-[210mm] bg-white p-8 text-black shadow-[var(--shadow-surface)] print:my-0 print:max-w-none print:p-0 print:shadow-none">
			{#if loading}
				<Spinner label="Menyiapkan daftar hadir..." />
			{:else if errorMsg}
				<p role="alert" class="t-body text-[var(--status-danger)]">{errorMsg}</p>
			{:else}
				<header class="border-b-2 border-slate-800 pb-3 text-center">
					{#if preview}
      <p class="text-sm font-bold text-slate-900">{preview.school}</p>
      {#if preview.address}<p class="text-xs text-slate-600">{preview.address}</p>{/if}
     {/if}
     <h2 class="text-base font-bold tracking-wide text-slate-900">DAFTAR HADIR PESERTA UJIAN</h2>
					<p class="mt-0.5 text-sm font-medium text-slate-700">{title}</p>
					<p class="mt-1 text-xs text-slate-600">Ruang: <strong class="text-slate-900">{roomName}</strong> · Terdaftar: <strong class="text-slate-900">{students.length}</strong> peserta</p>
				{#if preview}
       <p class="mt-1 text-xs text-slate-700">{preview.exam} · {preview.wave}</p>
       <p class="text-xs text-slate-700">{preview.schedule}</p>
      {/if}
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
								<td class="tabular border border-slate-400 px-2 py-2">{s.number}</td>
								<td class="border border-slate-400 px-2 py-2 font-medium text-slate-900">{s.name}</td>
								<td class="border border-slate-400 px-2 py-2">{s.class_name}</td>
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
