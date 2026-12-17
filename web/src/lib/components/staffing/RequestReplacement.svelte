<script lang="ts">
 import { tick } from 'svelte';
 import { apiRequest } from '#lib/api/client.js';
 import { toastState } from '#lib/stores/toast.svelte.js';
 import { dutyDate, dutyTime, dutyTitle, type Duty } from '#lib/types/staffing.js';
 import { ApiError, getErrorMessage } from '#lib/utils/errors.js';
 import { schoolZoneLabel, type SchoolTimezone } from '#lib/utils/format.js';
 import { changePayload, exchangeOptions, type ChangeCandidate, type ChangeSlot } from '#lib/utils/staffingChanges.js';
 import Button from '../ui/Button.svelte';
 import Input from '../ui/Input.svelte';
 import Modal from '../ui/Modal.svelte';
 import Spinner from '../ui/Spinner.svelte';
 import ExchangePreview from './ExchangePreview.svelte';

 let { room, zone, eligible, close, refresh }: {
  room: Duty;
  zone: SchoolTimezone;
  eligible: boolean;
  close: () => void;
  refresh: () => Promise<void>;
 } = $props();

 type Mode = 'replace' | 'exchange';
 let mode = $state<Mode>();
 let reviewing = $state(false);
 let step = $state<HTMLHeadingElement>();
 let sequence = 0;
 let candidates = $state<ChangeCandidate[]>([]);
 let loading = $state(false);
 let saving = $state(false);
 let error = $state('');
 let failed = $state(false);
 let query = $state('');
 let reason = $state('');
 let selected = $state<number>();
 let selectedDuty = $state<number>();
 const matches = $derived(candidates.filter(t =>
  (t.full_name + ' ' + t.code).toLowerCase().includes(query.toLowerCase().trim())));
 const chosen = $derived(matches.find(t => t.id === selected));
 const duties = $derived(exchangeOptions(room, chosen?.exchange_options));
 const target = $derived(duties.find(d => d.assignment_id === selectedDuty));
 const source = $derived<ChangeSlot>({
  assignment_id: room.id, session_id: room.session_id, room_name: room.room_name,
  exam_name: room.exam_name, subject: room.subject, session_name: room.wave,
  start_time: room.start_at, end_time: room.end_at
 });
 const endpoint = '/teacher/staffing-changes';

 async function chooseMode(next?: Mode) {
  sequence++;
  mode = next;
  reviewing = false;
  failed = false;
  error = '';
  const request = next ? load() : null;
  await tick();
  step?.focus({preventScroll: true});
  await request;
 }

 async function review(open: boolean) {
  reviewing = open;
  await tick();
  step?.focus();
 }

 async function load() {
  const current = ++sequence;
  const exchange = mode === 'exchange';
  loading = true;
  failed = false;
  reviewing = false;
  selected = selectedDuty = undefined;
  query = '';
  error = '';
  try {
   const { data } = await apiRequest<ChangeCandidate[]>(endpoint + '/candidates?assignment_id=' + room.id + (exchange ? '&kind=exchange' : ''));
   if (sequence === current) candidates = (data ?? []).filter(t => !exchange || exchangeOptions(room, t.exchange_options).length);
  } catch (e) {
   if (sequence !== current) return;
   failed = true;
   error = getErrorMessage(e);
   if (e instanceof ApiError && e.status === 409) await refresh();
  } finally { if (sequence === current) loading = false; }
 }

 async function submit(event: SubmitEvent) {
  event.preventDefault();
  if (saving || loading || !mode || !eligible || !chosen || failed || (mode === 'exchange' && (!target || !reviewing))) return;
  saving = true;
  try {
   await apiRequest(endpoint, {
    method: 'POST',
    body: changePayload(room.id, chosen.id, reason, mode === 'exchange' ? target?.assignment_id : undefined)
   });
   toastState.success('Permintaan terkirim ke ' + chosen.full_name + '.');
   close();
  } catch (e) {
   error = getErrorMessage(e);
   failed = true;
  } finally {
   await refresh();
   saving = false;
  }
 }
</script>

