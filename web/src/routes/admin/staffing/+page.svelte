<script lang="ts">
 import { loadSchoolTimezone } from '#lib/api/school.js';
 import { schoolZoneLabel, type SchoolTimezone } from '#lib/utils/format.js';
 import { onMount } from 'svelte';
 import { beforeNavigate } from '$app/navigation';
 import { apiRequest } from '#lib/api/client.js';
 import { getErrorMessage } from '#lib/utils/errors.js';
 import { latestStaffingRequest } from '#lib/utils/staffingSuggestion.js';
 import { toastState } from '#lib/stores/toast.svelte.js';
 import { dutyDate, dutyTime, dutyTitle, isOver, type Teacher, type Duty, type Timetable, type SuggestResponse } from '#lib/types/staffing.js';
 import StaffingChanges from '#lib/components/staffing/StaffingChanges.svelte';
 import PageWindow from '#lib/components/admin/PageWindow.svelte';
 import Button from '#lib/components/ui/Button.svelte';
 import LinkButton from '#lib/components/ui/LinkButton.svelte';
 import Icon from '#lib/components/ui/Icon.svelte';
 import Input from '#lib/components/ui/Input.svelte';
 import PasswordField from '#lib/components/ui/PasswordField.svelte';
 import Modal from '#lib/components/ui/Modal.svelte';
 import Select from '#lib/components/ui/Select.svelte';
 import EmptyState from '#lib/components/ui/EmptyState.svelte';
 import Spinner from '#lib/components/ui/Spinner.svelte';
 import StatusBadge from '#lib/components/ui/StatusBadge.svelte';

 let teachers = $state<Teacher[]>([]);
 let rooms = $state<Duty[]>([]);
 let session = $state(0);
 let now = $state(Date.now());
 let accounts = $state(typeof window !== 'undefined' && new URLSearchParams(window.location.search).get('tab') === 'guru');
 let revision = $state(0);
 let busy = $state(true);
 let saving = $state(false);
 let loadError = $state('');
 let issue = $state('');
 let reason = $state('');
 let formOpen = $state(false);
 let formIssue = $state('');
 let password = $state('');
 const blank = (): Teacher => ({id:0, name:'', username:'', code:'', version:0, active:true});
 let account = $state<Teacher>(blank());
 let original = $state('');

 // Read-only draft suggestion modal state (never auto-publishes or overwrites locked slots).
 let suggestOpen = $state(false);
 let suggestLoading = $state(false);
 let suggestError = $state('');
 let suggestion = $state<SuggestResponse | null>(null);
 let unavailableIds = $state<number[]>([]);
 const suggestionRequest = latestStaffingRequest();
 const canApplySuggestion = $derived(!suggestLoading && !!suggestion &&
  suggestion.summary.rooms_proposed > 0 && suggestion.summary.rooms_with_conflict === 0);

 const waves = $derived([...new Map(rooms.map(r => [r.session_id,r])).values()]);
 let zone = $state<SchoolTimezone>('Asia/Jakarta');
 const options = $derived(waves.map(r => ({value:r.session_id, label:dutyDate(r, zone) + ' · ' + dutyTime(r, zone) + ' ' + schoolZoneLabel(zone) + ' · ' + dutyTitle(r)})));
 const selected = $derived(rooms.filter(r => r.session_id === session));
 const wave = $derived(selected[0]);
 const published = $derived(selected.some(r => r.published_before || r.state === 'published'));
 const stale = $derived(published && selected.some(r => r.stale || r.state !== 'published'));
 const over = $derived(!!wave && isOver(wave,now));
 const filled = $derived(selected.filter(r => r.teacher1_id && r.teacher2_id).length);
 const taken = $derived(new Set(selected.flatMap(r => [r.teacher1_id,r.teacher2_id]).filter(Boolean)));
 const inactive = $derived(teachers.filter(t => !t.active && taken.has(t.id)));
 const missingCodeCount = $derived(teachers.filter(t => t.active && !t.code).length);
 const listings = $derived(selected.map(({id,scope,room_id,teacher1_id,teacher2_id}) => ({id,scope,room_id,teacher1_id,teacher2_id})));
 const changed = $derived(original !== '' && JSON.stringify(listings) !== original);
 const locked = $derived(saving || over);
 const pending = $derived(selected.some(r => r.state !== 'published' || r.stale));
 const activeTeachers = $derived(teachers.filter(t => t.active));

 const teacherNames = $derived.by(() => {
  const counts = new Map<string, number>();
  for (const t of teachers) counts.set(t.name, (counts.get(t.name) ?? 0) + 1);
  return counts;
 });
 function teacherOptions(id: number) {
  return [{value:0,label:'Pilih guru'}, ...teachers.filter(t => t.active || t.id === id).map(t => ({
   value:t.id,
   label:(t.code ? '[' + t.code + '] ' : '') + t.name + ((teacherNames.get(t.name) ?? 0) > 1 ? ' (' + t.username + ')' : '') + (t.active ? '' : ' · Nonaktif'),
   disabled: !t.active || (taken.has(t.id) && id !== t.id)
  }))];
 }
 function choose(value: number) {
  session = value;
  issue = reason = '';
  original = JSON.stringify(listings);
 }
 async function load() {
  busy = true;
  loadError = '';
  try {
   const [a,b,loadedZone] = await Promise.all([apiRequest<Timetable>('/admin/staffing'),apiRequest<Teacher[]>('/admin/teachers'),loadSchoolTimezone()]);
   revision++;
   zone = loadedZone;
   rooms = a.data.rooms;
   teachers = b.data;
   now = Date.parse(a.data.now);
   choose(waves.find(w => w.session_id === session)?.session_id ?? waves.find(w => !isOver(w,now))?.session_id ?? waves.at(-1)?.session_id ?? 0);
  } catch(e) { loadError = getErrorMessage(e); }
  finally { busy = false; }
 }
 async function save(publish: boolean) {
  if (saving || over) return;
  issue = '';
  saving = true;
  try {
   await apiRequest('/admin/staffing', {method:'PUT',body:{session_id:session,publish,rooms:listings,reason}});
   toastState.success(publish ? 'Jadwal terbit di akun guru.' : 'Draf jadwal tersimpan.');
   original = '';
   await load();
  } catch(e) { issue = getErrorMessage(e); }
  finally { saving = false; }
 }
 function edit(t?: Teacher) {
  account = t ? {...t} : blank();
  formIssue = password = '';
  formOpen = true;
 }
 async function saveAccount(event: SubmitEvent) {
  event.preventDefault();
  if (saving) return;
  saving = true;
  formIssue = '';
  const cleanCode = account.code.trim().toUpperCase();
  try {
   await apiRequest('/admin/teachers' + (account.id ? '/' + account.id : ''), {
    method:account.id ? 'PUT' : 'POST',body:{...account,code:cleanCode,password}
   });
   password = '';
   formOpen = false;
   toastState.success('Akun guru tersimpan.');
   teachers = (await apiRequest<Teacher[]>('/admin/teachers')).data;
  } catch(e) {
   if (formOpen) formIssue = getErrorMessage(e);
   else toastState.error('Akun sudah tersimpan. Muat ulang daftar guru.');
  } finally { saving = false; }
 }
 function invalidateSuggestion() {
  suggestionRequest.invalidate();
  suggestLoading = false;
  suggestError = '';
  suggestion = null;
 }
 function closeSuggestion() {
  suggestOpen = false;
  invalidateSuggestion();
 }
 function openSuggest() {
  invalidateSuggestion();
  unavailableIds = [];
  suggestOpen = true;
  void runSuggest();
 }
 function toggleUnavailable(id: number) {
  unavailableIds = unavailableIds.includes(id)
   ? unavailableIds.filter(x => x !== id)
   : [...unavailableIds, id];
  invalidateSuggestion();
 }
 async function runSuggest() {
  if (!session || suggestLoading) return;
  const request = suggestionRequest.begin();
  suggestion = null;
  suggestLoading = true;
  suggestError = '';
  try {
   const res = await apiRequest<SuggestResponse>('/admin/staffing/suggest', {
    method: 'POST',
    body: {
     session_id: session,
     unavailable_teacher_ids: unavailableIds,
     locked_rooms: listings
    }
   });
   if (suggestionRequest.isCurrent(request)) suggestion = res.data;
  } catch (e) {
   if (suggestionRequest.isCurrent(request)) suggestError = getErrorMessage(e, 'Gagal menghitung usulan draf.');
  } finally {
   if (suggestionRequest.isCurrent(request)) suggestLoading = false;
  }
 }
 function applySuggestionToDraft() {
  if (!suggestion || !canApplySuggestion) return;
  const byRoom = new Map(suggestion.rooms.map(r => [r.room_id, r]));
  for (const r of selected) {
   const prop = byRoom.get(r.room_id);
   if (!prop || prop.locked || !prop.proposed) continue;
   if (!prop.locked1 && prop.teacher1_id > 0) r.teacher1_id = prop.teacher1_id;
   if (!prop.locked2 && prop.teacher2_id > 0) r.teacher2_id = prop.teacher2_id;
  }
  closeSuggestion();
  toastState.success('Usulan diterapkan ke formulir. Periksa kembali lalu klik Simpan draf atau Terbitkan jadwal.');
 }
 beforeNavigate(({cancel}) => {
  if (changed && !window.confirm('Tinggalkan perubahan jadwal yang belum tersimpan?')) cancel();
 });
 onMount(() => { void load(); });
