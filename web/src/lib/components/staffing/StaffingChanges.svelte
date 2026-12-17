<script lang="ts">
 import { tick } from 'svelte';
 import { apiRequest } from '#lib/api/client.js';
 import { toastState } from '#lib/stores/toast.svelte.js';
 import { dutyDate, dutyTime, dutyTitle } from '#lib/types/staffing.js';
 import { getErrorMessage } from '#lib/utils/errors.js';
 import { schoolZoneLabel, type SchoolTimezone } from '#lib/utils/format.js';
 import { permittedDecisions, type StaffingChange, type ChangeDecision } from '#lib/utils/staffingChanges.js';
 import { latestStaffingRequest } from '#lib/utils/staffingSuggestion.js';
 import PageWindow from '../admin/PageWindow.svelte';
 import Button from '../ui/Button.svelte';
 import Modal from '../ui/Modal.svelte';
 import ExchangePreview from './ExchangePreview.svelte';

 let { viewer, zone, revision, refresh, locked = false, unsaved = false }: {
  viewer: number | 'admin';
  zone: SchoolTimezone;
  revision: number;
  refresh: () => Promise<void>;
  locked?: boolean;
  unsaved?: boolean;
 } = $props();

 const admin = $derived(viewer === 'admin');
 const endpoint = $derived(admin ? '/admin/staffing-changes' : '/teacher/staffing-changes');
 const request = latestStaffingRequest();
 let rows = $state<StaffingChange[]>([]);
 let error = $state('');
 let loading = $state(false);
 let saving = $state(false);
 let history = $state(false);
 let choice = $state<{row: StaffingChange; action: ChangeDecision}>();
 let heading = $state<HTMLHeadingElement>();
 const active = $derived(rows.filter(r => r.status === 'pending_admin' || (!admin && r.status === 'pending_teacher')));
 const resolved = $derived(rows.filter(r => r.status !== 'pending_admin' && r.status !== 'pending_teacher'));
 const valid = $derived.by(() => {
  if (!choice || error || locked || unsaved) return false;
  const { row, action } = choice;
  const current = active.find(r => r.id === row.id);
  return !!current && permittedDecisions(current, viewer).includes(action);
 });
 const statusText = {
  pending_teacher: 'Menunggu guru pengganti', pending_admin: 'Menunggu persetujuan admin',
  approved: 'Disetujui admin', rejected: 'Ditolak admin', declined: 'Ditolak guru pengganti', cancelled: 'Dibatalkan'
 };
 const labels = { cancel: 'Batalkan', accept: 'Bersedia', decline: 'Tolak', approve: 'Setujui', reject: 'Tolak' };
 const titles = {
  cancel: 'Batalkan permintaan?', accept: 'Bersedia menggantikan?', decline: 'Tolak permintaan?',
  approve: 'Setujui penggantian?', reject: 'Tolak penggantian?'
 };
 function actionLabel(action: ChangeDecision, exchange: boolean) {
  if (exchange && action === 'accept') return 'Setuju tukar';
  if (exchange && action === 'approve') return 'Setujui pertukaran';
  return labels[action];
 }
 function actionTitle(action: ChangeDecision, exchange: boolean) {
  if (exchange && action === 'accept') return 'Setuju bertukar jadwal?';
  if (exchange && action === 'approve') return 'Setujui pertukaran jadwal?';
  if (exchange && action === 'reject') return 'Tolak pertukaran jadwal?';
  return titles[action];
 }
 const resultText = {
  cancel: 'Permintaan dibatalkan.', accept: 'Persetujuan Anda diteruskan ke admin.',
  decline: 'Permintaan ditolak.', reject: 'Penggantian ditolak.', approve: 'Jadwal pengawas diperbarui.'
 };
 function person(name: string, code: string) { return code ? name + ' (' + code + ')' : name; }

 async function load() {
  const current = request.begin();
  loading = true;
  try {
   const { data } = await apiRequest<StaffingChange[]>(endpoint);
   if (request.isCurrent(current)) {
    rows = data ?? [];
    error = '';
   }
  } catch (e) {
   if (request.isCurrent(current)) error = getErrorMessage(e);
  } finally { if (request.isCurrent(current)) loading = false; }
 }
 $effect(() => {
  if (revision > 0) void load();
  return () => request.invalidate();
 });

 async function decide() {
  if (!choice || saving || loading || !valid) return;
  const { row, action } = choice;
  saving = true;
  try {
   await apiRequest(endpoint + '/' + row.id + '/decision', { method: 'POST', body: { decision: action } });
   toastState.success(action === 'reject' && row.exchange ? 'Pertukaran ditolak.' : resultText[action]);
  } catch (e) {
   toastState.error(getErrorMessage(e));
  } finally {
   // A stale decision can mean the roster already changed on another device.
   await refresh();
   choice = undefined;
   saving = false;
   await tick();
   heading?.focus({ preventScroll: true });
  }
 }
