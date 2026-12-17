<script lang="ts">
 import { onMount } from 'svelte';
 import { apiRequest } from '#lib/api/client.js';
 import { toastState } from '#lib/stores/toast.svelte.js';
 import { dutyDate, dutyTime, dutyTitle, type Duty } from '#lib/types/staffing.js';
 import { ApiError, getErrorMessage } from '#lib/utils/errors.js';
 import { schoolZoneLabel, type SchoolTimezone } from '#lib/utils/format.js';
 import type { ChangeCandidate } from '#lib/utils/staffingChanges.js';
 import Button from '../ui/Button.svelte';
 import Input from '../ui/Input.svelte';
 import Modal from '../ui/Modal.svelte';
 import Spinner from '../ui/Spinner.svelte';

 let { room, zone, eligible, close, refresh }: {
  room: Duty;
  zone: SchoolTimezone;
  eligible: boolean;
  close: () => void;
  refresh: () => Promise<void>;
 } = $props();

 let candidates = $state<ChangeCandidate[]>([]);
 let loading = $state(true);
 let saving = $state(false);
 let error = $state('');
 let failed = $state(false);
 let query = $state('');
 let reason = $state('');
 let selected = $state<number>();
 const matches = $derived(candidates.filter(t =>
  (t.full_name + ' ' + t.code).toLowerCase().includes(query.toLowerCase().trim())));
 const chosen = $derived(matches.find(t => t.id === selected));
 const endpoint = '/teacher/staffing-changes';

 async function load() {
  loading = true;
  failed = false;
  selected = undefined;
  query = '';
  error = '';
  try {
   candidates = (await apiRequest<ChangeCandidate[]>(endpoint + '/candidates?assignment_id=' + room.id)).data ?? [];
  } catch (e) {
   failed = true;
   error = getErrorMessage(e);
   if (e instanceof ApiError && e.status === 409) await refresh();
  } finally { loading = false; }
 }
 onMount(() => { void load(); });

 async function submit(event: SubmitEvent) {
  event.preventDefault();
  if (saving || loading || !eligible || !chosen || failed) return;
  saving = true;
  try {
   await apiRequest(endpoint, { method: 'POST', body: {
    assignment_id: room.id, replacement_teacher_id: chosen.id, reason: reason.trim()
   }});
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

<Modal open title="Ajukan pengganti" closeOnBackdrop={!saving} onclose={close}>
 <form class="grid grid-cols-1 gap-field [overflow-wrap:anywhere]" onsubmit={submit}>
  <div class="grid gap-label">
   <p class="t-body font-semibold">{room.room_name} · {dutyTitle(room)}</p>
   <p class="t-sm text-[var(--text-secondary)]">{dutyDate(room, zone)} · {dutyTime(room, zone)} {schoolZoneLabel(zone)}</p>
  </div>
  {#if error}<p role="alert" class="t-sm text-[var(--status-danger)]">{error}</p>{/if}
  {#if !eligible}
   <p role="alert" class="t-sm">Jadwal ini tidak lagi tersedia untuk penggantian.</p>
   <Button variant="secondary" onclick={close}>Tutup</Button>
  {:else if loading}
   <Spinner label="Mencari guru yang tersedia…" />
  {:else if failed || !candidates.length}
   {#if !failed}<p role="status" class="t-body">Tidak ada guru lain yang tersedia pada jam ini. Hubungi admin untuk penjadwalan ulang.</p>{/if}
   <div class="flex flex-wrap justify-end gap-related">
    <Button variant="secondary" onclick={close}>Tutup</Button>
    <Button disabled={saving} onclick={load}>Muat ulang daftar</Button>
   </div>
  {:else}
   <fieldset disabled={saving} class="min-w-0">
    <legend class="t-sm mb-related font-semibold">Guru pengganti</legend>
    {#if candidates.length > 6}
     <div class="mb-related">
      <Input type="search" aria-label="Cari guru" placeholder="Cari nama atau kode guru" bind:value={query} oninput={() => selected = undefined} />
     </div>
    {/if}
    <div class="max-h-48 overflow-y-auto rounded-xl border border-[var(--border-control)]">
     {#each matches as t (t.id)}
      <label class="t-body flex min-h-11 cursor-pointer items-center gap-compact border-b border-[var(--border-default)] px-compact py-related last:border-0 hover:bg-[var(--bg-subtle)] has-checked:bg-[var(--accent-soft)]">
       <input type="radio" name="pengganti" bind:group={selected} value={t.id} class="size-4 shrink-0 accent-[var(--accent)]" />
       <span class="flex-1">{t.full_name}</span>
       {#if t.code}<span class="t-sm text-[var(--text-secondary)]">{t.code}</span>{/if}
      </label>
     {:else}
      <p role="status" class="t-sm p-compact">Guru tidak ditemukan.</p>
     {/each}
    </div>
   </fieldset>
   <Input label="Alasan (opsional)" bind:value={reason} maxlength={250} disabled={saving} />
   <p class="t-sm text-[var(--text-secondary)]">Jadwal berubah setelah guru pengganti dan admin menyetujui permintaan ini.</p>
   <div class="flex flex-wrap justify-end gap-related">
    <Button variant="secondary" disabled={saving} onclick={close}>Batal</Button>
    <Button type="submit" loading={saving} disabled={!chosen}>Kirim permintaan</Button>
   </div>
  {/if}
 </form>
</Modal>
