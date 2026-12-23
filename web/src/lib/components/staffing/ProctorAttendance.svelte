<script lang="ts">
 import { onMount } from 'svelte';
 import { apiRequest } from '#lib/api/client.js';
 import { ApiError, getErrorMessage } from '#lib/utils/errors.js';
 import { attendanceChanges, attendanceURL, labels, type AttendanceSlot, type Mark } from '#lib/utils/proctorAttendance.js';
 import { latestStaffingRequest } from '#lib/utils/staffingSuggestion.js';
 import Icon from '../ui/Icon.svelte';
 import Button from '../ui/Button.svelte';

 // Mounted once per selected wave/room. No relation to signatures or student attendance.
 let { session, adminSlot, saved, busy = $bindable(false), locked = false }: {
  session: number;
  adminSlot?: AttendanceSlot;
  saved?: () => void;
  busy?: boolean;
  locked?: boolean;
 } = $props();
 const endpoint = $derived(attendanceURL(session, adminSlot));
 const request = latestStaffingRequest();
 let slot = $state<AttendanceSlot>();
 let draft = $state<Partial<Record<number, Mark>>>({});
 let issue = $state('');
 let stale = $state(false);
 let recorded = $state(false);
 let loading = $state(false);
 const changes = $derived(slot ? attendanceChanges(slot, draft) : []);
 const options = ['present', 'absent'] as const;
 // In the supervisor room a fully recorded slot folds to one line, so students stay in view.
 let editing = $state(false);
 const folded = $derived(!adminSlot && !editing && !issue && !changes.length && !!slot && !slot.remote &&
  slot.rows.length > 0 && slot.rows.every(row => row.status !== 'unfilled'));

 async function load(quiet = false) {
  if (busy || loading || (quiet && (changes.length || issue || locked))) return;
  const id = request.begin();
  loading = true;
  try {
   const { data } = await apiRequest<AttendanceSlot>(endpoint);
   if (!request.isCurrent(id) || (quiet && changes.length)) return;
   if (data.revision !== slot?.revision) recorded = false;
   slot = data;
   draft = {};
   issue = '';
   stale = false;
  } catch (err) {
   if (request.isCurrent(id) && !quiet) issue = getErrorMessage(err);
  } finally {
   if (request.isCurrent(id)) loading = false;
  }
 }

 async function save() {
  if (!slot || !changes.length || busy || stale || locked) return;
  const { session_id, room_id, role, revision } = slot;
  const id = request.begin();
  loading = false;
  busy = true;
  try {
   const { data } = await apiRequest<AttendanceSlot>(endpoint, {
    method: 'PUT', body: { session_id, room_id: room_id ?? 0, role, revision, changes }
   });
   if (!request.isCurrent(id)) return;
   slot = data;
   draft = {};
   issue = '';
   recorded = true;
   editing = false;
   saved?.();
  } catch (err) {
   if (!request.isCurrent(id)) return;
   stale = err instanceof ApiError && [403, 404, 409].includes(err.status);
   issue = err instanceof ApiError && err.status === 409
    ? 'Data sudah berubah. Muat ulang sebelum mengisi kembali.' : getErrorMessage(err);
  } finally {
   if (request.isCurrent(id)) busy = false;
  }
 }

 onMount(() => {
  void load();
  const timer = adminSlot ? undefined : setInterval(() => {
   if (!document.hidden && slot) void load(true);
  }, 30000);
  return () => { clearInterval(timer); request.invalidate(); busy = false; };
 });
</script>

