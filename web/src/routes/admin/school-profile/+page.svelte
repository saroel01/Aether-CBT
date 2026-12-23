<script lang="ts">
 import {onMount,onDestroy} from 'svelte';
 import {authState} from '#lib/stores/auth.svelte.js';
 import {beforeNavigate} from '$app/navigation';
 import { apiRequest } from '#lib/api/client.js';
 import { SCHOOL_TIMEZONES, normalizeSchoolTimezone, type SchoolIdentity, type SchoolImage, type SchoolProfile } from '#lib/api/school.js';
 import { getErrorMessage } from '#lib/utils/errors.js';
 import { toastState } from '#lib/stores/toast.svelte.js';
 import LoadIssue from '#lib/components/admin/LoadIssue.svelte';
 import Button from '#lib/components/ui/Button.svelte';
 import LinkButton from '#lib/components/ui/LinkButton.svelte';
 import Input from '#lib/components/ui/Input.svelte';
 import Select from '#lib/components/ui/Select.svelte';
 import Icon from '#lib/components/ui/Icon.svelte';
 import Modal from '#lib/components/ui/Modal.svelte';
 import ConfirmDialog from '#lib/components/ui/ConfirmDialog.svelte';
 import Spinner from '#lib/components/ui/Spinner.svelte';

 const root='/admin/school-profile';
 const empty:SchoolIdentity={version:0,name:'',address:'',timezone:'Asia/Jakarta',principal_id:0,principal_name:'',deputy_id:0,deputy_name:''};
 const labels:Record<SchoolImage,string>={logo:'Logo sekolah',principal:'Tanda tangan kepala sekolah',deputy:'Tanda tangan wakil kepala sekolah',stamp:'Stempel sekolah'};
 const slots=Object.keys(labels) as SchoolImage[];
 let saved=$state<SchoolProfile>();
 let notice='';
 function success(text:string){
  if(notice)toastState.dismiss(notice);
  notice=toastState.success(text,2400);
 }
 let form=$state<SchoolIdentity>({...empty});
 let busy=$state(false);
 let loadError=$state('');
 let confirmSave=$state(false);
 let imageOpen=$state(false);
 let slot=$state<SchoolImage>('logo');
 let localURL=$state('');
 let file=$state<File>();
 let imageError=$state('');
 let changed=$derived(Boolean(saved)&&Object.keys(empty).some(k=>form[k as keyof SchoolIdentity]!==saved?.[k as keyof SchoolIdentity]));
 let options=$derived([{value:0,label:'Ketik nama sendiri'},...(saved?.teachers??[]).map(t=>({value:t.id,label:t.name}))]);
 let invalidated=$derived(slots.filter(k=>saved?.assets[k]&&k!=='logo'&&(
   form.name.trim()!==saved.name||
   (k==='principal'&&(form.principal_id!==saved.principal_id||form.principal_name.trim()!==saved.principal_name))||
   (k==='deputy'&&(form.deputy_id!==saved.deputy_id||form.deputy_name.trim()!==saved.deputy_name)))));
 function setProfile(p:SchoolProfile){
  saved=p;
  const {name,address,principal_id,principal_name,deputy_id,deputy_name,version}=p;
  const timezone=normalizeSchoolTimezone(p.timezone);
  saved={...p,timezone};
  form={name,address,timezone,principal_id,principal_name,deputy_id,deputy_name,version};
  for (const id of ['principal','deputy'] as const){
   const teacher=p.teachers?.find(t=>t.id===(id==='principal'?p.principal_id:p.deputy_id));
   if(id==='principal'&&principal_id){form.principal_id=teacher?.id??0;form.principal_name=teacher?.name??''}
   if(id==='deputy'&&deputy_id){form.deputy_id=teacher?.id??0;form.deputy_name=teacher?.name??''}
  }
 }
 async function load(){
  busy=true;loadError='';
  try{setProfile((await apiRequest<SchoolProfile>(root)).data)}
  catch(e){loadError=getErrorMessage(e,'Profil sekolah tidak dapat dimuat.')}
  finally{busy=false}
 }
 async function save(){
  busy=true;
  try{setProfile((await apiRequest<SchoolProfile>(root,{method:'PUT',body:form})).data);success('Profil sekolah disimpan.')}
  catch(e){toastState.error(getErrorMessage(e,'Profil gagal disimpan.'))}
  finally{busy=false;confirmSave=false}
 }
 function closeImage(){
  if(localURL)URL.revokeObjectURL(localURL);
  localURL='';file=undefined;imageError='';imageOpen=false;
 }
 function preview(key:SchoolImage,selected?:File){
  closeImage();slot=key;
  if(selected){
   if(!['image/png','image/jpeg'].includes(selected.type)||selected.size>2097152){toastState.error('Gunakan PNG atau JPEG hingga 2 MB.');return}
   file=selected;localURL=URL.createObjectURL(selected);
  }
  imageOpen=true;
 }
 async function saveImage(){
  if(!saved||changed)return;
  busy=true;imageError='';
  const body=file?new FormData():undefined;
  if(file)body?.append('file',file);
  try{
   const res=await apiRequest<SchoolProfile>(root+'/'+slot+'?version='+saved.version,{method:file?'POST':'DELETE',body});
   setProfile(res.data);success(labels[slot]+(file?' disimpan.':' dihapus.'));closeImage();
  }catch(e){imageError=getErrorMessage(e,'Gambar gagal diproses.')}
  finally{busy=false}
 }
 function owner(k:SchoolImage){
  return k==='principal'?saved?.principal_name:k==='deputy'?saved?.deputy_name:saved?.name
 }
 onMount(()=>{void load()});
 onDestroy(()=>{closeImage();if(notice)toastState.dismiss(notice)});
 beforeNavigate(({cancel,willUnload})=>{
  if(authState.isAuthenticated&&changed&&(willUnload||!window.confirm('Tinggalkan perubahan profil yang belum disimpan?')))cancel();
 });
