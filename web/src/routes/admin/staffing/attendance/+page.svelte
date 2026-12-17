<script lang="ts">
 import { onMount } from 'svelte';
 import { apiDownloadBlob, apiRequest } from '#lib/api/client.js';
 import { dutyTime, dutyTitle } from '#lib/types/staffing.js';
 import { getErrorMessage } from '#lib/utils/errors.js';
 import { schoolZoneLabel } from '#lib/utils/format.js';
 import { labels, reportQuery, teacherDetails, type AttendanceReport, type AttendanceRole, type AttendanceSlot } from '#lib/utils/proctorAttendance.js';
 import ProctorAttendance from '#lib/components/staffing/ProctorAttendance.svelte';
 import PageWindow from '#lib/components/admin/PageWindow.svelte';
 import LoadIssue from '#lib/components/admin/LoadIssue.svelte';
 import Button from '#lib/components/ui/Button.svelte';
 import EmptyState from '#lib/components/ui/EmptyState.svelte';
 import Icon from '#lib/components/ui/Icon.svelte';
 import Input from '#lib/components/ui/Input.svelte';
 import LinkButton from '#lib/components/ui/LinkButton.svelte';
 import Modal from '#lib/components/ui/Modal.svelte';
 import Spinner from '#lib/components/ui/Spinner.svelte';
 import StatusBadge from '#lib/components/ui/StatusBadge.svelte';

 const endpoint = '/admin/proctor-attendance/report';
 let from = $state('');
 let to = $state('');
 let selected = $state<number[]>([]);
 let waves = $state<AttendanceSlot[]>([]);
 let report = $state<AttendanceReport>();
 let role = $state<AttendanceRole>('room');
 let applied = $state('');
 let loading = $state(false);
 let downloading = $state(false);
 let error = $state('');
 let downloadError = $state('');
 let expanded = $state<number>();
 let editing = $state<AttendanceSlot>();
 let saving = $state(false);
 let recent = $state<AttendanceSlot>();

 const desired = $derived(reportQuery(from, to, selected));
 const current = $derived(desired === applied);
 const locked = $derived(loading || downloading || saving);
 const teachers = $derived(report?.[role] ?? []);
 const remote = $derived(report?.slots.some(slot => slot.remote));
 const outstanding = $derived(report && [...report.room, ...report.piket].some(t => t.unfilled));
 const invalid = $derived(!!from && !!to && from > to);
 const canPrint = $derived(!locked && current && !error && !!report?.slots.length);

 function description(slot: AttendanceSlot) {
  return dutyTitle({ subject: slot.subject, exam_name: slot.exam, wave: slot.wave });
 }
 function timing(slot: AttendanceSlot) {
  if (!report) return '';
  const zone = report.timezone;
  const day = new Intl.DateTimeFormat('id-ID', { day:'numeric', month:'short', year:'numeric', timeZone:zone });
  const span = dutyTime({ start_at:slot.start, end_at:slot.end }, zone);
  return day.format(new Date(slot.start)) + ' · ' + span + ' ' + schoolZoneLabel(zone);
 }
 async function load(updated?: AttendanceSlot) {
  if (locked || invalid) return;
  loading = true;
  recent = undefined;
  error = downloadError = '';
  const query = desired;
  try {
   const { data } = await apiRequest<AttendanceReport>(endpoint + query);
   if (!query) waves = [...new Map(data.slots.map(slot => [slot.session_id, slot])).values()];
   if (applied !== query) expanded = undefined;
   applied = query;
   report = data;
   recent = updated;
  } catch (err) {
   error = getErrorMessage(err);
   report = undefined;
  } finally { loading = false; }
 }
 async function download() {
  if (!canPrint) return;
  downloading = true;
  downloadError = '';
  try {
   await apiDownloadBlob(endpoint + '.pdf' + applied, 'Rekap kehadiran pengawas.pdf', {contentType:'application/pdf'});
  } catch (err) {
   downloadError = getErrorMessage(err);
  } finally { downloading = false; }
 }
 function reset() {
  from = to = '';
  selected = [];
  void load();
 }
 function saved() {
  const slot = editing;
  editing = undefined;
  saving = false;
  void load(slot);
 }
 onMount(() => { void load(); });
</script>

<svelte:head><title>Rekap kehadiran pengawas | Aether CBT</title></svelte:head>