<Modal open title="Ajukan perubahan jadwal" size={mode === 'exchange' ? 'lg' : 'md'} closeOnBackdrop={!saving} onclose={close}>
 <form class="grid grid-cols-1 gap-field [overflow-wrap:anywhere]" onsubmit={submit}>
  {#if !reviewing || failed}
   <div class="grid gap-label">
    <p class="t-body font-semibold">Jadwal Anda: {room.room_name} · {dutyTitle(room)}</p>
    <p class="t-sm text-[var(--text-secondary)]">{dutyDate(room, zone)} · {dutyTime(room, zone)} {schoolZoneLabel(zone)}</p>
   </div>
  {/if}
  {#if error}<p role="alert" class="t-sm text-[var(--status-danger)]">{error}</p>{/if}
  {#if eligible && mode && (!reviewing || failed)}
   <div class="flex items-center justify-between gap-related">
    <h3 bind:this={step} tabindex="-1" class="t-body font-semibold">{mode === 'replace' ? 'Cari pengganti' : 'Tukar jadwal'}</h3>
    <Button size="sm" variant="ghost" disabled={saving} onclick={() => chooseMode()}>Ganti pilihan</Button>
   </div>
  {/if}
  {#if !eligible}
   <p role="alert" class="t-sm">Jadwal ini tidak lagi bisa diajukan.</p>
   <Button variant="secondary" disabled={saving} onclick={close}>Tutup</Button>
  {:else if !mode}
   <div class="grid grid-cols-1 gap-related">
    <h3 bind:this={step} tabindex="-1" class="t-sm font-semibold">Pilih jenis perubahan</h3>
    <button type="button" class="ui-transition grid gap-label rounded-xl border border-[var(--border-control)] p-compact text-left hover:bg-[var(--bg-subtle)]" onclick={() => chooseMode('replace')}>
     <strong class="t-body">Cari pengganti</strong>
     <span class="t-sm text-[var(--text-secondary)]">Guru lain mengambil jadwal Anda.</span>
    </button>
    <button type="button" class="ui-transition grid gap-label rounded-xl border border-[var(--border-control)] p-compact text-left hover:bg-[var(--bg-subtle)]" onclick={() => chooseMode('exchange')}>
     <strong class="t-body">Tukar jadwal</strong>
     <span class="t-sm text-[var(--text-secondary)]">Anda dan guru lain saling bertukar satu jadwal.</span>
    </button>
   </div>
  {:else if loading}
   <Spinner label="Mencari guru yang tersedia…" />
  {:else if failed || !candidates.length}
   {#if !failed}
    <p role="status" class="t-body">{mode === 'exchange' ? 'Tidak ada jadwal yang bisa ditukar. Cari pengganti jika perlu.' : 'Tidak ada guru lain yang tersedia pada jam ini. Hubungi admin untuk penjadwalan ulang.'}</p>
   {/if}
   <div class="flex flex-wrap justify-end gap-related">
    <Button variant="secondary" onclick={close}>Tutup</Button>
    <Button disabled={saving} onclick={load}>Muat ulang daftar</Button>
   </div>
  {:else if mode === 'exchange' && reviewing && target && chosen}
   <h3 bind:this={step} tabindex="-1" class="t-body font-semibold">Pratinjau pertukaran</h3>
   <ExchangePreview {source} {target} requester="Anda" recipient={chosen.code ? chosen.full_name + ' (' + chosen.code + ')' : chosen.full_name} {zone} />
   <Input label="Alasan (opsional)" bind:value={reason} maxlength={250} disabled={saving} />
   <p class="t-sm text-[var(--text-secondary)]">Kedua jadwal berubah setelah guru yang dipilih dan admin menyetujui.</p>
   <div class="flex flex-wrap justify-end gap-related">
    <Button variant="secondary" disabled={saving} onclick={() => review(false)}>Kembali</Button>
    <Button type="submit" loading={saving}>Kirim permintaan</Button>
   </div>
  {:else}
   <fieldset disabled={saving} class="min-w-0">
    <legend class="t-sm mb-related font-semibold">{mode === 'exchange' ? 'Pilih rekan' : 'Guru pengganti'}</legend>
    {#if candidates.length > 6}
     <div class="mb-related">
      <Input type="search" aria-label="Cari guru" placeholder="Cari nama atau kode guru" bind:value={query} oninput={() => { selected = selectedDuty = undefined; }} />
     </div>
    {/if}
    <div class="max-h-48 overflow-y-auto rounded-xl border border-[var(--border-control)]">
     {#each matches as t (t.id)}
      <label class="t-body flex min-h-11 cursor-pointer items-center gap-compact border-b border-[var(--border-default)] px-compact py-related last:border-0 hover:bg-[var(--bg-subtle)] has-checked:bg-[var(--accent-soft)]">
       <input type="radio" name="pengganti" bind:group={selected} onchange={() => selectedDuty = undefined} value={t.id} class="size-4 shrink-0 accent-[var(--accent)]" />
       <span class="flex-1">{t.full_name}</span>
       {#if t.code}<span class="t-sm text-[var(--text-secondary)]">{t.code}</span>{/if}
      </label>
     {:else}
      <p role="status" class="t-sm p-compact">Guru tidak ditemukan.</p>
     {/each}
    </div>
   </fieldset>
   {#if mode === 'exchange' && chosen}
    <fieldset disabled={saving} class="min-w-0">
     <legend class="t-sm mb-related font-semibold">Pilih jadwal {chosen.full_name}</legend>
     <div class="max-h-52 overflow-y-auto rounded-xl border border-[var(--border-control)]">
      {#each duties as duty (duty.assignment_id)}
       {@const times = {start_at: duty.start_time, end_at: duty.end_time}}
       <label class="flex cursor-pointer items-center gap-compact border-b border-[var(--border-default)] p-compact last:border-0 hover:bg-[var(--bg-subtle)] has-checked:bg-[var(--accent-soft)]">
        <input type="radio" name="jadwal-pertukaran" bind:group={selectedDuty} value={duty.assignment_id} class="size-4 shrink-0 accent-[var(--accent)]" />
        <span class="grid min-w-0 gap-label">
         <strong class="t-sm font-medium">{duty.room_name} · {dutyTitle({subject: duty.subject, exam_name: duty.exam_name, wave: duty.session_name})}</strong>
         <span class="t-sm text-[var(--text-secondary)]">{dutyDate(times, zone)} · {dutyTime(times, zone)} {schoolZoneLabel(zone)}</span>
        </span>
       </label>
      {/each}
     </div>
    </fieldset>
   {/if}
   {#if mode === 'replace'}
    <Input label="Alasan (opsional)" bind:value={reason} maxlength={250} disabled={saving} />
    <p class="t-sm text-[var(--text-secondary)]">Jadwal berubah setelah guru pengganti dan admin menyetujui permintaan ini.</p>
   {/if}
   <div class="flex flex-wrap justify-end gap-related">
    <Button variant="secondary" disabled={saving} onclick={close}>Batal</Button>
    {#if mode === 'exchange'}
     <Button disabled={!target} onclick={() => review(true)}>Lihat perubahan</Button>
    {:else}
     <Button type="submit" loading={saving} disabled={!chosen}>Kirim permintaan</Button>
    {/if}
   </div>
  {/if}
 </form>
</Modal>
