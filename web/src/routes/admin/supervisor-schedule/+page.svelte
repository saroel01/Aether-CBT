<script lang="ts">
 import { onMount, onDestroy } from 'svelte';
 import { apiRequest } from '#lib/api/client.js';
 import { normalizeSchoolTimezone, saveSchedulePiket, schedulePDF, type SchoolSchedule, type MatrixRow, type MatrixCell, type SchoolPiket } from '#lib/api/school.js';
 import { getErrorMessage } from '#lib/utils/errors.js';
 import { toastState } from '#lib/stores/toast.svelte.js';
 import Button from '#lib/components/ui/Button.svelte';
 import LinkButton from '#lib/components/ui/LinkButton.svelte';
 import Icon from '#lib/components/ui/Icon.svelte';
 import Select from '#lib/components/ui/Select.svelte';
 import Input from '#lib/components/ui/Input.svelte';
 import Spinner from '#lib/components/ui/Spinner.svelte';
 import Modal from '#lib/components/ui/Modal.svelte';
 import LoadIssue from '#lib/components/admin/LoadIssue.svelte';

 const zones = [
  { value: 'Asia/Jakarta', label: 'WIB' },
  { value: 'Asia/Makassar', label: 'WITA' },
  { value: 'Asia/Jayapura', label: 'WIT' }
 ];
 let from = $state('');
 let to = $state('');
 let zone = $state<string>('');
 let zoneInitialized = $state(false);
 let desired = $derived(new URLSearchParams({ from, to, ...(zone ? { zone } : {}) }).toString());
 let applied = $state('');
 let busy = $state(false);
 let loading = $state(true);
 let loadError = $state('');
 let error = $state('');
 let confirm = $state(false);
 let signed = $state(false);
 let preview = $state('');
 let data = $state<SchoolSchedule>();
 let active = true;

 // Optional standalone Piket editor modal state.
 let piketModalOpen = $state(false);
 let piketSaving = $state(false);
 let piketError = $state('');
 let piketSession = $state<MatrixRow | null>(null);
 let piketTeacher1 = $state(0);
 let piketTeacher2 = $state(0);

 let current = $derived(applied === desired);
 let matrix = $derived(data?.matrix);
 let panels = $derived(matrix?.panels ?? []);
 let missingEntries = $derived(matrix?.missing_entries ?? []);
 let replacement = $derived(Boolean(data?.duties.some(d => d.needs_replacement) || Object.values(data?.piket ?? {}).some(p => p.needs_replacement)));
 let canPrint = $derived(Boolean(current && !replacement && data?.school.name && !data.school.outdated && panels.length));
 let activeZone = $derived(normalizeSchoolTimezone(zone || data?.school.timezone));
 let dayFmt = $derived(new Intl.DateTimeFormat('id-ID', { timeZone: activeZone, weekday: 'long', day: 'numeric', month: 'short', year: 'numeric' }));
 let fullDayFmt = $derived(new Intl.DateTimeFormat('id-ID', { timeZone: activeZone, weekday: 'long', day: 'numeric', month: 'long', year: 'numeric' }));
 let clockFmt = $derived(new Intl.DateTimeFormat('id-ID', { timeZone: activeZone, hour: '2-digit', minute: '2-digit', hourCycle: 'h23' }));
 let zoneLabel = $derived(zones.find(z => z.value === activeZone)?.label ?? 'WIB');

 function clockSpan(start: string, end: string) {
  const a = new Date(start), b = new Date(end);
  return clockFmt.format(a) + '–' + clockFmt.format(b);
 }
 function cellLabel(display: string | undefined, code: string, name: string) {
  if (display) return display;
  if (code) return code;
  return name ? '(?)' : '';
 }
 function dayRowSpan(rows: MatrixRow[], idx: number): number {
  if (idx > 0 && rows[idx - 1]!.date === rows[idx]!.date) return 0;
  let span = 1;
  while (idx + span < rows.length && rows[idx + span]!.date === rows[idx]!.date) span++;
  return span;
 }
 function sameCell(a: MatrixCell | null | undefined, b: MatrixCell | null | undefined): boolean {
  if (!a || !b) return false;
  return (a.first_id ?? 0) === (b.first_id ?? 0) && (a.second_id ?? 0) === (b.second_id ?? 0) &&
   a.first === b.first && a.first_code === b.first_code && (a.first_display ?? '') === (b.first_display ?? '') &&
   a.second === b.second && a.second_code === b.second_code && (a.second_display ?? '') === (b.second_display ?? '');
 }
 function roomRowSpan(rows: MatrixRow[], rowIdx: number, colIdx: number): number {
  const cur = rows[rowIdx]!.cells[colIdx];
  if (!cur) return 1;
  if (rowIdx > 0 && rows[rowIdx - 1]!.date === rows[rowIdx]!.date && sameCell(rows[rowIdx - 1]!.cells[colIdx], cur)) return 0;
  let span = 1;
  while (rowIdx + span < rows.length && rows[rowIdx + span]!.date === rows[rowIdx]!.date && sameCell(rows[rowIdx + span]!.cells[colIdx], cur)) span++;
  return span;
 }
 function samePiket(a: SchoolPiket | null | undefined, b: SchoolPiket | null | undefined): boolean {
  if (!a || !b) return false;
  return (a.teacher1_id ?? 0) === (b.teacher1_id ?? 0) && (a.teacher2_id ?? 0) === (b.teacher2_id ?? 0) &&
   a.first === b.first && a.first_code === b.first_code && (a.first_display ?? '') === (b.first_display ?? '') &&
   a.second === b.second && a.second_code === b.second_code && (a.second_display ?? '') === (b.second_display ?? '');
 }
 function piketRowSpan(rows: MatrixRow[], rowIdx: number): number {
  const cur = rows[rowIdx]!.piket;
  if (!cur || (!cur.first && !cur.second)) return 1;
  if (rowIdx > 0 && rows[rowIdx - 1]!.date === rows[rowIdx]!.date && samePiket(rows[rowIdx - 1]!.piket, cur)) return 0;
  let span = 1;
  while (rowIdx + span < rows.length && rows[rowIdx + span]!.date === rows[rowIdx]!.date && samePiket(rows[rowIdx + span]!.piket, cur)) span++;
  return span;
 }
 function piketOptions(otherId: number) {
  return [
   { value: 0, label: '— Kosong —' },
   ...(data?.teachers ?? []).map(t => ({
    value: t.id,
    label: (t.code ? '[' + t.code + '] ' : '') + t.name,
    disabled: otherId > 0 && t.id === otherId
   }))
  ];
 }
 function openPiket(row: MatrixRow) {
  piketSession = row;
  piketTeacher1 = row.piket?.teacher1_id ?? 0;
  piketTeacher2 = row.piket?.teacher2_id ?? 0;
  piketError = '';
  piketModalOpen = true;
 }
 async function submitPiket(e: SubmitEvent) {
  e.preventDefault();
  if (!piketSession || piketSaving) return;
  piketSaving = true;
  piketError = '';
  try {
   await saveSchedulePiket(piketSession.session, piketTeacher1, piketTeacher2);
   piketModalOpen = false;
   toastState.success('Penugasan piket diperbarui.');
   await load();
  } catch (err) {
   piketError = getErrorMessage(err, 'Gagal menyimpan petugas piket.');
  } finally {
   piketSaving = false;
  }
 }
 function clear() {
  if (preview) URL.revokeObjectURL(preview);
  preview = ''; error = ''; signed = false; confirm = false;
 }
 async function load() {
  loading = true; loadError = ''; data = undefined; clear();
  const reqQuery = desired;
  applied = reqQuery;
  try {
   const res = (await apiRequest<SchoolSchedule>('/admin/supervisor-schedule?' + reqQuery)).data;
   data = res;
   if (!zoneInitialized) {
    zone = normalizeSchoolTimezone(res.school.timezone);
    zoneInitialized = true;
    applied = new URLSearchParams({ from, to, zone }).toString();
   }
  }
  catch (e) { loadError = getErrorMessage(e, 'Jadwal gagal dimuat.'); }
  finally { loading = false; }
 }
 async function prepare(withImages: boolean) {
  if (!data || !canPrint || busy) return;
  clear(); busy = true;
  try {
   const bin = await schedulePDF(applied, data.revision, withImages);
   if (active) { preview = URL.createObjectURL(bin); signed = withImages; }
  } catch (e) { error = getErrorMessage(e, 'PDF gagal dibuat.'); }
  finally { busy = false; }
 }
 onMount(() => { void load(); });
 onDestroy(() => { active = false; clear(); });
