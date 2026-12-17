<script lang="ts">
 import { loadSchoolTimezone } from '#lib/api/school.js';
 import type { SchoolTimezone } from '#lib/utils/format.js';
 import { onMount, tick } from 'svelte';
 import { goto } from '$app/navigation';
 import { apiDownloadBlob, apiRequest } from '#lib/api/client.js';
 import { authState } from '#lib/stores/auth.svelte.js';
 import { supervisionRedirect } from '#lib/utils/portal.js';
 import { getErrorMessage } from '#lib/utils/errors.js';
 import Button from '#lib/components/ui/Button.svelte';
 import Icon from '#lib/components/ui/Icon.svelte';
 import LinkButton from '#lib/components/ui/LinkButton.svelte';
 import Input from '#lib/components/ui/Input.svelte';
 import Spinner from '#lib/components/ui/Spinner.svelte';
 import DocumentEditor from './DocumentEditor.svelte';
 import { dateTime, latest, labels, type Kind, type Group, type Receipt } from './types.js';

 let { supervisor = false }: { supervisor?: boolean } = $props();
 let groups = $state<Group[]>([]);
 let zone = $state<SchoolTimezone>('Asia/Jakarta');
 let loading = $state(true);
 let busy = $state(false);
 let message = $state('');
 let error = $state('');
 let search = $state('');
 let incomplete = $state(false);
 let count = $state(12);
 let selection = $state<{ group: Group; kind: Kind } | null>(null);
 let anchor = '';
 let downloading = $state(0);
 let paperInProgress = $state<string | null>(null);
 const kinds: Kind[] = ['attendance','report'];
 const actionable = (g: Group) => !g.upcoming && !g.archived && (!g.empty || g.history.length>0);
 const current = $derived(groups.filter(actionable));
 const complete = (g: Group) => Boolean(latest(g,'attendance') && latest(g,'report') && !g.report_stale);
 const finished = $derived(current.filter(complete).length);
 const filtered = $derived(groups.filter(g =>
  (!incomplete || (actionable(g) && !complete(g))) &&
  [g.room,g.wave,g.exam,g.subject,dateTime(g.start,zone)].join(' ').toLowerCase().includes(search.trim().toLowerCase())
 ));
 const key = (g:Group) => 'document-' + g.session_id + '-' + g.room_id;
 const paperKey = (g:Group,k:Kind) => key(g)+'-paper-'+k;

 async function load() {
  if (busy) return;
  busy = true;
  error = '';
  try {
   const [res, loadedZone] = await Promise.all([apiRequest<Group[]>('/exam-documents'),loadSchoolTimezone()]);
   zone = loadedZone;
   groups = res.data;
  } catch (err) {
   groups=[];
   error = getErrorMessage(err,'Gagal memuat dokumen.');
  } finally {
   busy = loading = false;
  }
 }

 async function close(receipt?:Receipt, refresh = false) {
  selection = null;
  if (receipt) {
   message = labels[receipt.kind] + ' versi ' + receipt.version + ' diterima server.';
   incomplete = false;
  }
  if (receipt || refresh) await load();
  await tick();
  const destination = document.getElementById(receipt ? 'ack' : anchor) ?? document.getElementById('docs-title');
  destination?.focus({preventScroll:true});
  destination?.scrollIntoView({block:'center'});
 }

 async function paper(g:Group,kind:Kind) {
  if (downloading || paperInProgress) return;
  paperInProgress = paperKey(g,kind);
  error = '';
  try {
   await apiDownloadBlob('/exam-documents/'+kind+'-form?session_id='+g.session_id+'&room_id='+g.room_id+'&inline=1',labels[kind]+' - '+g.room+' - '+g.wave+'.pdf');
  } catch (err) {
   error=getErrorMessage(err,labels[kind]+' belum dapat dicetak.');
   await tick();
   document.getElementById('docs-error')?.scrollIntoView({block:'center'});
  } finally { paperInProgress=null; }
 }

 async function download(receipt:Receipt) {
  if (downloading || paperInProgress) return;
  downloading = receipt.id;
  error = '';
  try {
   await apiDownloadBlob('/exam-documents/' + receipt.id + '/pdf',labels[receipt.kind]+'.pdf');
  } catch (err) {
   error = getErrorMessage(err,'Unduhan gagal. Coba lagi.');
   await tick();
   document.getElementById('docs-error')?.scrollIntoView({block:'center'});
  } finally {
   downloading = 0;
  }
 }

 onMount(() => {
  if (supervisor) {
   const redirect = supervisionRedirect(authState.isAuthenticated, authState.role, authState.staffingId);
   if (redirect) {
    void goto(redirect,{replaceState:true});
    return;
   }
  }
  void load();
  const timer = setInterval(() => { if (!selection && !document.hidden && !downloading && !paperInProgress) void load(); }, 30000);
  return () => clearInterval(timer);
 });
</script>

<svelte:head><title>Dokumen ujian | Aether CBT</title></svelte:head>