{#if folded && slot}
<section aria-label="Kehadiran pengawas" class="summary">
 <p class="t-sm">
  <span class="font-semibold">Kehadiran pengawas:</span>
  {slot.rows.map(row => `${row.name} ${labels[row.status].toLowerCase()}`).join(', ')}
  {#if recorded}<span role="status" class="sr-only">Tersimpan</span>{/if}
 </p>
 {#if slot.editable}<Button size="sm" variant="ghost" onclick={() => (editing = true)}>Ubah</Button>{/if}
</section>
{:else}
<section aria-label="Kehadiran pengawas" class:embedded={adminSlot} class="attendance">
 <header>
  {#if !adminSlot}<h2 class="font-semibold">Kehadiran pengawas</h2>{/if}
  {#if slot?.editable && !slot.remote && slot.rows.length}
   <div class="flex flex-wrap items-center gap-2">
    {#if recorded && !changes.length}<span role="status" class="t-sm text-[var(--status-success)]">Tersimpan</span>{/if}
    <Button size="sm" disabled={!changes.length || stale || locked} loading={busy} onclick={save}>Simpan</Button>
   </div>
  {/if}
 </header>
 {#if issue}
  <div class="flex flex-wrap items-center gap-3">
   <p role="alert" class="t-sm text-[var(--status-danger)]">{issue}</p>
   {#if !slot || stale}
    <Button size="sm" variant="secondary" loading={loading} onclick={() => void load()}>Muat ulang</Button>
   {/if}
  </div>
 {:else if !slot}
  <p role="status" class="t-sm text-[var(--text-secondary)]">Memuat kehadiran…</p>
 {/if}
 {#if slot}
  {#if slot.remote}
   <p class="t-sm">Kehadiran dicatat di server pelaksana ujian.</p>
  {:else if !slot.rows.length}
   <p class="t-sm">Belum ada pengawas terjadwal.</p>
  {:else}
   <div class="roster">
    {#each slot.rows as row (row.teacher_id)}
     {@const selected = draft[row.teacher_id] ?? row.status}
     <div class="person" role="group" aria-label={row.name}>
      <div class="flex flex-wrap items-baseline gap-x-2">
       <span class="t-sm font-medium">{row.name}{row.code ? ' (' + row.code + ')' : ''}</span>
       {#if row.recorded_room && !draft[row.teacher_id]}<span class="t-dense text-[var(--text-secondary)]">Dicatat di {row.recorded_room}</span>{/if}
       {#if selected === 'unfilled' || !slot.editable || row.historical}
        <span class="t-dense text-[var(--text-secondary)]">{labels[selected]}</span>
       {/if}
      </div>
      {#if slot.editable && !row.historical}
       <div class="options">
        {#each options as status}
         <button type="button" class="t-sm" aria-pressed={selected === status}
          disabled={busy || stale || locked} onclick={() => { recorded = false; draft[row.teacher_id] = status; }}>
          {#if selected === status}<Icon name={status === 'present' ? 'check' : 'x'} size={15} />{/if}
          {labels[status]}
         </button>
        {/each}
       </div>
      {/if}
     </div>
    {/each}
   </div>
  {/if}
 {/if}
</section>
{/if}

<style>
 .summary { border:1px solid var(--border-default); border-radius:.875rem; background:var(--bg-surface); box-shadow:var(--shadow-card); padding:.75rem 1.25rem; display:flex; align-items:center; justify-content:space-between; gap:.75rem; overflow-wrap:anywhere; }
 .attendance { display:grid; grid-template-columns:minmax(0,1fr); gap: .75rem; container-type:inline-size; }
 .attendance:not(.embedded) { border:1px solid var(--border-default); border-radius:.875rem; background:var(--bg-surface); box-shadow:var(--shadow-card); padding:1.125rem 1.25rem; }
 header { display:flex; align-items:center; justify-content:space-between; gap:.5rem; flex-wrap:wrap; }
 .embedded header { order:2; justify-content:flex-end; }
 header:empty { display:none; }
 .roster { display:grid; gap:1rem; grid-template-columns: minmax(0,1fr); }
 .person { display:grid; gap:.5rem; min-width:0; overflow-wrap:anywhere; }
 .options { display:grid; grid-template-columns:1fr 1fr; background:var(--bg-subtle); border-radius:.625rem; padding:.25rem; gap:.25rem; }
 .options button { display:flex; align-items:center; justify-content:center; gap:.25rem; padding:.375rem; min-height:2.75rem; color:var(--text-secondary); font-weight:500; border-radius:.5rem; }
 .options button[aria-pressed=true] { color:var(--accent-fg); background:var(--accent); }
 @media (hover: hover) { .options button[aria-pressed=false]:hover { background:var(--bg-surface); } }
 .options button:disabled { opacity:.65; }
 @container (min-width: 38rem) {
  .roster { grid-template-columns: repeat(2,minmax(0,1fr)); }
 }
 @container (min-width: 60rem) {
  .person { display:flex; align-items:center; gap:1rem; }
  .person + .person { padding-left:1.5rem; border-left:1px solid var(--border-default); }
  .options { flex:none; min-width:14rem; }
 }
</style>