</script>

<svelte:head><title>Profil sekolah | Aether CBT</title></svelte:head>
<div class="flex flex-col gap-6">
 <header class="flex flex-wrap items-center justify-between gap-3">
  <h1 class="t-section">Profil sekolah</h1>
  <LinkButton variant="secondary" href="/admin/supervisor-schedule"><Icon name="printer" size={16}/>Cetak jadwal</LinkButton>
 </header>
 {#if loadError}<LoadIssue message={loadError} retry={load}/>
 {:else if !saved}<Spinner label="Memuat profil sekolah…"/>
 {:else}
 <div class="grid items-start gap-6 xl:grid-cols-[1.08fr_1fr]">
  <form class="panel" onsubmit={e=>{e.preventDefault();if(invalidated.length)confirmSave=true;else void save()}}>
   <h2>Identitas sekolah</h2>
   <Input label="Nama sekolah" required maxlength={140} bind:value={form.name} disabled={busy}/>
   <Input label="Alamat" maxlength={240} bind:value={form.address} disabled={busy}/>
   <Select label="Zona waktu resmi sekolah" options={SCHOOL_TIMEZONES.map(z=>({value:z.value,label:z.label}))} bind:value={form.timezone} disabled={busy}/>
   <h2 class="border-t border-[var(--border-default)] pt-5">Penanda tangan jadwal</h2>
   {#if saved.outdated}<p class="note" role="alert">Data guru berubah. Periksa kembali kedua nama sebelum menyimpan.</p>{/if}
   {#if options.length>1}
    <Select label="Kepala sekolah" {options} bind:value={form.principal_id} disabled={busy} onchange={v=>form.principal_name=saved?.teachers?.find(t=>t.id===v)?.name??''}/>
   {/if}
   {#if !form.principal_id}
    <Input label="Nama kepala sekolah" bind:value={form.principal_name} maxlength={120} disabled={busy}/>
   {/if}
   {#if options.length>1}
    <Select label="Wakil kepala sekolah bidang kesiswaan" {options} bind:value={form.deputy_id} disabled={busy} onchange={v=>form.deputy_name=saved?.teachers?.find(t=>t.id===v)?.name??''}/>
   {/if}
   {#if !form.deputy_id}
    <Input label="Nama wakil kepala sekolah bidang kesiswaan" bind:value={form.deputy_name} maxlength={120} disabled={busy}/>
   {/if}
   <div class="flex flex-wrap justify-end gap-2 pt-1">
    {#if changed&&!saved.outdated}<Button variant="ghost" disabled={busy} onclick={()=>saved&&setProfile(saved)}>Batal</Button>{/if}
    <Button type="submit" loading={busy&&!imageOpen} disabled={!changed||!form.name.trim()}>Simpan profil</Button>
   </div>
  </form>
  <section class="panel">
   <div>
    <h2>Logo, tanda tangan, dan stempel</h2>
    <p class="note mt-1">PNG atau JPEG hingga 2 MB.</p>
   </div>
   {#if changed||!saved.name||saved.outdated}<p class="note" role="status">Simpan profil sebelum mengunggah gambar.</p>{/if}
   {#each slots as k}
    {@const disabled=busy||changed||saved.outdated||!saved.name}
    <div class="flex flex-wrap items-center justify-between gap-3 border-t border-[var(--border-default)] pt-4">
     <div class="min-w-0 flex-1 basis-44">
      <h3 class="t-body font-medium">{labels[k]}</h3>
      {#if !owner(k)&&(k==='principal'||k==='deputy')}<p class="note">Nama belum diisi</p>
      {:else if saved.assets[k]}<p class="ready"><Icon name="check" size={15}/>Tersimpan</p>
      {:else}<p class="note">Belum diunggah</p>{/if}
     </div>
     <div class="flex items-center gap-1">
      <input type="file" class="hidden" accept="image/png,image/jpeg" id={"img-"+k} aria-label={labels[k]} disabled={disabled||!owner(k)}
       onchange={e=>{const el=e.currentTarget;const f=el.files?.[0];el.value='';if(f)preview(k,f)}}/>
      {#if saved.assets[k]}<Button size="sm" variant="ghost" aria-label={'Hapus '+labels[k]} disabled={busy||changed} onclick={()=>preview(k)}>Hapus</Button>{/if}
      <Button size="sm" variant="secondary" aria-label={(saved.assets[k]?'Ganti ':'Unggah ')+labels[k]} disabled={disabled||!owner(k)}
       onclick={()=>document.getElementById("img-"+k)?.click()}><Icon name="upload" size={15}/>{saved.assets[k]?'Ganti':'Unggah'}</Button>
     </div>
    </div>
   {/each}
  </section>
 </div>
 {/if}
</div>
<ConfirmDialog bind:open={confirmSave} title="Perbarui identitas?" message={'Gambar yang terkait dengan identitas lama akan dihapus: '+invalidated.map(k=>labels[k].toLowerCase()).join(', ')+'.'} confirmLabel="Perbarui" loading={busy} onconfirm={save}/>
<Modal bind:open={imageOpen} title={file?labels[slot]:'Hapus '+labels[slot].toLowerCase()+'?'} onclose={closeImage} closeOnBackdrop={!busy} size="sm">
 <p class="t-body font-medium break-words">{owner(slot)}</p>
 {#if file}
  <img src={localURL} alt={labels[slot]} class="mt-4 h-40 w-full rounded-lg border border-[var(--border-default)] bg-white object-contain p-4" onerror={()=>imageError='Gambar tidak dapat ditampilkan.'}/>
 {/if}
 {#if imageError}<p role="alert" class="mt-3 text-[var(--status-danger)]">{imageError}</p>{/if}
 {#snippet footer()}
  <Button variant="secondary" disabled={busy} onclick={closeImage}>Batal</Button>
  <Button variant={file?'primary':'danger'} loading={busy} onclick={saveImage}>{file?'Simpan gambar':'Hapus'}</Button>
 {/snippet}
</Modal>
<style>
 .panel{min-width:0;display:flex;flex-direction:column;gap:1.125rem;background:var(--bg-surface);border:1px solid var(--border-default);border-radius:.875rem;box-shadow:var(--shadow-card);padding:clamp(1rem,2vw,1.5rem)}
 h2{font-size:var(--text-body);font-weight:600}
 .note,.ready{font-size:var(--text-sm);color:var(--text-muted)}
 .ready{display:flex;align-items:center;gap:.25rem;color:var(--accent)}
</style>
