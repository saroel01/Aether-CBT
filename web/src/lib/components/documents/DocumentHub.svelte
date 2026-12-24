<script lang="ts">
 import { loadSchoolTimezone } from '#lib/api/school.js';
 import { formatTime, schoolZoneLabel, type SchoolTimezone } from '#lib/utils/format.js';
 import { onMount, tick } from 'svelte';
 import { goto } from '$app/navigation';
 import { apiDownloadBlob, apiRequest } from '#lib/api/client.js';
 import { authState } from '#lib/stores/auth.svelte.js';
 import { supervisionRedirect } from '#lib/utils/portal.js';
 import { getErrorMessage } from '#lib/utils/errors.js';
 import Button from '#lib/components/ui/Button.svelte';
 import PageHead from '#lib/components/ui/PageHead.svelte';
 import SubjectMark from '#lib/components/ui/SubjectMark.svelte';
import { dutySubject } from '#lib/utils/subject.js';
 import StatusBadge from '#lib/components/ui/StatusBadge.svelte';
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
 let selection = $state<{ group: Group; kind: Kind; cosign: boolean } | null>(null);
 let anchor = '';
 let downloading = $state(0);
 let paperInProgress = $state<string | null>(null);
 const actionable = (g: Group) => !g.upcoming && !g.archived && (!g.empty || g.history.length>0);
 const current = $derived(groups.filter(actionable));
 const complete = (g: Group) => Boolean(latest(g,'report') && !g.report_stale);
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
   message = labels[receipt.kind] + ' tersimpan.';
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

 async function download(receipt:Receipt, unsigned=false) {
  if (downloading || paperInProgress) return;
  downloading = unsigned ? -receipt.id : receipt.id;
  error = '';
  try {
   await apiDownloadBlob('/exam-documents/' + receipt.id + '/pdf'+(unsigned?'?signature=none':''),labels[receipt.kind]+(unsigned?' tanpa tanda tangan':'')+'.pdf');
  } catch (err) {
   error = getErrorMessage(err,'Unduhan gagal. Coba lagi.');
   await tick();
   document.getElementById('docs-error')?.scrollIntoView({block:'center'});
  } finally {
   downloading = 0;
  }
 }

 function open(g:Group, kind:Kind, cosign=false) {
  message='';
  anchor=key(g);
  selection={group:g,kind,cosign};
 }

 const attended = (g:Group) => g.report ? `${g.report.present} hadir, ${g.report.registered-g.report.present} tidak hadir` : '';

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
 <DocumentEditor {zone} group={selection.group} kind={selection.kind} cosign={selection.cosign} onclose={close} />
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
  <div id="docs-title" tabindex="-1">
   <PageHead title="Dokumen ujian" detail={!loading && current.length ? `${finished} dari ${current.length} ruang sudah lengkap` : ''}>
    <Button variant="secondary" loading={busy} aria-label="Segarkan" onclick={load}><Icon name="refresh" size={16} /></Button>
   </PageHead>
  </div>
  {#if message}<p tabindex="-1" id="ack" role="status" class="rounded-xl bg-[var(--status-success-soft)] p-4 text-[var(--status-success)]">{message}</p>{/if}
  {#if error}<p role="alert" id="docs-error" class="text-[var(--status-danger)]">{error}</p>{/if}
  {#if loading}
   <Spinner label="Memuat dokumen…" />
  {:else if !groups.length && !error}
   <div class="panel p-6">Belum ada berkas ujian.</div>
  {:else if groups.length}
   {#if groups.length > 1 || search || incomplete}
    <div class="flex flex-wrap items-center gap-3">
     <div class="w-full sm:max-w-sm">
      <Input type="search" placeholder="Cari ruang atau ujian" aria-label="Cari dokumen" bind:value={search} oninput={() => count=12} />
     </div>
     <label class="flex items-center gap-2 text-sm"><input type="checkbox" bind:checked={incomplete} class="size-4 accent-[var(--accent)]" /> Belum lengkap saja</label>
    </div>
   {/if}
   {#each filtered.slice(0,count) as g (key(g))}
    <section class="panel" id={key(g)} tabindex="-1">
     <div class="flex flex-wrap items-center justify-between gap-3 px-4 py-4 sm:px-5">
      <div class="flex min-w-0 items-center gap-3">
       <SubjectMark name={dutySubject({ exam_name: g.exam, subject: g.subject })} />
       <div class="min-w-0">
        <h2 class="card-title">{g.room}</h2>
        <p class="muted">{g.exam}, {dateTime(g.start,zone)}</p>
       </div>
      </div>
      {#if g.archived}<StatusBadge>Arsip</StatusBadge>
      {:else if g.upcoming}<StatusBadge tone="accent">Belum dimulai</StatusBadge>
      {:else if complete(g)}<StatusBadge tone="success">Lengkap</StatusBadge>
      {:else}<StatusBadge tone="warning">Belum lengkap</StatusBadge>{/if}
     </div>
     {#if g.unassigned && !g.archived}
      <p class="mx-5 mb-3 text-sm text-[var(--status-warning)]">{g.unassigned} siswa ujian ini belum punya ruang dan tidak masuk daftar hadir.</p>
     {/if}
     {#if !g.archived && g.empty}<p class="muted mx-5 mb-3">Belum ada siswa di ruang ini.</p>{/if}
     <div class="docs">
      {#if !g.archived || latest(g,'attendance')}
       {@const doc = latest(g,'attendance')}
       <div class="doc">
        <div>
         <h3 class="flex items-center gap-2 font-medium"><Icon name="clipboard-check" size={17} class="text-[var(--text-muted)]" />Daftar hadir</h3>
         {#if doc}<p class="muted">Kehadiran ditandai {doc.signer}, {dateTime(doc.signed_at,zone)}</p>
         {:else if g.empty}<p class="muted">Belum ada siswa</p>
         {:else}<p class="muted">Dicetak untuk ditandatangani siswa. Kehadiran dicatat otomatis dari ujian.</p>{/if}
        </div>
        <div class="flex flex-wrap items-center gap-2">
         {#if !g.archived && !g.empty}
          <Button size="sm" variant="secondary" loading={paperInProgress===paperKey(g,'attendance')} disabled={!!downloading || !!paperInProgress} onclick={()=>paper(g,'attendance')}>
           <Icon name="printer" size={16}/> Cetak daftar hadir
          </Button>
          {#if supervisor && !g.upcoming}
           <Button size="sm" variant="ghost" disabled={busy || !!downloading || !!paperInProgress} onclick={() => open(g,'attendance')}>
            <Icon name="edit" size={16} /> {doc ? 'Ubah kehadiran' : 'Tandai kehadiran'}
           </Button>
          {:else if !supervisor}
           <LinkButton href={`/admin/rooms/print-attendance?room_id=${g.room_id}&session_id=${g.session_id}`} target="_blank" size="sm" variant="ghost">Pratinjau</LinkButton>
          {/if}
         {/if}
         {#if doc}
          <Button size="sm" variant="ghost" loading={downloading===doc.id} disabled={!!downloading || !!paperInProgress} onclick={() => download(doc)}>
           <Icon name="download" size={16} /> Catatan pengawas
          </Button>
         {/if}
        </div>
       </div>
      {/if}
      {#if !g.archived || latest(g,'report')}
       {@const doc = latest(g,'report')}
       {@const unsigned = g.report?.unsigned ?? []}
       <div class="doc">
        <div>
         <h3 class="flex items-center gap-2 font-medium"><Icon name="file-text" size={17} class="text-[var(--text-muted)]" />Berita acara</h3>
         {#if doc && g.report_stale}
          <p class="muted warn">Data berubah, perbarui berita acara.{g.report ? ` Sekarang ${attended(g)}.` : ''}</p>
         {:else if doc}
          <p class="muted">Ditandatangani {doc.signer}, {dateTime(doc.signed_at,zone)}</p>
          {#if unsigned.length}<p class="muted">Belum tanda tangan: {unsigned.join(' dan ')}</p>{/if}
         {:else if g.empty}<p class="muted">Belum ada siswa</p>
         {:else if g.upcoming}<p class="muted">Diisi saat ujian</p>
         {:else if g.report?.open}<p class="muted">Sudah bisa diisi. {attended(g)}.</p>
         {:else if g.report?.opens_at}<p class="muted">Bisa diisi mulai pukul {formatTime(g.report.opens_at,zone).split(/[.:]/,2).join('.')} {schoolZoneLabel(zone)}</p>
         {:else}<p class="muted">Bisa diisi setelah setengah waktu ujian</p>{/if}
        </div>
        <div class="flex flex-wrap items-center gap-2">
         {#if supervisor && g.report?.open && !g.archived}
          {#if g.report.can_cosign}
           <Button size="sm" disabled={busy || !!downloading || !!paperInProgress} onclick={() => open(g,'report',true)}><Icon name="signature" size={16} /> Tanda tangani</Button>
          {:else if !doc || g.report_stale}
           <Button size="sm" disabled={busy || !!downloading || !!paperInProgress} onclick={() => open(g,'report')}><Icon name="signature" size={16} /> {doc ? 'Perbarui' : 'Isi dan tanda tangani'}</Button>
          {/if}
         {/if}
         {#if doc}
          <Button size="sm" variant="secondary" loading={downloading===doc.id} disabled={!!downloading || !!paperInProgress} onclick={() => download(doc)}>
           <Icon name="printer" size={16} /> Cetak dengan tanda tangan</Button>
          <Button size="sm" variant="secondary" loading={downloading===-doc.id} disabled={!!downloading || !!paperInProgress} onclick={() => download(doc,true)}>
           <Icon name="printer" size={16} /> Cetak tanpa tanda tangan</Button>
         {:else if g.report?.open}
          <Button size="sm" variant="secondary" loading={paperInProgress===paperKey(g,'report')} disabled={!!downloading || !!paperInProgress} onclick={()=>paper(g,'report')}>
           <Icon name="printer" size={16}/> Cetak tanpa tanda tangan</Button>
         {/if}
         {#if supervisor && doc && g.report?.open && !g.report_stale && !g.archived}
          <Button size="sm" variant="ghost" disabled={busy || !!downloading || !!paperInProgress} onclick={() => open(g,'report')}><Icon name="edit" size={16} /> Ubah</Button>
         {/if}
        </div>
       </div>
      {/if}
     </div>
     {#if g.history.length>2 || g.history.some(r=>r.version>1)}
      <details class="border-t border-[var(--border-default)] px-4 py-3 sm:px-6">
       <summary class="cursor-pointer text-sm font-medium">Riwayat dokumen</summary>
       {#each g.history as r (r.id)}
        <div class="mt-3 flex flex-wrap items-center justify-between gap-2">
         <div><p class="text-sm">{labels[r.kind]} · Versi {r.version}</p>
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
 .panel { overflow:hidden;background:var(--bg-surface);border:1px solid var(--border-default);border-radius:.875rem;box-shadow:var(--shadow-card); }
 .muted { color:var(--text-muted);font-size:var(--text-sm);line-height:1.45; }
 .warn { color:var(--status-warning); }
 .docs { display:grid;border-top:1px solid var(--border-default); }
 .doc { display:flex;flex-direction:column;justify-content:space-between;gap:.75rem;padding:1rem; }
 .doc + .doc { border-top:1px solid var(--border-default); }
 @media (min-width:48rem) {
  .docs { grid-template-columns:repeat(2,minmax(0,1fr)); }
  .doc { padding:1rem 1.25rem; }
  .doc + .doc { border-top:0;border-left:1px solid var(--border-default); }
 }
</style>