{#if selection}
 <DocumentEditor {zone} group={selection.group} kind={selection.kind} onclose={close} />
{:else}
 <div class="space-y-5 [overflow-wrap:anywhere]">
  {#if supervisor}
   <div class="flex flex-wrap gap-2">
    <LinkButton href="/teacher" variant="ghost" size="sm"><Icon name="arrow-left" size={16}/> Jadwal saya</LinkButton>
    {#if groups.some(g=>!g.archived && !g.upcoming && !g.ended)}
     <LinkButton href="/supervisor" variant="ghost" size="sm"><Icon name="arrow-left" size={16} /> Kembali ke ruang</LinkButton>
    {/if}
   </div>
  {/if}
  <div class="flex flex-wrap items-center justify-between gap-3">
   <div>
    <h1 class="t-section" tabindex="-1" id="docs-title">Dokumen ujian</h1>
    {#if !loading && current.length}
     <p class="muted mt-1">{finished} dari {current.length} {supervisor ? 'gelombang' : 'sesi ruang'} lengkap secara digital</p>
    {/if}
   </div>
   <Button size="sm" variant="secondary" loading={busy} onclick={load}><Icon name="refresh" size={15} /> Segarkan</Button>
  </div>
  {#if message}<p tabindex="-1" id="ack" role="status" class="rounded-xl bg-[var(--status-success-soft)] p-4 text-[var(--status-success)]">{message}</p>{/if}
  {#if error}<p role="alert" id="docs-error" class="text-[var(--status-danger)]">{error}</p>{/if}
  {#if loading}
   <Spinner label="Memuat dokumen…" />
  {:else if !groups.length && !error}
   <div class="panel p-6">Belum ada gelombang yang tersedia.</div>
  {:else if groups.length}
   {#if groups.length > 1 || search || incomplete}
    <div class="flex flex-wrap items-center gap-3">
     <div class="w-full sm:max-w-sm">
      <Input type="search" placeholder="Cari ruang, ujian, atau gelombang" aria-label="Cari dokumen" bind:value={search} oninput={() => count=12} />
     </div>
     <label class="flex items-center gap-2 text-sm"><input type="checkbox" bind:checked={incomplete} class="size-4 accent-[var(--accent)]" /> Dokumen digital belum lengkap</label>
    </div>
   {/if}
   {#each filtered.slice(0,count) as g (key(g))}
    <section class="panel" id={key(g)} tabindex="-1">
     <div class="flex flex-wrap items-center justify-between gap-2 p-4 sm:px-6 sm:py-5">
      <div>
       <h2 class="text-lg font-semibold">{g.room} · {g.exam}</h2>
       <p class="muted mt-1">{g.wave} · {dateTime(g.start,zone)}</p>
      </div>
      {#if g.archived}<span class="muted">Arsip</span>
      {:else if g.upcoming}<span class="muted">Belum dimulai</span>
      {:else if complete(g)}<span class="flex items-center gap-1 text-sm font-semibold text-[var(--status-success)]"><Icon name="check" size={16} /> Digital lengkap</span>{/if}
     </div>
     {#if g.unassigned && !g.archived}
      <p class="mx-4 mb-3 text-sm text-[var(--status-warning)]">{g.unassigned} peserta gelombang ini belum memiliki ruang dan tidak masuk dalam daftar hadir.</p>
     {/if}
     {#if !g.archived && g.empty}<p class="muted mx-4 mb-3">Belum ada peserta terdaftar di ruang ini.</p>{/if}
     {#if !g.archived}
      <section class="paper-section" aria-label="Dokumen cetak">
       <h3 class="mode-title"><Icon name="printer" size={16}/> Dokumen cetak</h3>
       <div class="paper-grid">
        {#if !g.empty}
         <div>
          <h4 class="font-semibold">Daftar hadir</h4>
          <Button size="sm" variant="secondary" loading={paperInProgress===paperKey(g,'attendance')} disabled={!!downloading || !!paperInProgress} onclick={()=>paper(g,'attendance')}>
           <Icon name="download" size={16}/> Cetak daftar hadir
          </Button>
          {#if !supervisor}
           <LinkButton href={`/admin/rooms/print-attendance?room_id=${g.room_id}&session_id=${g.session_id}`} target="_blank" size="sm" variant="ghost">
            Pratinjau
           </LinkButton>
          {/if}
         </div>
        {/if}
        <div>
         <h4 class="font-semibold">Berita acara</h4>
         <Button size="sm" variant="secondary" loading={paperInProgress===paperKey(g,'report')} disabled={!!downloading || !!paperInProgress} onclick={()=>paper(g,'report')}>
          <Icon name="download" size={16}/> Cetak untuk tanda tangan manual
         </Button>
          {#if !supervisor}
           <LinkButton href={`/admin/rooms/print-report?room_id=${g.room_id}&session_id=${g.session_id}`} target="_blank" size="sm" variant="ghost">
            Pratinjau
           </LinkButton>
          {/if}
        </div>
       </div>
      </section>
     {/if}
     {#if (!g.upcoming && !g.empty) || g.history.length}
      <h3 class="mode-title digital-heading"><Icon name="file-text" size={16}/> Dokumen digital</h3>
     {/if}
     {#each (g.upcoming || g.empty) && !g.history.length ? [] : kinds as k}
      {@const latestDoc = latest(g,k)}
      {@const stale = k==='report' && g.report_stale}
      {@const waiting = k==='report' && !g.ended}
      {@const blocked = k==='report' && !latest(g,'attendance')}
      <div class="doc-row">
       <div class="flex items-center gap-3">
        <span class="hidden rounded-xl bg-[var(--bg-subtle)] p-3 text-[var(--accent)] sm:block"><Icon name={k==='report'?'file-text':'users'} size={20} /></span>
        <div>
         <h4 class="font-semibold">{labels[k]}</h4>
         {#if stale}<p class="text-sm text-[var(--status-warning)]">Daftar hadir berubah. Perlu tanda tangan baru.</p>
         {:else if latestDoc}<p class="text-sm text-[var(--status-success)]">Diterima · {latestDoc.signer}</p>
         {:else if waiting && !g.archived}<p class="muted">Tersedia setelah gelombang selesai · {dateTime(g.end,zone)}</p>
         {:else if blocked && supervisor && !g.archived}<p class="muted">Kirim daftar hadir terlebih dahulu.</p>
         {:else}<p class="muted">Belum diterima</p>{/if}
         {#if latestDoc?.submitted_by && latestDoc.submitted_by!==latestDoc.signer}<p class="muted">Dikirim oleh {latestDoc.submitted_by}</p>{/if}
         {#if latestDoc}<p class="muted">Versi {latestDoc.version} · {dateTime(latestDoc.signed_at,zone)}</p>{/if}
        </div>
       </div>
       <div class="flex flex-wrap items-center gap-2">
        {#if latestDoc}
         <Button size="sm" variant="secondary" loading={downloading===latestDoc.id} disabled={!!downloading || !!paperInProgress}
          onclick={() => download(latestDoc)}><Icon name="download" size={16} /> {stale ? 'PDF lama' : 'Unduh PDF'}</Button>
        {/if}
        {#if supervisor && !g.upcoming && !blocked && !waiting && !g.archived && !(g.empty && k==="attendance")}
         <Button size="sm" variant={latestDoc && !stale ? 'ghost':'primary'} disabled={busy || !!downloading || !!paperInProgress}
          onclick={() => {message='';anchor=key(g);selection={group:g,kind:k};}}>
          <Icon name="edit" size={16} /> {latestDoc && !stale ? 'Buat koreksi' : stale ? 'Perbarui' : k==='attendance' ? 'Isi daftar hadir' : 'Isi berita acara'}
         </Button>
        {/if}
       </div>
      </div>
     {/each}
     {#if g.history.length>2 || g.history.some(r=>r.version>1)}
      <details class="border-t border-[var(--border-default)] px-4 py-3 sm:px-6">
       <summary class="cursor-pointer text-sm font-medium">Riwayat dokumen</summary>
       {#each g.history as r (r.id)}
        <div class="mt-3 flex flex-wrap items-center justify-between gap-2">
         <div><p class="text-sm">{labels[r.kind]} · Versi {r.version} {r.kind==='report' ? '(daftar hadir v'+r.attendance_version+')' : ''}</p>
         <p class="muted">{r.signer} · {dateTime(r.signed_at,zone)}</p>{#if r.submitted_by && r.submitted_by!==r.signer}<p class="muted">Dikirim oleh {r.submitted_by}</p>{/if}</div>
         <Button size="sm" variant="ghost" disabled={!!downloading || !!paperInProgress} onclick={() => download(r)}>Unduh PDF</Button>
        </div>
       {/each}
      </details>
     {/if}
    </section>
   {:else}
    <p>Tidak ada dokumen yang cocok.</p>
   {/each}
   {#if filtered.length>count}<Button variant="secondary" onclick={() => count+=12}>Tampilkan lagi</Button>{/if}
  {/if}
 </div>
{/if}

<style>
 .panel { background:var(--bg-surface);border:1px solid var(--border-default);border-radius:1rem;box-shadow:var(--shadow-surface); }
 .muted { color:var(--text-secondary);font-size:.875rem }
 .mode-title { display:flex;align-items:center;gap:.5rem;color:var(--text-secondary);font-size:.875rem;font-weight:600; }
 .paper-section { border-top:1px solid var(--border-default);padding:1rem clamp(1rem,3vw,1.5rem);background:var(--bg-subtle); }
 .paper-grid { display:grid;grid-template-columns:repeat(auto-fit,minmax(min(100%,16rem),1fr));gap:.75rem 1.25rem;margin-top:.85rem; }
 .paper-grid > div { display:flex;flex-flow:column;align-items:flex-start;gap:.45rem; }
 .digital-heading { border-top:1px solid var(--border-default);padding:.85rem clamp(1rem,3vw,1.5rem); }
 .doc-row { display:flex;flex-wrap:wrap;align-items:center;justify-content:space-between;gap:.8rem;padding:1rem clamp(1rem,3vw,1.5rem);border-top:1px solid var(--border-default); }
</style>
