<script lang="ts">
 import {onMount,onDestroy} from 'svelte';
 import { apiRequest } from '#lib/api/client.js';
 import { schedulePDF, type SchoolSchedule, type MatrixWave } from '#lib/api/school.js';
 import { getErrorMessage } from '#lib/utils/errors.js';
 import Button from '#lib/components/ui/Button.svelte';
 import LinkButton from '#lib/components/ui/LinkButton.svelte';
 import Icon from '#lib/components/ui/Icon.svelte';
 import Select from '#lib/components/ui/Select.svelte';
 import Input from '#lib/components/ui/Input.svelte';
 import Spinner from '#lib/components/ui/Spinner.svelte';
 import Modal from '#lib/components/ui/Modal.svelte';
 import LoadIssue from '#lib/components/admin/LoadIssue.svelte';

 const zones=[
  {value:'Asia/Jakarta',label:'WIB'},
  {value:'Asia/Makassar',label:'WITA'},
  {value:'Asia/Jayapura',label:'WIT'}
 ];
 let from=$state('');
 let to=$state('');
 let zone=$state<string>(zones.find(z=>z.value===Intl.DateTimeFormat().resolvedOptions().timeZone)?.value??'Asia/Jakarta');
 let desired=$derived(new URLSearchParams({from,to,zone}).toString());
 let applied=$state('');
 let busy=$state(false);
 let loading=$state(true);
 let loadError=$state('');
 let error=$state('');
 let confirm=$state(false);
 let signed=$state(false);
 let preview=$state('');
 let data=$state<SchoolSchedule>();
 let active=true;
 let current=$derived(applied===desired);
 let blocks=$derived(data?.blocks??[]);
 let dayCount=$derived(new Set(blocks.map(block=>block.date)).size);
 let replacement=$derived(data?.duties.some(d=>d.needs_replacement));
 let canPrint=$derived(Boolean(current&&!replacement&&data?.school.name&&!data.school.outdated&&blocks.length));
 let day=$derived(new Intl.DateTimeFormat('id-ID',{timeZone:zone,weekday:'long',day:'numeric',month:'long',year:'numeric'}));
 let clock=$derived(new Intl.DateTimeFormat('id-ID',{timeZone:zone,hour:'2-digit',minute:'2-digit',hourCycle:'h23'}));
 function span(start:string,end:string){
  const a=new Date(start),b=new Date(end);
  return clock.format(a)+' – '+(day.format(a)===day.format(b)?'':day.format(b)+' ')+clock.format(b)+' '+zones.find(z=>z.value===zone)?.label;
 }
 function waveLabel(w:MatrixWave){
  const labels:string[]=[];
  for(const label of [w.wave,w.exam,w.subject]){
   if(label&&!labels.some(x=>x.toLowerCase()===label.toLowerCase()))labels.push(label);
  }
  return labels.join(' · ');
 }
 function clear(){
  if(preview)URL.revokeObjectURL(preview);
  preview='';error='';signed=false;confirm=false;
 }
 async function load(){
  loading=true;loadError='';data=undefined;clear();
  applied=desired;
  try{data=(await apiRequest<SchoolSchedule>('/admin/supervisor-schedule?'+applied)).data}
  catch(e){loadError=getErrorMessage(e,'Jadwal gagal dimuat.')}
  finally{loading=false}
 }
 async function prepare(withImages:boolean){
  if(!data||!canPrint||busy)return;
  clear();busy=true;
  try{
   const bin=await schedulePDF(applied,data.revision,withImages);
   if(active){preview=URL.createObjectURL(bin);signed=withImages}
  }catch(e){error=getErrorMessage(e,'PDF gagal dibuat.')}
  finally{busy=false}
 }
 onMount(()=>{void load()});
 onDestroy(()=>{active=false;clear()});
</script>