<div class="space-y-5">
 <div class="space-y-2">
  <LinkButton href="/admin/staffing" variant="ghost" size="sm" class="-ml-3"><Icon name="arrow-left" size={16}/>Jadwal pengawas</LinkButton>
  <div class="flex flex-wrap items-center justify-between gap-3">
   <div class="space-y-1">
    <h1 class="t-section">Rekap kehadiran pengawas</h1>
    <p class="t-sm text-[var(--text-secondary)]">Gelombang yang telah berakhir{report ? ' · ' + schoolZoneLabel(report.timezone) : ''}</p>
   </div>
   <Button onclick={download} loading={downloading} disabled={!canPrint}><Icon name="download" size={16}/>Unduh PDF</Button>
  </div>
  {#if downloadError}<p role="alert" class="t-sm text-[var(--status-danger)]">{downloadError}</p>{/if}
 </div>

 <form class="panel space-y-3 p-4" onsubmit={e => {e.preventDefault(); void load();}}>
  <div class="filters">
   <Input type="date" label="Dari tanggal" disabled={locked} bind:value={from} />
   <Input type="date" label="Sampai tanggal" disabled={locked} bind:value={to} />
   <div class="flex flex-wrap items-center gap-2">
    <Button type="submit" variant="secondary" loading={loading} disabled={locked || invalid}>Terapkan</Button>
    {#if desired}<Button variant="ghost" disabled={locked} onclick={reset}>Atur ulang</Button>{/if}
   </div>
  </div>
  {#if invalid}<p role="alert" class="t-sm text-[var(--status-danger)]">Tanggal akhir mendahului tanggal awal.</p>{/if}
  {#if waves.length > 1}
   <details>
    <summary class="t-sm cursor-pointer font-medium">{selected.length ? selected.length + ' gelombang dipilih' : 'Semua gelombang'}</summary>
    <div class="mt-2 max-h-56 space-y-1 overflow-auto">
     {#each waves as wave (wave.session_id)}
      <label class="flex cursor-pointer gap-3 py-2">
       <input type="checkbox" class="mt-1 size-4 shrink-0 accent-[var(--accent)]" bind:group={selected} value={wave.session_id} disabled={locked}/>
       <span class="t-sm">{description(wave)} <span class="text-[var(--text-secondary)]">· {timing(wave)}</span></span>
      </label>
     {/each}
    </div>
   </details>
  {/if}
 </form>

 {#if error}
  <LoadIssue message={error} retry={() => void load()} />
 {:else if !report}
  <Spinner label="Memuat rekap…" />
 {:else if !current}
  <p role="status" class="t-sm text-[var(--text-secondary)]">Terapkan pilihan untuk melihat rekap.</p>
 {:else if !report.slots.length}
  <EmptyState icon="calendar" title="Belum ada tugas pada gelombang yang telah berakhir" />
 {:else}
  {#if remote || outstanding}
   <p role="status" class="t-sm rounded-xl bg-[var(--status-warning-soft)] px-4 py-3 text-[var(--status-warning)]">
    <strong>Sementara.</strong>
    {#if remote}Kehadiran gelombang yang dialihkan dicatat di server pelaksana.{/if}
    {#if outstanding}Masih ada kehadiran yang belum diisi.{/if}
   </p>
  {/if}
  <div role="group" aria-label="Jenis tugas" class="tabs">
   <button aria-pressed={role === 'room'} onclick={() => {role = 'room'; expanded = undefined;}}>Pengawas ruang</button>
   <button aria-pressed={role === 'piket'} onclick={() => {role = 'piket'; expanded = undefined;}}>Piket</button>
  </div>
  {#if teachers.length}
   <div class="panel" aria-busy={loading}>
    {#key role + applied}
     <PageWindow items={teachers} unit="guru" placeholder="Cari nama atau kode guru" searchText={t => [t.name, t.code].join(' ')}>
      {#snippet children(list)}
       <table class="t-sm w-full border-collapse text-left tabular">
        <thead><tr>
         <th>Nama guru</th><th>Tugas</th><th>Hadir</th><th>Tidak hadir</th><th>Belum diisi</th><th><span class="sr-only">Rincian</span></th>
        </tr></thead>
        <tbody>
         {#each list as teacher (teacher.teacher_id)}
          {@const open = expanded === teacher.teacher_id}
          <tr>
           <td>{teacher.name} {#if teacher.code}<span class="font-normal text-[var(--text-secondary)]">({teacher.code})</span>{/if}</td>
           <td data-label="Tugas">{teacher.total}</td>
           <td data-label="Hadir">{teacher.present}</td>
           <td data-label="Tidak hadir">{teacher.absent}</td>
           <td data-label="Belum diisi">
            {#if teacher.unfilled}<StatusBadge tone="warning">{teacher.unfilled}</StatusBadge>{:else}0{/if}
           </td>
           <td class="text-right">
            <Button size="sm" variant="secondary" aria-expanded={open} aria-label={'Rincian ' + teacher.name}
             onclick={() => expanded = open ? undefined : teacher.teacher_id}>
             Rincian <Icon name="chevron-down" size={16} class={open ? 'rotate-180' : ''} />
            </Button>
           </td>
          </tr>
          {#if open}
           <tr class="bg-[var(--bg-subtle)]"><td colspan="6">
            <ul class="divide-y divide-[var(--border-default)]">
             {#each teacherDetails(report?.slots ?? [], role, teacher.teacher_id) as {slot, row}}
              <li class="flex flex-wrap items-center justify-between gap-3 py-3 font-normal">
               <div class="space-y-1">
                <p class="font-semibold">{description(slot)}{slot.role === 'room' ? ' · ' + slot.room : ''}</p>
                <p class="text-[var(--text-secondary)]">{timing(slot)}</p>
                {#if row.recorded_room}<p class="text-[var(--text-secondary)]">Dicatat di {row.recorded_room}</p>{/if}
               </div>
               <div class="flex items-center gap-3">
                {#if slot.remote}
                 <span>Di server pelaksana</span>
                {:else}
                 {#if recent?.session_id === slot.session_id && recent.role === slot.role && recent.room_id === slot.room_id && !row.historical}
                  <span role="status" class="t-sm text-[var(--status-success)]">Tersimpan</span>
                 {/if}
                 <StatusBadge tone={row.status === 'present' ? 'success' : row.status === 'absent' ? 'danger' : 'warning'}>{labels[row.status]}</StatusBadge>
                 {#if row.historical}
                  <span>Sebelum pergantian</span>
                 {:else if slot.editable}
                  <Button size="sm" variant="secondary" disabled={locked} onclick={() => editing = slot}>{row.status === 'unfilled' ? 'Isi' : 'Ubah'}</Button>
                 {/if}
                {/if}
               </div>
              </li>
             {/each}
            </ul>
           </td></tr>
          {/if}
         {/each}
        </tbody>
       </table>
      {/snippet}
     </PageWindow>
    {/key}
   </div>
  {:else}
   <EmptyState icon="users" title={role === 'piket' ? 'Tidak ada petugas piket' : 'Tidak ada pengawas ruang'} />
  {/if}
 {/if}
</div>

{#if editing}
 <Modal open title={editing.role === 'room' ? 'Kehadiran pengawas' : 'Kehadiran piket'} closeOnBackdrop={!saving} onclose={() => editing = undefined}>
  <div class="space-y-5">
   <div class="space-y-1">
    <p class="font-semibold">{description(editing)}{editing.role === 'room' ? ' · ' + editing.room : ''}</p>
    <p class="t-sm text-[var(--text-secondary)]">{timing(editing)}</p>
   </div>
   <ProctorAttendance session={editing.session_id} adminSlot={editing} {saved} bind:busy={saving} />
  </div>
 </Modal>
{/if}

<style>
 .panel { background:var(--bg-surface); border:1px solid var(--border-default); border-radius:.875rem; overflow:hidden; }
 .filters { display:flex; align-items:end; flex-wrap:wrap; gap:1rem; }
 .filters > :global(div) { flex:1 1 11rem; min-width:0; }
 .tabs { display:flex; flex-wrap:wrap; gap:1.25rem; border-bottom:1px solid var(--border-default); }
 .tabs button { padding-block:.75rem; font-weight:500; color:var(--text-secondary); border-bottom:2px solid transparent; }
 .tabs button[aria-pressed=true] { color:var(--accent); border-color:currentColor; }
 th, td { padding-block:.75rem; }
 tbody tr + tr { border-top:1px solid var(--border-default); }
</style>