</script>

{#snippet details(row: StaffingChange)}
 {@const slot = {start_at: row.start_time, end_at: row.end_time}}
 {@const title = dutyTitle({subject: row.subject, exam_name: row.exam_name, wave: row.session_name})}
 <div class="grid min-w-0 grid-cols-1 gap-label">
  <div class="grid gap-related">
   {#if row.exchange}
    <p class="t-body font-semibold">
     {#if admin}Pertukaran jadwal
     {:else if row.requester_teacher_id === viewer}Ajakan tukar ke {person(row.replacement_name, row.replacement_code)}
     {:else}Ajakan tukar dari {person(row.requester_name, row.requester_code)}{/if}
    </p>
    <ExchangePreview source={row} target={row.exchange} {zone} outcome={row.status === 'approved' ? 'applied' : row.status.startsWith('pending_') ? 'pending' : 'not-applied'}
     requester={row.requester_teacher_id === viewer ? 'Anda' : person(row.requester_name, row.requester_code)}
     recipient={row.replacement_teacher_id === viewer ? 'Anda' : person(row.replacement_name, row.replacement_code)} />
   {:else}
    <p class="t-body font-semibold">
     {#if admin}
      {person(row.replacement_name, row.replacement_code)} menggantikan {person(row.requester_name, row.requester_code)}
     {:else if row.requester_teacher_id === viewer}
      Permintaan kepada {person(row.replacement_name, row.replacement_code)}
     {:else}
      Permintaan dari {person(row.requester_name, row.requester_code)}
     {/if}
    </p>
    <div class="grid gap-label">
     <p class="t-sm">{row.room_name} · {title}</p>
     <p class="t-sm text-[var(--text-secondary)]">{dutyDate(slot, zone)} · {dutyTime(slot, zone)} {schoolZoneLabel(zone)}</p>
    </div>
   {/if}
  </div>
  {#if row.reason}<p class="t-sm">Alasan: {row.reason}</p>{/if}
  {#if row.unavailable_reason}<p class="t-sm text-[var(--status-warning)]">{row.unavailable_reason}</p>{/if}
 </div>
{/snippet}

{#snippet entries(list: StaffingChange[])}
 {#each list as row (row.id)}
  {@const actions = permittedDecisions(row, viewer)}
  <article class="flex flex-wrap items-center justify-between gap-compact border-t border-[var(--border-default)] p-field">
   <div class="min-w-0 {row.exchange ? 'flex-[1_1_30rem]' : 'flex-[1_1_20rem]'}">{@render details(row)}</div>
   <div class="flex min-w-0 flex-col gap-related sm:items-end">
    <p class="t-sm font-medium text-[var(--text-secondary)]">
     {row.status === 'pending_teacher' && row.replacement_teacher_id === viewer ? 'Menunggu jawaban Anda' :
      row.exchange && row.status === 'pending_teacher' ? 'Menunggu jawaban guru' :
      row.exchange && row.status === 'declined' ? 'Ditolak guru yang diajak' : statusText[row.status]}
    </p>
    {#if actions.length}
     <div class="flex flex-wrap gap-related">
      {#each actions as action}
       <Button size="sm" variant={action === 'approve' || action === 'accept' ? 'primary' : 'secondary'}
        disabled={loading || saving || locked || unsaved} onclick={() => choice = {row, action}}>{actionLabel(action, !!row.exchange)}</Button>
      {/each}
     </div>
    {/if}
   </div>
  </article>
 {/each}
{/snippet}

{#if error}
 <div role="alert" class="flex flex-wrap items-center gap-compact">
  <p class="t-sm text-[var(--status-danger)]">Permintaan perubahan jadwal belum dimuat. {error}</p>
  <Button size="sm" variant="secondary" disabled={loading} onclick={load}>Coba lagi</Button>
 </div>
{:else if active.length || resolved.length}
 <section aria-label="Perubahan jadwal pengawas" class="rounded-xl border border-[var(--border-default)] bg-[var(--bg-surface)] [overflow-wrap:anywhere]">
  <div class="flex flex-wrap items-center justify-between gap-related px-field py-compact">
   <h2 tabindex="-1" bind:this={heading} class="t-body font-semibold">Perubahan jadwal pengawas{active.length ? ' (' + active.length + ')' : ''}</h2>
   {#if resolved.length}
    <Button variant="ghost" size="sm" aria-expanded={history} onclick={() => history = !history}>
     {history ? 'Tutup riwayat' : 'Riwayat (' + resolved.length + ')'}
    </Button>
   {/if}
  </div>
  {#if active.length}
   {#if unsaved}
    <p class="t-sm px-field pb-compact text-[var(--status-warning)]">Simpan atau batalkan perubahan jadwal terlebih dahulu.</p>
   {:else if !admin}
    <p class="t-sm px-field pb-compact text-[var(--text-secondary)]">Jadwal hanya berubah setelah disetujui admin.</p>
   {/if}
   {#if active.length > 4}
    <PageWindow items={active} unit="permintaan" size={4}>{#snippet children(list)}{@render entries(list)}{/snippet}</PageWindow>
   {:else}
    {@render entries(active)}
   {/if}
  {/if}
  {#if history && resolved.length}
   <h3 class="t-sm border-t border-[var(--border-default)] bg-[var(--bg-subtle)] px-field py-related font-semibold">Riwayat perubahan jadwal</h3>
   {#if resolved.length > 5}
    <PageWindow items={resolved} unit="permintaan" size={5}>{#snippet children(list)}{@render entries(list)}{/snippet}</PageWindow>
   {:else}
    {@render entries(resolved)}
   {/if}
  {/if}
 </section>
{/if}

{#if choice}
 {@const action = choice.action}
 {@const exchange = !!choice.row.exchange}
 <Modal open title={actionTitle(action, exchange)} size={exchange ? 'lg' : 'sm'} closeOnBackdrop={!saving} onclose={() => choice = undefined}>
  <div class="grid grid-cols-1 gap-field [overflow-wrap:anywhere]">
   {@render details(choice.row)}
   {#if !valid && !saving}
    <p role="alert" class="t-sm text-[var(--status-warning)]">Permintaan berubah. Periksa kembali jadwal.</p>
   {:else if action === 'accept'}
    <p class="t-sm">Jadwal hanya berubah setelah disetujui admin.</p>
   {:else if action === 'approve'}
    <p class="t-sm">Jadwal kedua guru akan langsung diperbarui.</p>
   {:else}
    <p class="t-sm">Jadwal tidak berubah.</p>
   {/if}
  </div>
  {#snippet footer()}
   <Button variant="secondary" disabled={saving} onclick={() => choice = undefined}>Kembali</Button>
   <Button variant={action === 'accept' || action === 'approve' ? 'primary' : 'danger'} loading={saving}
    disabled={!valid || loading} onclick={decide}>{actionLabel(action, exchange)}</Button>
  {/snippet}
 </Modal>
{/if}