</script>

<svelte:head><title>Jadwal pengawas | Aether CBT</title></svelte:head>

<div class="space-y-5 [overflow-wrap:anywhere]">
 <div class="flex flex-wrap items-center justify-between gap-3">
  <h1 class="t-section">Jadwal pengawas</h1>
  <div class="flex flex-wrap items-center gap-2">
   <LinkButton variant="secondary" href="/admin/staffing/attendance"><Icon name="bar-chart" size={16} />Rekap kehadiran</LinkButton>
   <LinkButton variant="secondary" href="/admin/supervisor-schedule"><Icon name="file-text" size={16} />Cetak jadwal</LinkButton>
   <Button onclick={() => edit()} disabled={saving || busy || !!loadError}><Icon name="plus" size={16} />Tambah guru</Button>
  </div>
 </div>
 <div class="flex flex-wrap items-center gap-5 border-b border-[var(--border-default)]">
  <button class:current={!accounts} aria-pressed={!accounts} onclick={() => accounts=false}>Penugasan</button>
  <button class:current={accounts} aria-pressed={accounts} onclick={() => accounts=true}>
   Akun guru{#if missingCodeCount > 0} ({missingCodeCount} tanpa kode){/if}
  </button>
 </div>
 {#if !accounts}
  <StaffingChanges viewer="admin" {zone} {revision} refresh={load} locked={saving || busy || !!loadError} unsaved={changed} />
 {/if}
 {#if busy}
  <Spinner label="Memuat jadwal…" />
 {:else if loadError}
  <p role="alert" class="text-[var(--status-danger)]">{loadError}</p>
  <Button variant="secondary" onclick={() => void load()}>Coba lagi</Button>
 {:else if accounts}
  <LinkButton variant="secondary" href="/admin/teaching"><Icon name="book" size={16} />Tugas mengajar</LinkButton>
  {#if missingCodeCount > 0}
   <p class="rounded-xl border border-[var(--status-warning)]/35 bg-[var(--status-warning-soft,transparent)] px-4 py-3 text-sm text-[var(--status-warning)]">
    {missingCodeCount} akun guru aktif belum memiliki kode pengawas. Lengkapi kode (2–4 huruf/angka kapital) agar jadwal resmi cetak menampilkan kode yang jelas.
   </p>
  {/if}
  {#if teachers.length}
   <PageWindow items={teachers} unit="guru" placeholder="Cari nama, kode, atau akun guru" searchText={(t) => [t.name,t.code,t.username].join(' ')}>
    {#snippet children(list)}
     <div class="panel">
      {#each list as t (t.id)}
       <div class="flex flex-wrap items-center gap-3 border-b border-[var(--border-default)] p-4 last:border-b-0">
        <div class="min-w-28 flex-1">
         <div class="flex flex-wrap items-center gap-2">
          <p class="font-semibold">{t.name}</p>
          {#if t.code}
           <span class="code-pill">{t.code}</span>
          {:else}
           <span class="code-missing">Kode belum diatur</span>
          {/if}
         </div>
         <p class="t-sm text-[var(--text-secondary)]">{t.username}</p>
        </div>
        <StatusBadge tone={t.active ? 'success':'neutral'}>{t.active ? 'Aktif' : 'Nonaktif'}</StatusBadge>
        <Button size="sm" variant="secondary" aria-label={'Ubah akun '+t.name} onclick={() => edit(t)}>Ubah</Button>
       </div>
      {/each}
     </div>
    {/snippet}
   </PageWindow>
  {:else}
   <EmptyState title="Belum ada akun guru" icon="users" />
  {/if}
 {:else if !wave}
  <EmptyState title="Belum ada gelombang dengan ruang ujian" icon="calendar">
   {#snippet action()}<LinkButton href="/admin/exam-sessions">Atur gelombang</LinkButton>{/snippet}
  </EmptyState>
 {:else}
  <div class="flex flex-wrap items-end gap-3">
   <Select label="Gelombang ujian" value={session} {options} onchange={choose} disabled={saving || changed} class="min-w-0 flex-1" />
   <Button variant="secondary" disabled={saving} onclick={() => { if (!changed || window.confirm('Batalkan perubahan jadwal?')) void load(); }}>
    <Icon name="refresh" size={16} />{changed ? 'Batalkan perubahan':'Segarkan'}
   </Button>
  </div>
  <section class="panel">
   <div class="flex flex-wrap items-start justify-between gap-3 p-5">
    <div class="space-y-1">
     <h2 class="text-lg font-semibold">{dutyTitle(wave)}</h2>
     <p class="t-sm text-[var(--text-secondary)]">{dutyDate(wave, zone)} · {dutyTime(wave, zone)} {schoolZoneLabel(zone)}</p>
    </div>
    <div class="flex flex-wrap items-center gap-3">
     <span class="t-sm text-[var(--text-secondary)]">{filled} dari {selected.length} ruang lengkap</span>
     <StatusBadge tone={over ? 'neutral' : stale || inactive.length ? 'warning' : !pending ? 'success' : 'neutral'}>
      {over ? 'Selesai' : stale ? 'Perlu ditinjau' : inactive.length ? 'Perlu pengganti' : !pending ? 'Terbit' : 'Draf'}
     </StatusBadge>
     {#if !over && filled < selected.length}
      <Button size="sm" variant="secondary" disabled={saving} onclick={openSuggest}>
       <Icon name="calendar" size={15} />Usulkan draf
      </Button>
     {/if}
    </div>
   </div>
   {#if !over}
    {#if stale}
     <p class="notice">Gelombang berubah. Periksa pasangan pengawas dan terbitkan ulang jadwal.</p>
    {:else if inactive.length}
     <p class="notice">Ganti pengawas yang tidak aktif: {inactive.map(t=>t.name).join(', ')}.</p>
    {:else if wave.status === 'draft'}
     <p class="notice">Jadwal dapat diterbitkan setelah <a class="underline" href="/admin/exam-sessions">gelombang ujian dijadwalkan</a>.</p>
    {:else if activeTeachers.length < 2 * selected.length}
     <p class="notice">Masih perlu {2 * selected.length - activeTeachers.length} guru aktif untuk melengkapi semua ruang.</p>
    {/if}
   {/if}
   {#each selected as r (r.room_id)}
    <div class="grid items-center gap-3 border-t border-[var(--border-default)] p-5 md:grid-cols-[1fr_1.2fr_1.2fr]">
     <div>
      <h3 class="font-semibold">{r.room_name}</h3>
      {#if r.reason}<p class="t-sm mt-1 text-[var(--text-muted)]">{r.reason}</p>{/if}
     </div>
     {#if over}
      <p>{#if r.teacher1_code}[{r.teacher1_code}] {/if}{r.teacher1_name || '—'}</p>
      <p>{#if r.teacher2_code}[{r.teacher2_code}] {/if}{r.teacher2_name || '—'}</p>
     {:else}
      <Select label="Pengawas 1" ariaLabel={'Pengawas 1 · '+r.room_name} class="min-w-0" options={teacherOptions(r.teacher1_id)} bind:value={r.teacher1_id} disabled={locked} />
      <Select label="Pengawas 2" ariaLabel={'Pengawas 2 · '+r.room_name} class="min-w-0" options={teacherOptions(r.teacher2_id)} bind:value={r.teacher2_id} disabled={locked} />
     {/if}
    </div>
   {/each}
  </section>
  {#if !over}
   {#if published && (changed || pending)}
    <Input label="Alasan perubahan" placeholder="Contoh: pengawas pertama berhalangan hadir" bind:value={reason} maxlength={250} required />
   {/if}
   {#if issue}<p role="alert" class="text-[var(--status-danger)]">{issue}</p>{/if}
   <div class="flex flex-wrap justify-end gap-2">
    {#if !published}
     <Button variant="secondary" disabled={saving || !changed} onclick={() => void save(false)}>Simpan draf</Button>
    {/if}
    {#if !published || changed || pending}
     <Button loading={saving} disabled={wave.status === 'draft' || filled !== selected.length || !!inactive.length || (published && !reason.trim())} onclick={() => void save(true)}>
      {published ? 'Terbitkan perubahan' : 'Terbitkan jadwal'}
     </Button>
    {/if}
   </div>
  {/if}
 {/if}
</div>

<Modal bind:open={formOpen} title={account.id ? 'Ubah akun guru' : 'Tambah guru'} size="sm" closeOnBackdrop={!saving} onclose={() => password=''}>
 <form class="space-y-4" onsubmit={saveAccount}>
  <Input label="Nama lengkap" bind:value={account.name} maxlength={120} required />
  <Input
   label="Kode pengawas"
   placeholder="Contoh: A01 atau BS1"
   hint="Opsional untuk akun lama. 2–4 huruf kapital/angka, unik per sekolah."
   bind:value={account.code}
   maxlength={4}
   autocomplete="off"
   oninput={() => { account.code = account.code.toUpperCase().replace(/[^A-Z0-9]/g, ''); }}
  />
  <Input label="Nama pengguna" bind:value={account.username} maxlength={80} minlength={2} autocomplete="off" required />
  <PasswordField label={account.id ? 'Kata sandi baru (opsional)' : 'Kata sandi'} placeholder="Minimal 8 karakter" bind:value={password} required={!account.id} minlength={8} />
  {#if account.id}
   <label class="flex items-center gap-2"><input type="checkbox" bind:checked={account.active} />Akun aktif</label>
   {#if !account.active && rooms.some(r => r.state === 'published' && !isOver(r,now) && [r.teacher1_id,r.teacher2_id].includes(account.id))}
    <p class="t-sm text-[var(--status-warning)]">Guru ini masih dijadwalkan mengawas. Aksesnya akan dicabut dan perlu pengganti.</p>
   {/if}
  {/if}
  {#if formIssue}<p role="alert" class="t-sm text-[var(--status-danger)]">{formIssue}</p>{/if}
  <Button type="submit" fullWidth loading={saving}>Simpan akun</Button>
 </form>
</Modal>

<Modal bind:open={suggestOpen} title="Usulan draf jadwal pengawas" size="lg" closeOnBackdrop={!suggestLoading} onclose={invalidateSuggestion}>
 <div class="space-y-4 text-sm">
  <p class="text-[var(--text-secondary)]">
   Menghitung usulan pasangan pengawas hanya untuk slot yang masih kosong. Penugasan terbit dan isian manual tetap terkunci.
  </p>
  <details class="rounded-lg border border-[var(--border-default)] p-3">
   <summary class="cursor-pointer font-medium">Tandai guru tidak tersedia pada gelombang ini ({unavailableIds.length})</summary>
   <div class="mt-3 grid max-h-40 gap-2 overflow-auto sm:grid-cols-2">
    {#each activeTeachers as t (t.id)}
     <label class="flex items-center gap-2">
      <input type="checkbox" checked={unavailableIds.includes(t.id)} onchange={() => toggleUnavailable(t.id)} />
      <span>{#if t.code}<strong class="font-mono">{t.code}</strong> · {/if}{t.name}</span>
     </label>
    {/each}
   </div>
   <div class="mt-3">
    <Button size="sm" variant="secondary" loading={suggestLoading} onclick={() => void runSuggest()}>Hitung ulang usulan</Button>
   </div>
  </details>
  {#if suggestLoading}
   <Spinner label="Menghitung usulan draf…" />
  {:else if suggestError}
   <p role="alert" class="text-[var(--status-danger)]">{suggestError}</p>
  {:else if suggestion}
   <div class="grid gap-2 rounded-lg border border-[var(--border-default)] bg-[var(--bg-subtle)] p-3 sm:grid-cols-4">
    <div><span class="text-[var(--text-secondary)]">Ruang terkunci</span><p class="font-semibold">{suggestion.summary.rooms_locked} / {suggestion.summary.rooms_total}</p></div>
    <div><span class="text-[var(--text-secondary)]">Ruang diusulkan</span><p class="font-semibold">{suggestion.summary.rooms_proposed}</p></div>
    <div><span class="text-[var(--text-secondary)]">Slot kosong tersisa</span><p class="font-semibold" class:text-[var(--status-warning)]={suggestion.summary.rooms_unfilled > 0}>{suggestion.summary.rooms_unfilled}</p></div>
    <div><span class="text-[var(--text-secondary)]">Konflik terkunci</span><p class="font-semibold" class:text-[var(--status-danger)]={suggestion.summary.rooms_with_conflict > 0}>{suggestion.summary.rooms_with_conflict}</p></div>
   </div>
   {#if suggestion.conflicts && suggestion.conflicts.length > 0}
    <div role="alert" class="rounded-lg border border-[var(--status-danger)]/40 bg-[var(--status-danger-soft,transparent)] p-3 text-xs text-[var(--status-danger)]">
     <p class="font-semibold">Penugasan terkunci memiliki konflik. Selesaikan konflik berikut sebelum menerapkan usulan:</p>
     <ul class="mt-1 list-disc space-y-0.5 pl-4">
      {#each suggestion.conflicts as cf}
       <li><strong>{cf.room_name}:</strong> {cf.message}</li>
      {/each}
     </ul>
    </div>
   {/if}
   <p class="text-xs text-[var(--text-secondary)]">
    Guru aktif: {suggestion.summary.teachers_active} · Bebas: {suggestion.summary.teachers_available} · Terkunci: {suggestion.summary.teachers_locked_wave} · Bentrok jam: {suggestion.summary.teachers_busy_overlap} · Piket: {suggestion.summary.teachers_busy_piket} · Tidak tersedia: {suggestion.summary.teachers_unavailable}
   </p>
   <div class="max-h-64 overflow-auto rounded-lg border border-[var(--border-default)]">
    <table class="w-full border-collapse text-left text-xs">
     <thead class="bg-[var(--bg-subtle)] text-[var(--text-secondary)]">
      <tr>
       <th class="px-3 py-2 font-semibold">Ruang</th>
       <th class="px-3 py-2 font-semibold">Pengawas 1</th>
       <th class="px-3 py-2 font-semibold">Pengawas 2</th>
       <th class="px-3 py-2 font-semibold">Status</th>
      </tr>
     </thead>
     <tbody class="divide-y divide-[var(--border-default)]">
      {#each suggestion.rooms as r (r.room_id)}
       <tr>
        <td class="whitespace-nowrap px-3 py-2 font-medium">{r.room_name}</td>
        <td class="px-3 py-2">{#if r.teacher1_id}{#if r.teacher1_code}<span class="font-mono font-semibold">{r.teacher1_code}</span> · {/if}{r.teacher1_name}{:else}—{/if}</td>
        <td class="px-3 py-2">{#if r.teacher2_id}{#if r.teacher2_code}<span class="font-mono font-semibold">{r.teacher2_code}</span> · {/if}{r.teacher2_name}{:else}—{/if}</td>
        <td class="px-3 py-2">
         {#if r.conflicts && r.conflicts.length > 0}
          <span class="text-[var(--status-danger)]">{r.conflicts.join(' ')}</span>
         {:else if r.locked}
          <span class="whitespace-nowrap text-[var(--text-secondary)]">Terkunci</span>
         {:else if r.proposed}
          <span class="whitespace-nowrap text-[var(--status-success)]">Usulan draf</span>
         {:else}
          <span class="text-[var(--status-warning)]">{r.reason || 'Kosong'}</span>
         {/if}
        </td>
       </tr>
      {/each}
     </tbody>
    </table>
   </div>
   <ul class="list-disc space-y-1 pl-5 text-xs text-[var(--text-secondary)]">
    {#each suggestion.limitations as note}
     <li>{note}</li>
    {/each}
   </ul>
  {/if}
 </div>
 {#snippet footer()}
  <Button variant="secondary" onclick={closeSuggestion}>Tutup</Button>
  <Button disabled={!canApplySuggestion} onclick={applySuggestionToDraft}>
   Terapkan ke formulir draf
  </Button>
 {/snippet}
</Modal>

<style>
 button[aria-pressed] { padding-block:.8rem; color:var(--text-secondary); font-weight:500; border-bottom:2px solid transparent; cursor:pointer }
 button.current { color:var(--accent); border-color:var(--accent) }
 .panel { background:var(--bg-surface); border:1px solid var(--border-default); border-radius:var(--radius-lg, .9rem) }
 .notice { margin:0 1.25rem 1.25rem; color:var(--status-warning); font-size:.92rem }
 .code-pill { display:inline-block; padding:.1rem .45rem; border-radius:.375rem; border:1px solid var(--border-default); background:var(--bg-subtle); font-family:ui-monospace,SFMono-Regular,Menlo,monospace; font-size:.75rem; font-weight:700; letter-spacing:.03em; }
 .code-missing { display:inline-block; padding:.1rem .45rem; border-radius:.375rem; border:1px dashed var(--status-warning); color:var(--status-warning); font-size:.75rem; font-weight:500; }
</style>
