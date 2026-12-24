<script lang="ts">
 import type { SchoolTimezone } from '#lib/utils/format.js';
 import { onMount, tick } from 'svelte';
 import { apiRequest } from '#lib/api/client.js';
 import { ApiError, getErrorMessage } from '#lib/utils/errors.js';
 import Icon from '#lib/components/ui/Icon.svelte';
 import Button from '#lib/components/ui/Button.svelte';
 import Spinner from '#lib/components/ui/Spinner.svelte';
 import SignaturePad from './SignaturePad.svelte';
 import OwnSignature from './OwnSignature.svelte';
 import { dateTime, latest, requestId, labels, type Kind, type Group, type Preview, type Student, type Receipt, type Stroke, type TypedSignature } from './types.js';

 let {group,kind,onclose,zone,cosign=false}: {
  /** Add my signature to the report a colleague already signed. */
  cosign?:boolean;
  group:Group;zone:SchoolTimezone;kind:Kind;onclose:(receipt?:Receipt,refresh?:boolean)=>void;
 } = $props();
 let students = $state<Student[]>([]);
 let needsReview = $state(0);
 let removed = $state(0);
 let loading = $state(false);
 let busy = $state(false);
 let error = $state('');
 let stale = $state(false);
 let mode = $state<'single'|'both'>('single');
 const me = $derived(group.supervisors?.find(s=>s.id===group.submitter_id));
 const peer = $derived(group.supervisors?.find(s=>s.id!==group.submitter_id));
 const dual = $derived(!!me && !!peer && !cosign && kind==='report' && mode==='both');
 let partnerStrokes = $state<Stroke[]>([]);
 let partnerDrawing = $state(false);
 // Start from the notes already signed, so that an update only needs the new signature.
 const signed = $derived(latest(group,'report') ? group.report : undefined);
 let incident = $state('');
 let notes = $state('');
 let typed = $state<TypedSignature | null>(null);
 let preview = $state<Preview | null>(null);
 let strokes = $state<Stroke[]>([]);
 let drawing = $state(false);
 let request = $state('');
 let heading: HTMLHeadingElement;
 const base = $derived(latest(group,kind)?.version ?? 0);
 const present = $derived(students.filter(s=>s.present===true).length);
 const unmarked = $derived(students.filter(s=>s.present===null).length);
 const absent = $derived(students.length-present-unmarked);
 const ready = $derived(!stale && !!group.staffing_hash && !!me && (kind==='attendance'
  ? students.length>0 && !unmarked
  : incident==='none' || (incident==='note' && !!notes.trim())));
 function inkReady(ink:Stroke[]) {
  let length = 0;
  let n = 0;
  for (const stroke of ink) {
   n += stroke.length;
   for (let i=1; i<stroke.length; i++) {
    const a = stroke[i-1]!, b = stroke[i]!;
    length += Math.hypot(b[0]-a[0],b[1]-a[1]);
   }
  }
  return n>=3 && length>=35;
 }
 const hasInk = $derived((typed ? typed.text.trim().length>1 : inkReady(strokes)) && (!dual || inkReady(partnerStrokes)));
 const writing = $derived(drawing || partnerDrawing);

 async function top() {
  await tick();
  heading.focus({preventScroll:true});
  window.scrollTo(0,0);
 }

 async function roster() {
  loading = true;
  error = '';
  try {
   const url = '/exam-documents/roster?session_id='+group.session_id+'&room_id='+group.room_id+'&base_version='+base;
   const {data} = await apiRequest<{students:Student[]; needs_review:number; removed:number}>(url);
   students = data.students;
   needsReview = data.needs_review;
   removed = data.removed;
  } catch(err) {
   if (err instanceof ApiError && err.status === 409) {
    stale = true;
    error = 'Daftar hadir sudah berubah. Buka kembali dokumen terbaru.';
   } else error = getErrorMessage(err,'Daftar peserta belum tersedia.');
  }
  finally { loading=false; }
 }

 function edit() {
  preview=null;
  strokes=[];partnerStrokes=[];
  drawing=false;partnerDrawing=false;
  typed=null;
  request='';
  error='';
  void top();
 }

 function payload() {
  const document={
   session_id:group.session_id,room_id:group.room_id,kind,base_version:base,
   staffing_hash:group.staffing_hash
  };
  if (cosign) return {...document,mode:'cosign'};
  return {
   ...document,mode:dual?'both':'single',
   ...(kind==='attendance' ? {attendance:students.map(({id,present})=>({id,present}))}
    : {notes:incident==='note'?notes.trim():'',no_incident:incident==='none'})
  };
 }

 async function submit() {
  if ((!ready && !cosign) || busy || (preview && (!hasInk || writing))) return;
  busy=true;
  error='';
  try {
   if (!preview) {
    const result=await apiRequest<Preview>('/exam-documents/preview',{method:'POST',body:payload()});
    if (!result.data?.preview_hash || !result.data?.document) throw new Error();
    preview=result.data;
    await top();
   } else {
    request ||= requestId();
    const result=await apiRequest<Receipt>('/exam-documents/sign',{
     method:'POST',body:{...payload(),...(typed?{typed:{...typed,text:typed.text.trim()}}:{strokes}),...(dual?{partner_strokes:partnerStrokes}:{}),preview_hash:preview.preview_hash,request_id:request}
    });
    const receipt=result.data;
    if (!receipt?.id || receipt.kind!==kind || receipt.version!==preview.document.version || !receipt.signed_at) throw new Error();
    strokes=[];partnerStrokes=[];
    onclose(receipt);
   }
  } catch(err) {
   if (err instanceof ApiError && (err.status===409 || err.status===404 || err.status===403 || err.status===401)) {
    stale=true;preview=null;strokes=[];partnerStrokes=[];request='';
    error='Data berubah. Buka kembali dokumen untuk memeriksa versi terbaru.';
   } else if (err instanceof ApiError && err.status<500) {
    request='';
    error=getErrorMessage(err,'Periksa kembali isian Anda.');
   } else {
    error=preview?'Pengiriman belum terkonfirmasi. Coba kirim lagi.':'Pratinjau belum tersedia. Coba lagi.';
   }
  } finally { busy=false; }
 }

 onMount(() => {
  void top();
  if (kind==='attendance') void roster();
  else if (cosign) void submit();
  else if (signed) {
   incident=signed.no_incident?'none':'note';
   notes=signed.notes ?? '';
  }
 });