<svelte:head><title>Cetak jadwal pengawas | Aether CBT</title></svelte:head>
<div class="flex min-w-0 flex-col gap-5">
 <header class="flex flex-wrap items-center justify-between gap-3">
  <h1 class="t-section">Cetak jadwal pengawas</h1>
  <LinkButton href="/admin/staffing" variant="secondary"><Icon name="arrow-left" size={16}/>Penugasan</LinkButton>
 </header>
 <form class="filters" onsubmit={e=>{e.preventDefault();void load()}}>
  <Input label="Dari tanggal" type="date" bind:value={from} max={to||undefined} disabled={busy||loading}/>
  <Input label="Sampai tanggal" type="date" bind:value={to} min={from||undefined} disabled={busy||loading}/>
  <Select label="Zona waktu" options={zones} bind:value={zone} disabled={busy||loading}/>
  <Button type="submit" variant="secondary" disabled={busy||loading}><Icon name="refresh" size={15}/>{current?'Muat ulang':'Tampilkan'}</Button>
 </form>
 {#if loading}
  <Spinner label="Memuat jadwal…"/>
 {:else if loadError}
  <LoadIssue message={loadError} retry={load}/>
 {:else if data&&current}
  {@const profile=data.school}
  {#if !blocks.length}
   <div class="panel space-y-3 py-12 text-center">
    <h2>Belum ada jadwal yang diterbitkan{from||to?' pada periode ini':''}.</h2>
    {#if from||to}
     <Button variant="secondary" onclick={()=>{from='';to='';void load()}}>Semua tanggal</Button>
    {:else}
     <LinkButton href="/admin/staffing">Atur penugasan</LinkButton>
    {/if}
   </div>
  {:else}
   <section class="panel">
    <div class="flex flex-wrap items-center justify-between gap-4">
     <div class="min-w-0 flex-1 basis-56">
      <h2 class="wrap-anywhere">{profile.name||'Nama sekolah belum diisi'}</h2>
      <p class="note mt-1">{dayCount} hari · {data.duties.length} penugasan · A4 mendatar</p>
     </div>
     {#if canPrint&&!preview}
      <div class="flex flex-wrap gap-2">
       <Button variant={data.can_sign?'secondary':'primary'} disabled={busy} onclick={()=>prepare(false)}><Icon name="file-text" size={16}/>PDF tanpa tanda tangan</Button>
       {#if data.can_sign}
        <Button disabled={busy} onclick={()=>confirm=true}><Icon name="edit" size={16}/>PDF bertanda tangan</Button>
       {/if}
      </div>
     {/if}
    </div>
    {#if replacement}
     <p role="alert" class="mt-3 text-[var(--status-danger)]">Ada pengawas yang tidak aktif.
      <a href="/admin/staffing" class="underline underline-offset-4">Ganti pengawas sebelum mencetak jadwal.</a>
     </p>
    {:else if !canPrint || !data.can_sign}
     <p class="note mt-3">
      {#if profile.outdated||!profile.name}Perbarui identitas sebelum mencetak.
      {:else}Untuk menambahkan tanda tangan, lengkapi nama, kedua tanda tangan, dan stempel.{/if}
      <a href="/admin/school-profile" class="font-medium text-[var(--accent)] underline underline-offset-4">Profil sekolah</a>
     </p>
    {/if}
    {#if error}<p class="mt-3 text-[var(--status-danger)]" role="alert">{error}</p>{/if}
    {#if busy}<Spinner label="Menyiapkan PDF…"/>{/if}
    {#if preview}
     <div class="mt-4 flex flex-wrap items-center gap-3 border-t border-[var(--border-default)] pt-4">
      <p role="status" class="mr-auto font-medium">{signed?'PDF dengan kedua tanda tangan dan stempel':'PDF tanpa tanda tangan'}</p>
      <Button variant="ghost" onclick={clear}>Ubah pilihan</Button>
      <LinkButton href={preview} rel="noopener" target="_blank" variant="secondary"><Icon name="printer" size={16}/>Lihat dan cetak</LinkButton>
      <LinkButton href={preview} download={'jadwal-pengawas-'+data.duties[0]!.start.slice(0,10)+(signed?'-ttd':'')+'.pdf'}><Icon name="download" size={16}/>Unduh PDF</LinkButton>
     </div>
    {/if}
   </section>
   {#each blocks as block (block.date+'-'+block.part)}
    {@const heading=day.format(new Date(block.date+'T12:00:00+07:00'))}
    <section class="panel schedule">
     <header class="flex flex-wrap items-center justify-between gap-2 px-4 py-3.5 sm:px-5">
      <h2>{heading}</h2>
      {#if block.parts>1}<p class="note">Kolom {block.part} dari {block.parts}</p>{/if}
     </header>
     <!-- Keyboard users need to focus and scroll through the remaining wave columns. -->
     <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
     <div class="matrix-scroll" role="region" aria-label={'Jadwal '+heading+(block.parts>1?', kelompok '+block.part:'')} tabindex="0">
      <table style:--wave-count={block.waves.length}>
       <colgroup>
        <col class="room-column"/>
        {#each block.waves as wave (wave.session)}<col/>{/each}
       </colgroup>
       <thead>
        <tr>
         <th scope="col" class="room">Ruang</th>
         {#each block.waves as wave (wave.session)}
          <th scope="col">
           <span class="wave-time">{span(wave.start,wave.end)}</span>
           <span class="wave-name">{waveLabel(wave)}</span>
          </th>
         {/each}
        </tr>
       </thead>
       <tbody>
        {#each block.rooms as row (row.room_id)}
         <tr>
          <th scope="row" class="room">{row.name}</th>
          {#each row.cells as cell}
           <td>
            {#if cell}
             <ol aria-label="Pengawas">
              <li><span class="position" aria-hidden="true">I</span>{cell.first}</li>
              <li><span class="position" aria-hidden="true">II</span>{cell.second}</li>
             </ol>
             {#if cell.needs_replacement}<span class="block mt-1 text-sm text-[var(--status-danger)]">Perlu pengganti</span>{/if}
            {:else}
             <span class="note" aria-hidden="true">—</span><span class="sr-only">Tidak ada penugasan yang diterbitkan</span>
            {/if}
           </td>
          {/each}
         </tr>
        {/each}
       </tbody>
      </table>
     </div>
    </section>
   {/each}
   <div class="grid gap-5 sm:grid-cols-2">
    <div><p class="note">Wakil kepala sekolah bidang kesiswaan</p><p class="font-medium wrap-anywhere">{profile.deputy_name||'Belum diisi'}</p></div>
    <div><p class="note">Kepala sekolah</p><p class="font-medium wrap-anywhere">{profile.principal_name||'Belum diisi'}</p></div>
   </div>
  {/if}
 {:else}
  <p class="note" role="status">Pilih Tampilkan untuk memuat jadwal.</p>
 {/if}
</div>
<Modal bind:open={confirm} title="Buat PDF bertanda tangan?" size="md">
 {#if data&&data.duties.length}
 <div class="space-y-3 wrap-anywhere">
  <p>{data.school.name} · {data.duties.length} penugasan</p>
  <p class="note">{day.format(new Date(data.duties[0]!.start))}{#if data.duties.at(-1)?.start.slice(0,10)!==data.duties[0]!.start.slice(0,10)} – {day.format(new Date(data.duties[data.duties.length-1]!.start))}{/if}</p>
  <p>PDF ini akan memuat stempel sekolah dan gambar tanda tangan:</p>
  <dl>
   <dt class="note">Kepala sekolah</dt><dd class="font-medium">{data.school.principal_name}</dd>
   <dt class="note mt-2">Wakil kepala sekolah bidang kesiswaan</dt><dd class="font-medium">{data.school.deputy_name}</dd>
  </dl>
 </div>
 {/if}
 {#snippet footer()}
  <Button variant="secondary" onclick={()=>confirm=false}>Batal</Button>
  <Button onclick={()=>prepare(true)}>Gunakan dan buat PDF</Button>
 {/snippet}
</Modal>
<style>
 .filters{display:grid;gap:1rem;align-items:end;grid-template-columns:minmax(0,1fr)}
 .filters :global(input){min-width:0;color-scheme:light}
 :global([data-theme='dark']) .filters :global(input){color-scheme:dark}
 @media(max-width:519px){.filters{grid-template-columns:repeat(2,minmax(0,1fr));gap:.625rem}.filters :global(input){padding-inline:.4rem;font-size:.8rem}}
 @media(min-width:520px){.filters{grid-template-columns:repeat(2,minmax(0,1fr))}}
 @media(min-width:810px){.filters{grid-template-columns:repeat(2,minmax(0,14rem)) 8rem auto;justify-content:start}}
 .panel{padding:1.25rem;border:1px solid var(--border-default);border-radius:1rem;background:var(--bg-surface)}
 .schedule{padding:0;overflow:hidden}
 h2{font-size:1.05rem;font-weight:600}
 .note{font-size:.875rem;color:var(--text-muted)}
 .matrix-scroll{position:relative;overflow:auto;max-width:100%;outline-offset:-3px}
 table{width:100%;min-width:calc(6rem + (var(--wave-count) * 11rem));border-collapse:separate;border-spacing:0;table-layout:fixed;text-align:left}
 .room-column{width:clamp(6rem,17%,12rem)}
 th,td{padding:.67rem .875rem;border-top:1px solid var(--border-default);overflow-wrap:anywhere;vertical-align:middle}
 th{font-weight:600}
 thead{background:var(--bg-subtle);color:var(--text-secondary);font-size:.875rem}
 tr>*+*{border-inline-start:1px solid var(--border-default)}
 .room{position:sticky;left:0;z-index:1;background:var(--bg-subtle)}
 .wave-time{display:block;font-weight:650;font-variant-numeric:tabular-nums;color:var(--text-primary)}
 .wave-name{display:block;margin-top:.18rem;font-weight:400}
 ol{display:grid;gap:.115rem;font-size:.875rem}
 li{display:grid;grid-template-columns:1.55rem 1fr}
 .position{font-size:.75rem;line-height:1.45rem;color:var(--text-muted);font-weight:500}
 @media(max-width:640px){th,td{padding:.55rem .625rem}}
</style>