</script>

<svelte:head><title>Cetak jadwal pengawas | Aether CBT</title></svelte:head>
<div class="flex min-w-0 flex-col gap-5">
 <header class="flex flex-wrap items-center justify-between gap-3">
  <h1 class="t-section">Cetak jadwal pengawas</h1>
  <LinkButton href="/admin/staffing" variant="secondary"><Icon name="arrow-left" size={16} />Penugasan</LinkButton>
 </header>
 <form class="filters" onsubmit={e => { e.preventDefault(); void load(); }}>
  <Input label="Dari tanggal" type="date" bind:value={from} max={to || undefined} disabled={busy || loading} />
  <Input label="Sampai tanggal" type="date" bind:value={to} min={from || undefined} disabled={busy || loading} />
  <Select label="Zona waktu" options={zones} value={activeZone} onchange={v => { zone = String(v); zoneInitialized = true; }} disabled={busy || loading} />
  <Button type="submit" variant="secondary" disabled={busy || loading}><Icon name="refresh" size={15} />{current ? 'Muat ulang' : 'Tampilkan'}</Button>
 </form>
 {#if loading}
  <Spinner label="Memuat jadwal…" />
 {:else if loadError}
  <LoadIssue message={loadError} retry={load} />
 {:else if data && current}
  {@const profile = data.school}
  {#if !panels.length}
   <div class="panel space-y-3 py-12 text-center">
    <h2>Belum ada jadwal yang diterbitkan{from || to ? ' pada periode ini' : ''}.</h2>
    {#if from || to}
     <Button variant="secondary" onclick={() => { from = ''; to = ''; void load(); }}>Semua tanggal</Button>
    {:else}
     <LinkButton href="/admin/staffing">Atur penugasan</LinkButton>
    {/if}
   </div>
  {:else}
   <section class="panel">
    <div class="flex flex-wrap items-center justify-between gap-4">
     <div class="min-w-0 flex-1 basis-56">
      <h2 class="wrap-anywhere">{profile.name || 'Nama sekolah belum diisi'}</h2>
      <p class="note mt-1">
       {matrix?.day_count ?? 0} hari · {matrix?.room_count ?? 0} ruang · {data.duties.length} penugasan · A4 mendatar
       {#if panels.length > 1} · {panels.length} panel ruang{/if}
      </p>
     </div>
     {#if canPrint && !preview}
      <div class="flex flex-wrap gap-2">
       <Button variant={data.can_sign ? 'secondary' : 'primary'} disabled={busy} onclick={() => prepare(false)}>
        <Icon name="file-text" size={16} />PDF tanpa tanda tangan
       </Button>
       {#if data.can_sign}
        <Button disabled={busy} onclick={() => confirm = true}>
         <Icon name="signature" size={16} />PDF bertanda tangan
        </Button>
       {/if}
      </div>
     {/if}
    </div>
    {#if replacement}
     <p role="alert" class="mt-3 text-[var(--status-danger)]">Ada pengawas atau petugas piket yang tidak aktif.
      <a href="/admin/staffing" class="underline underline-offset-4">Ganti sebelum mencetak jadwal.</a>
     </p>
    {:else if !canPrint || !data.can_sign}
     <p class="note mt-3">
      {#if profile.outdated || !profile.name}Perbarui identitas sebelum mencetak.
      {:else}Untuk menambahkan tanda tangan, lengkapi nama, kedua tanda tangan, dan stempel.{/if}
      <a href="/admin/school-profile" class="font-medium text-[var(--accent)] underline underline-offset-4">Profil sekolah</a>
     </p>
    {/if}
    {#if missingEntries.length > 0}
     <p role="status" class="mt-3 rounded-lg border border-[var(--status-warning)]/40 bg-[var(--bg-subtle)] px-3 py-2 text-sm text-[var(--status-warning)]">
      <strong>Kode pengawas belum diatur ({missingEntries.length}):</strong>
      {missingEntries.map(m => m.marker + ' ' + m.name).join(' · ')}.
      Sel terkait memakai penanda bernomor dan tidak dibuatkan kode otomatis.
      <a href="/admin/staffing" class="font-medium underline underline-offset-4">Lengkapi di Akun guru</a>
     </p>
    {/if}
    {#if error}<p class="mt-3 text-[var(--status-danger)]" role="alert">{error}</p>{/if}
    {#if busy}<Spinner label="Menyiapkan PDF…" />{/if}
    {#if preview}
     <div class="mt-4 flex flex-wrap items-center gap-3 border-t border-[var(--border-default)] pt-4">
      <p role="status" class="mr-auto font-medium">{signed ? 'PDF dengan kedua tanda tangan dan stempel' : 'PDF tanpa tanda tangan'}</p>
      <Button variant="ghost" onclick={clear}>Ubah pilihan</Button>
      <LinkButton href={preview} rel="noopener" target="_blank" variant="secondary"><Icon name="printer" size={16} />Lihat dan cetak</LinkButton>
      <LinkButton href={preview} download={'jadwal-pengawas-' + data.duties[0]!.start.slice(0, 10) + (signed ? '-ttd' : '') + '.pdf'}><Icon name="download" size={16} />Unduh PDF</LinkButton>
     </div>
    {/if}
   </section>

   {#each panels as panel (panel.panel)}
    <section class="panel schedule">
     <header class="flex flex-wrap items-center justify-between gap-2 px-4 py-3 sm:px-5">
      <h2>{#if panel.panels > 1}Panel {panel.panel} dari {panel.panels} · {/if}{panel.room_range}</h2>
      <p class="note">Ruang sebagai kolom · Sesi sebagai baris</p>
     </header>
     <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
     <div class="matrix-scroll" role="region" aria-label={'Matriks jadwal ' + panel.room_range} tabindex="0">
      <table class="schedule-table" style:--room-count={panel.rooms.length}>
       <thead>
        <tr>
         <th rowspan="2" scope="col" class="w-no">No.</th>
         <th rowspan="2" scope="col" class="w-day">Hari / Tgl</th>
         <th rowspan="2" scope="col" class="w-time">Waktu</th>
         <th rowspan="2" scope="col" class="w-subj">Mata Pelajaran</th>
         <th colspan={panel.rooms.length} scope="colgroup" class="text-center">RUANG UJIAN</th>
         <th rowspan="2" scope="col" class="w-piket text-center">Piket</th>
        </tr>
        <tr>
         {#each panel.rooms as room (room.room_id)}
          <th scope="col" class="w-room text-center">{room.name}</th>
         {/each}
        </tr>
       </thead>
       <tbody>
        {#each panel.rows as row, rIdx (row.session)}
         {@const dSpan = dayRowSpan(panel.rows, rIdx)}
         {@const pSpan = piketRowSpan(panel.rows, rIdx)}
         <tr class:day-even={row.day_no % 2 === 0} class:day-break={dSpan > 0 && rIdx > 0}>
          {#if dSpan > 0}
           <td rowspan={dSpan} class="w-no text-center font-semibold">{row.day_no}</td>
           <td rowspan={dSpan} class="w-day font-medium">{dayFmt.format(new Date(row.date + 'T12:00:00+07:00'))}</td>
          {/if}
          <td class="w-time text-center tabular-nums">
           <span class="block whitespace-nowrap font-semibold">{clockSpan(row.start, row.end)}</span>
           <span class="note block whitespace-nowrap text-xs">{row.wave} · {zoneLabel}</span>
          </td>
          <td class="w-subj">
           <span class="block font-semibold">{row.subject || row.exam}</span>
           {#if !matrix?.common_exam && row.exam && row.exam.toLowerCase() !== row.subject.toLowerCase()}
            <span class="note block text-xs">{row.exam}</span>
           {/if}
          </td>
          {#each row.cells as cell, cIdx}
           {@const cSpan = roomRowSpan(panel.rows, rIdx, cIdx)}
           {#if cSpan > 0}
            <td rowspan={cSpan} class="text-center code-cell">
             {#if cell}
              <span class="code-line first" title={cell.first} class:missing={!cell.first_code}>{cellLabel(cell.first_display, cell.first_code, cell.first)}</span>
              {#if cell.second}<span class="code-line" title={cell.second} class:missing={!cell.second_code}>{cellLabel(cell.second_display, cell.second_code, cell.second)}</span>{/if}
              {#if cell.needs_replacement}<span class="block text-xs text-[var(--status-danger)]">Ganti</span>{/if}
             {:else}
              <span class="note" aria-hidden="true">—</span><span class="sr-only">Tidak ada penugasan</span>
             {/if}
            </td>
           {/if}
          {/each}
          {#if pSpan > 0}
           <td rowspan={pSpan} class="text-center code-cell">
            {#if row.piket}
             <span class="code-line first" title={row.piket.first} class:missing={!row.piket.first_code}>{cellLabel(row.piket.first_display, row.piket.first_code, row.piket.first)}</span>
             {#if row.piket.second}
              <span class="code-line" title={row.piket.second} class:missing={!row.piket.second_code}>{cellLabel(row.piket.second_display, row.piket.second_code, row.piket.second)}</span>
             {/if}
            {:else}
             <span class="note">—</span>
            {/if}
            {#if panel.panel === 1}
             <button type="button" class="piket-btn" onclick={() => openPiket(row)}>
              {row.piket ? 'Ubah' : 'Atur'}
             </button>
            {/if}
           </td>
          {/if}
         </tr>
        {/each}
       </tbody>
      </table>
     </div>
    </section>
   {/each}

   {#if matrix && (matrix.legend.length > 0 || missingEntries.length > 0)}
    <section class="panel space-y-3">
     <div class="flex flex-wrap items-center justify-between gap-2">
      <h2>Legenda kode pengawas</h2>
      <p class="note">{matrix.legend.length} kode aktif dalam jadwal</p>
     </div>
     {#if matrix.legend.length > 0}
      <dl class="legend-grid">
       {#each matrix.legend as entry (entry.code + '::' + entry.name)}
        <div class="legend-item">
         <dt>{entry.code}</dt>
         <dd>{entry.name}{#if entry.disambiguated && entry.raw_code} <span class="note">(kode historis {entry.raw_code})</span>{/if}</dd>
        </div>
       {/each}
      </dl>
     {/if}
     {#if missingEntries.length > 0}
      <p class="note">Pengawas belum memiliki kode: {missingEntries.map(m => m.marker + ' ' + m.name).join(' · ')}</p>
     {/if}
    </section>
   {/if}

   <div class="grid gap-5 sm:grid-cols-2">
    <div><p class="note">Wakil kepala sekolah bidang kesiswaan</p><p class="font-medium wrap-anywhere">{profile.deputy_name || 'Belum diisi'}</p></div>
    <div><p class="note">Kepala sekolah</p><p class="font-medium wrap-anywhere">{profile.principal_name || 'Belum diisi'}</p></div>
   </div>
  {/if}
 {:else}
  <p class="note" role="status">Pilih Tampilkan untuk memuat jadwal.</p>
 {/if}
</div>

<Modal bind:open={piketModalOpen} title="Atur petugas piket (opsional)" size="sm" closeOnBackdrop={!piketSaving}>
 {#if piketSession}
  <form class="space-y-4" onsubmit={submitPiket}>
   <div class="text-sm">
    <p class="font-semibold">{piketSession.subject || piketSession.exam} · {piketSession.wave}</p>
    <p class="note">{fullDayFmt.format(new Date(piketSession.date + 'T12:00:00+07:00'))} · {clockSpan(piketSession.start, piketSession.end)} {zoneLabel}</p>
   </div>
   <Select label="Petugas piket 1" options={piketOptions(piketTeacher2)} bind:value={piketTeacher1} disabled={piketSaving} />
   <Select label="Petugas piket 2 (opsional)" options={piketOptions(piketTeacher1)} bind:value={piketTeacher2} disabled={piketSaving} />
   <p class="note">Piket adalah penugasan tersendiri dan tidak boleh merangkap mengawas ruang pada jam yang sama. Kosongkan keduanya bila tidak ada piket.</p>
   {#if piketError}<p role="alert" class="text-sm text-[var(--status-danger)]">{piketError}</p>{/if}
   <div class="flex flex-wrap justify-end gap-2">
    <Button variant="secondary" type="button" disabled={piketSaving} onclick={() => piketModalOpen = false}>Batal</Button>
    <Button type="submit" loading={piketSaving}>Simpan piket</Button>
   </div>
  </form>
 {/if}
</Modal>

<Modal bind:open={confirm} title="Buat PDF bertanda tangan?" size="md">
 {#if data && data.duties.length}
  <div class="space-y-3 wrap-anywhere">
   <p>{data.school.name} · {data.duties.length} penugasan</p>
   <p class="note">{fullDayFmt.format(new Date(data.duties[0]!.start))}{#if data.duties.at(-1)?.start.slice(0, 10) !== data.duties[0]!.start.slice(0, 10)} – {fullDayFmt.format(new Date(data.duties[data.duties.length - 1]!.start))}{/if}</p>
   <p>PDF ini akan memuat stempel sekolah dan gambar tanda tangan:</p>
   <dl>
    <dt class="note">Kepala sekolah</dt><dd class="font-medium">{data.school.principal_name}</dd>
    <dt class="note mt-2">Wakil kepala sekolah bidang kesiswaan</dt><dd class="font-medium">{data.school.deputy_name}</dd>
   </dl>
  </div>
 {/if}
 {#snippet footer()}
  <Button variant="secondary" onclick={() => confirm = false}>Batal</Button>
  <Button onclick={() => prepare(true)}>Gunakan dan buat PDF</Button>
 {/snippet}
</Modal>

<style>
 .filters { display:grid; gap:.85rem; align-items:end; grid-template-columns:minmax(0,1fr); }
 .filters :global(input) { min-width:0; color-scheme:light; }
 :global([data-theme='dark']) .filters :global(input) { color-scheme:dark; }
 @media (min-width:440px) { .filters { grid-template-columns:repeat(2,minmax(0,1fr)); } }
 @media (min-width:810px) { .filters { grid-template-columns:repeat(2,minmax(0,14rem)) 8rem auto; justify-content:start; } }
 .panel { padding:1.25rem; border:1px solid var(--border-default); border-radius:.875rem; background:var(--bg-surface); box-shadow:var(--shadow-card); min-width:0; }
 .schedule { padding:0; overflow:hidden; }
 h2 { font-size:1.05rem; font-weight:600; }
 .note { font-size:.875rem; color:var(--text-muted); }
 .matrix-scroll { position:relative; overflow-x:auto; max-width:100%; outline-offset:-3px; }
 .schedule-table { width:max-content; min-width:max(100%, calc(33rem + (var(--room-count, 6) * 4.5rem))); border-collapse:collapse; font-size:.82rem; text-align:left; }
 .schedule-table th, .schedule-table td { padding:.5rem .55rem; border:1px solid var(--border-default); vertical-align:middle; overflow-wrap:break-word; }
 .schedule-table thead th { background:var(--bg-subtle); color:var(--text-primary); font-weight:600; white-space:nowrap; }
 .w-no { min-width:2.75rem; width:2.75rem; text-align:center; white-space:nowrap; }
 .w-day { min-width:8.5rem; }
 .w-time { min-width:7.25rem; text-align:center; }
 .w-subj { min-width:10rem; }
 .w-room { min-width:4.4rem; white-space:nowrap; }
 .w-piket { min-width:4.8rem; }
 .day-even td { background:color-mix(in srgb, var(--bg-subtle) 45%, transparent); }
 .day-break td { border-top:2px solid var(--border-strong, var(--text-muted)); }
 .code-cell { font-family:ui-monospace,SFMono-Regular,Menlo,monospace; }
 .code-line { display:block; line-height:1.3; font-size:.8rem; }
 .code-line.first { font-weight:700; }
 .code-line.missing { color:var(--status-warning); font-weight:700; }
 .piket-btn { margin-top:.25rem; display:inline-block; padding:.1rem .35rem; font-family:inherit; font-size:.7rem; border:1px solid var(--border-default); border-radius:.35rem; color:var(--text-secondary); background:var(--bg-surface); cursor:pointer; }
 .piket-btn:hover { border-color:var(--accent); color:var(--accent); }
 .legend-grid { display:grid; gap:.5rem; grid-template-columns:repeat(auto-fill,minmax(min(100%,15.5rem),1fr)); }
 .legend-item { display:grid; grid-template-columns:3.5rem minmax(0,1fr); border:1px solid var(--border-default); border-radius:.5rem; overflow:hidden; font-size:.82rem; }
 .legend-item dt { background:var(--bg-subtle); font-family:ui-monospace,SFMono-Regular,Menlo,monospace; font-weight:700; padding:.4rem .5rem; text-align:center; border-right:1px solid var(--border-default); }
 .legend-item dd { padding:.4rem .6rem; overflow-wrap:anywhere; }
</style>