</script>

<div class="space-y-5 [overflow-wrap:anywhere]">
 <Button variant="ghost" size="sm" disabled={busy} onclick={() => onclose(undefined,stale || !!request)}>
  <Icon name="arrow-left" size={16} /> Dokumen ujian
 </Button>
 <div>
  <h1 class="t-section" tabindex="-1" bind:this={heading}>{cosign ? 'Tanda tangani berita acara' : (preview ? 'Pratinjau · ' : '')+labels[kind]}</h1>
  <p class="muted mt-1">{group.room} · {group.exam} · {group.wave}</p>
 </div>
 {#if loading}
  <Spinner label="Memuat peserta…" />
 {:else if stale}
  <p role="alert">{error}</p>
  <Button onclick={() => onclose(undefined,true)}>Muat ulang dokumen</Button>
 {:else if !group.staffing_hash || !me}
  <p role="alert">Penugasan pengawas belum lengkap. Periksa jadwal dengan panitia.</p>
  <Button onclick={() => onclose(undefined,true)}>Muat ulang dokumen</Button>
 {:else if preview}
  {@const doc = preview.document}
  {@const absentList = doc.students.filter(s=>!s.present)}
  <div class="grid items-start gap-5 lg:grid-cols-[minmax(0,1.25fr)_minmax(0,1fr)]">
   <article class="panel space-y-4">
    <div class="border-b border-[var(--border-default)] pb-4">
     <h2 class="font-semibold">{doc.school}</h2>
     {#if doc.address}<p class="muted">{doc.address}</p>{/if}
     <p class="muted">{doc.title}</p>
    </div>
    <div>
     <h3 class="font-semibold">{doc.exam}{doc.exam!==doc.subject?' · '+doc.subject:''}</h3>
     <p>{doc.room} · {doc.wave}</p>
     <p class="muted">{doc.schedule}</p>
    </div>
    <div class="counts">
     <div><strong>{doc.students.length}</strong>Peserta</div>
     <div><strong>{doc.present}</strong>Hadir</div>
     <div><strong>{absentList.length}</strong>Tidak hadir</div>
    </div>
    {#if kind==='report'}
     {#if absentList.length}<h3 class="font-semibold">Peserta tidak hadir</h3>{/if}
    {/if}
    <ul class="max-h-72 overflow-auto">
     {#each kind==='attendance'?doc.students:absentList as p (p.id)}
      <li class="row text-sm">
       <div><strong>{p.name}</strong><p class="muted">{p.number} · {p.class_name}</p></div>
       {#if kind==='attendance'}<span class:absent={!p.present}>{p.present?'Hadir':'Tidak hadir'}</span>{/if}
      </li>
     {/each}
    </ul>
    {#if kind==='report'}
     <div><h3 class="font-semibold">Catatan pelaksanaan</h3><p class="mt-1 whitespace-pre-wrap">{doc.notes}</p></div>
    {/if}
   </article>
   <section class="panel space-y-4">
    <div><h2 class="text-lg font-semibold">Tanda tangan pengawas</h2>
     {#if dual}<p class="muted">Tanda tangani secara bergantian di kolom nama masing-masing.</p>{/if}
    </div>
    <OwnSignature name={me.name} bind:strokes bind:typed bind:drawing disabled={busy || !!request || partnerDrawing} />
    {#if dual && peer}
     <SignaturePad label={peer.name} bind:strokes={partnerStrokes} bind:drawing={partnerDrawing} disabled={busy || !!request || drawing} />
    {:else if peer && kind==='report' && !cosign}
     <p class="muted">{peer.name} bisa menyusul tanda tangan dari akunnya sendiri.</p>
    {/if}
    {#if kind==='attendance' && latest(group,'report')}
     <p class="text-sm text-[var(--status-warning)]">Kalau kehadiran berubah, berita acara perlu diperbarui.</p>
    {/if}
    {#if error}<p class="error" role="alert">{error}</p>{/if}
    <Button fullWidth loading={busy} disabled={!hasInk || writing} onclick={submit}>
     <Icon name="signature" size={17} /> {request && !busy ? 'Kirim ulang' : 'Tanda tangani dan simpan'}
    </Button>
    {#if !request && !cosign}<Button fullWidth variant="ghost" disabled={busy} onclick={edit}>Ubah isian</Button>{/if}
   </section>
  </div>
 {:else if cosign}
  {#if error}
   <p class="error" role="alert">{error}</p>
   <Button variant="secondary" loading={busy} onclick={submit}>Coba lagi</Button>
  {:else}<Spinner label="Memuat berita acara…" />{/if}
 {:else if kind==='attendance' && !students.length}
  <div class="panel space-y-4">
   <p role="alert">{error || 'Belum ada siswa di ruang ini.'}</p>
   <Button variant="secondary" onclick={roster}>Muat ulang</Button>
  </div>
 {:else}
  <div class="grid items-start gap-5 lg:grid-cols-[minmax(0,1.6fr)_minmax(0,1fr)]">
   <section class="panel space-y-4">
    {#if kind==='attendance'}
     <div class="flex flex-wrap items-center justify-between gap-2">
      <div><h2 class="font-semibold">{students.length} peserta</h2>
      <p class="muted">Siswa yang sudah membuka soal otomatis ditandai hadir.</p></div>
      <Button size="sm" variant="secondary" disabled={busy || !unmarked || needsReview > 0} onclick={() => {
       for (const s of students) if (s.present===null) s.present=true;
      }}>{absent ? 'Tandai sisanya hadir' : 'Tandai semua hadir'}</Button>
     </div>
     {#if needsReview || removed}
      <p role="status" class="text-sm text-[var(--status-warning)]">
       {#if needsReview}{needsReview} peserta baru atau berubah perlu diperiksa. {/if}
       {#if removed}{removed} peserta tidak lagi ada dalam daftar.{/if}
      </p>
     {/if}
     <div class="counts">
      <div><strong>{present}</strong>Hadir</div>
      <div><strong>{absent}</strong>Tidak hadir</div>
      <div><strong>{unmarked}</strong>Belum diisi</div>
     </div>
     <ul class="max-h-[54dvh] overflow-auto">
      {#each students as p (p.id)}
       <li class="row">
        <div><strong>{p.name}</strong><p class="muted">{p.number} · {p.class_name}</p></div>
        <div class="flex gap-1" role="group" aria-label={p.name}>
         <button class="choice" disabled={busy} aria-pressed={p.present===true} onclick={()=>p.present=true}>Hadir</button>
         <button class="choice no" disabled={busy} aria-pressed={p.present===false} onclick={()=>p.present=false}>Tidak hadir</button>
        </div>
       </li>
      {/each}
     </ul>
    {:else}
     <h2 class="font-semibold">Catatan pelaksanaan</h2>
     {#if group.report}<p class="muted">{group.report.present} hadir, {group.report.registered-group.report.present} tidak hadir. Diambil otomatis dari ujian.</p>{/if}
     <div class="flex flex-wrap gap-2">
      <button class="choice" disabled={busy} aria-pressed={incident==='none'} onclick={() => incident='none'}>Tidak ada kejadian</button>
      <button class="choice" disabled={busy} aria-pressed={incident==='note'} onclick={() => incident='note'}>Catat kejadian</button>
     </div>
     {#if incident==='note'}
      <label class="block text-sm">Kejadian dan tindak lanjut
       <textarea class="mt-2 block w-full rounded-xl border border-[var(--border-control)] bg-[var(--bg-surface)] p-3" rows="6" maxlength="1500" disabled={busy} bind:value={notes}></textarea>
      </label>
     {/if}
    {/if}
   </section>
   <section class="panel space-y-4">
    <p class="muted">{dateTime(group.start,zone)}</p>
    {#if kind==='report' && peer}
     <fieldset class="space-y-3">
      <legend class="font-semibold">Siapa yang menandatangani?</legend>
      <div class="flex flex-wrap gap-2">
       <button class="choice" disabled={busy} aria-pressed={mode==='single'} onclick={()=>mode='single'}>Saya dulu</button>
       <button class="choice" disabled={busy} aria-pressed={mode==='both'} onclick={()=>mode='both'}>Berdua di perangkat ini</button>
      </div>
      <p>{me.name}{dual ? ' dan '+peer.name : ''}</p>
      {#if !dual}<p class="muted">{peer.name} bisa menyusul dari akunnya sendiri.</p>{/if}
      {#if signed && !signed.unsigned?.length}<p class="text-sm text-[var(--status-warning)]">Tanda tangan sebelumnya tidak ikut ke versi baru.</p>{/if}
     </fieldset>
    {:else}
     <div><h2 class="font-semibold">Pengawas yang menandatangani</h2><p>{me.name}</p></div>
     {#if kind==='report' && signed && !signed.unsigned?.length}<p class="text-sm text-[var(--status-warning)]">Tanda tangan sebelumnya tidak ikut ke versi baru.</p>{/if}
    {/if}
    {#if error}<p class="error" role="alert">{error}</p>{/if}
    <Button loading={busy} fullWidth disabled={!ready} onclick={submit}>Pratinjau <Icon name="arrow-right" size={16}/></Button>
   </section>
  </div>
 {/if}
</div>

<style>
 .panel { background:var(--bg-surface);border:1px solid var(--border-default);border-radius:.875rem;padding:clamp(1rem,2.6vw,1.5rem);box-shadow:var(--shadow-card); }
 .muted { color:var(--text-secondary);font-size:.875rem }
 .counts { display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:.5rem;border-radius:.75rem;background:var(--bg-subtle);padding:1rem;font-size:.82rem;color:var(--text-secondary) }
 .counts strong { display:block;color:var(--text-primary);font-size:1.25rem;font-variant-numeric:tabular-nums; }
 .row { display:flex;gap:.6rem;align-items:center;justify-content:space-between;flex-wrap:wrap;padding:.7rem .3rem .7rem 0;border-top:1px solid var(--border-default) }
 .choice { border:1px solid var(--border-control);border-radius:.55rem;padding:.55rem .7rem;color:var(--text-secondary);font-weight:500;font-size:.875rem;cursor:pointer; }
 .choice[aria-pressed="true"] { background:var(--status-success-soft);color:var(--status-success);border-color:currentColor; }
 .choice.no[aria-pressed="true"],.absent { background:var(--status-warning-soft);color:var(--status-warning); }
 .error { color:var(--status-danger);font-size:.875rem }
</style>
