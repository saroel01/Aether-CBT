<script lang="ts">
 import { onMount } from 'svelte';
 import { page } from '$app/state';
 import TeachingWorkspace from '#lib/components/teaching/TeachingWorkspace.svelte';
 import ItemAnalysis from '#lib/components/admin/ItemAnalysis.svelte';
 import { goto } from '$app/navigation';
 import { apiRequest } from '#lib/api/client.js';
 import { authState } from '#lib/stores/auth.svelte.js';
 import { toastState } from '#lib/stores/toast.svelte.js';
 import { dutyDate, dutyTitle, dutyTime, isOver, type Duty, type Timetable } from '#lib/types/staffing.js';
 import { getErrorMessage } from '#lib/utils/errors.js';
 import Button from '#lib/components/ui/Button.svelte';
 import BrandMark from '#lib/components/ui/BrandMark.svelte';
 import Modal from '#lib/components/ui/Modal.svelte';
 import PasswordField from '#lib/components/ui/PasswordField.svelte';
 import ThemeToggle from '#lib/components/ui/ThemeToggle.svelte';
 import Icon from '#lib/components/ui/Icon.svelte';
 import Spinner from '#lib/components/ui/Spinner.svelte';
 import EmptyState from '#lib/components/ui/EmptyState.svelte';

 const tabs = [
  {id: 'mengawas', label: 'Mengawas', href: '/teacher'},
  {id: 'mengajar', label: 'Mengajar', href: '/teacher?tab=mengajar'},
  {id: 'analisis', label: 'Analisis', href: '/teacher?tab=analisis'}
 ];
 const tab = $derived(tabs.find(t => t.id === page.url.searchParams.get('tab')) ?? tabs[0]!);
 const allowed = $derived(authState.isAuthenticated && authState.role === 'teacher');

 let rows = $state<Duty[]>([]);
 let busy = $state(false);
 let error = $state('');
 let now = $state(Date.now());
 let offset = 0;
 let past = $state(false);
 let firstLoad = true;
 let passwordOpen = $state(false);
 let passwordBusy = $state(false);
 let current = $state('');
 let next = $state('');
 let passwordError = $state('');
 const visible = $derived(rows.filter(r => isOver(r, now) === past));
 const ordered = $derived(past ? [...visible].reverse() : visible);

 async function refresh() {
  if (busy) return;
  busy = true;
  try {
   const { data } = await apiRequest<Timetable>('/teacher/schedule');
   rows = data.rooms;
   offset = Date.parse(data.now) - Date.now();
   now = Date.now() + offset;
   if (firstLoad) {
    past = rows.length > 0 && rows.every(r => isOver(r, now));
    firstLoad = false;
   }
   error = '';
  } catch (e) {
   error = getErrorMessage(e);
  } finally { busy = false; }
 }

 function open(row: Duty, live: boolean) {
  authState.setStaffing(row.id);
  void goto(live ? '/supervisor' : '/supervisor/documents');
 }
 function logout() {
  authState.logout();
  void goto('/teacher/login', { replaceState: true });
 }
 async function changePassword(e: SubmitEvent) {
  e.preventDefault();
  passwordBusy = true;
  passwordError = '';
  try {
   await apiRequest('/me', {method: 'PUT', raw401: true, body: {current_password: current, new_password: next}});
   toastState.success('Kata sandi diperbarui. Silakan masuk kembali.');
   logout();
  } catch (e) { passwordError = getErrorMessage(e, 'Kata sandi belum diubah.', 'password'); }
  finally { passwordBusy = false; }
 }
 onMount(() => {
  if (!allowed) void goto('/teacher/login', {replaceState: true});
 });
 $effect(() => {
  if (!allowed || tab.id !== 'mengawas') return;
  queueMicrotask(() => void refresh());
  const tick = setInterval(() => now = Date.now() + offset, 1000);
  const poll = setInterval(() => { if (!document.hidden) void refresh(); }, 30000);
  return () => { clearInterval(tick); clearInterval(poll); };
 });
</script>

<svelte:head><title>{tab.id === 'mengawas' ? 'Jadwal saya' : tab.label} | Aether CBT</title></svelte:head>

{#if allowed}
<header class="border-b border-[var(--border-default)] bg-[var(--bg-surface)]">
 <div class="mx-auto flex min-h-16 max-w-5xl flex-wrap items-center justify-between gap-2 px-4 py-2 sm:px-8">
  <BrandMark size="sm" />
  <div class="flex items-center gap-1">
   <ThemeToggle iconOnly />
   <Button variant="ghost" size="sm" aria-label="Ganti kata sandi" onclick={() => {current = next = passwordError = ''; passwordOpen = true;}}><Icon name="key" size={16} /><span class="hidden sm:inline">Ganti sandi</span></Button>
   <Button variant="ghost" size="sm" aria-label="Keluar" onclick={logout}><Icon name="logout" size={16} /><span class="hidden sm:inline">Keluar</span></Button>
  </div>
 </div>
 <div class="mx-auto flex max-w-5xl flex-wrap-reverse items-center justify-between gap-x-5 px-4 sm:px-8">
  <nav aria-label="Menu guru" class="flex gap-4 sm:gap-7">
   {#each tabs as entry}
    <a href={entry.href} aria-current={entry.id === tab.id ? 'page' : undefined} class="tab t-sm" class:current={entry.id === tab.id}>{entry.label}</a>
   {/each}
  </nav>
  <p class="t-sm truncate py-1 text-[var(--text-secondary)]">{authState.user?.full_name}</p>
 </div>
</header>
<main class="mx-auto max-w-5xl px-4 py-6 [overflow-wrap:anywhere] sm:px-8 sm:py-8">
 {#if tab.id === 'mengajar'}
  <TeachingWorkspace />
 {:else if tab.id === 'analisis'}
  <ItemAnalysis teacher />
 {:else}
 <div class="flex flex-wrap items-center justify-between gap-3">
  <h1 class="t-section">Jadwal saya</h1>
  <Button variant="secondary" size="sm" disabled={busy} onclick={() => void refresh()}><Icon name="refresh" size={16} />Segarkan</Button>
 </div>
 <div class="mt-6 flex gap-5 border-b border-[var(--border-default)]">
  {#each ['Jadwal mengawas','Selesai'] as title, i}
   <button class="tab" class:current={past === !!i} aria-pressed={past === !!i} onclick={() => past = !!i}>{title}</button>
  {/each}
 </div>
 {#if error}
  <p role="alert" class="my-5 text-[var(--status-danger)]">{error}</p>
 {:else if busy && !rows.length}
  <Spinner label="Memuat jadwal…" />
 {:else if !ordered.length}
  <EmptyState icon="calendar" title={past ? 'Belum ada tugas yang selesai' : 'Belum ada jadwal mengawas'} />
 {:else}
  {#each ordered as row, i (row.id)}
   {@const partner = row.teacher1_id === authState.user?.id ? row.teacher2_name : row.teacher1_name}
   {@const live = !past && now >= Date.parse(row.start_at)}
   {#if !i || dutyDate(ordered[i-1]!) !== dutyDate(row)}
    <h2 class="t-body mb-3 mt-7 font-semibold">{dutyDate(row)}</h2>
   {/if}
   <article class:live class="mb-3 grid items-center gap-4 rounded-xl border border-[var(--border-default)] bg-[var(--bg-surface)] p-5 sm:grid-cols-[auto_1fr_auto] sm:gap-7 sm:p-6">
    <div>
     <p class="tabular text-lg font-semibold">{dutyTime(row)}</p>
     <p class="t-sm mt-1 text-[var(--text-secondary)]">{live ? 'Sedang berlangsung' : past ? 'Selesai' : 'Terjadwal'}</p>
    </div>
    <div>
     <h3 class="text-lg font-semibold">{row.room_name}</h3>
     <p class="t-body mt-1">{dutyTitle(row)}</p>
     {#if !past && row.inactive}
      <p class="t-sm mt-2 text-[var(--status-warning)]">Akun {partner} nonaktif. Hubungi panitia untuk pengganti.</p>
     {:else}
      <p class="t-sm mt-2 text-[var(--text-secondary)]">Bersama {partner}</p>
     {/if}
    </div>
     <Button variant={live ? 'primary' : 'secondary'} onclick={() => open(row, live)}>{live ? 'Buka ruang' : 'Dokumen ujian'}<Icon name="arrow-right" size={16} /></Button>
   </article>
  {/each}
 {/if}
 {/if}
</main>
<Modal bind:open={passwordOpen} title="Ganti kata sandi" size="sm">
 <form class="space-y-4" onsubmit={changePassword}>
  <PasswordField label="Kata sandi saat ini" bind:value={current} required allowGenerate={false} />
  <PasswordField label="Kata sandi baru" bind:value={next} minlength={8} required />
  {#if passwordError}<p role="alert" class="t-sm text-[var(--status-danger)]">{passwordError}</p>{/if}
  <Button type="submit" fullWidth loading={passwordBusy}>Simpan kata sandi</Button>
 </form>
</Modal>
{/if}
<style>
 .tab { color:var(--text-secondary); border-bottom:2px solid transparent; font-weight:500; padding-block:.8rem; cursor:pointer }
 .current { color:var(--accent); border-color:var(--accent) }
 .live { border-color:var(--accent); box-shadow:inset 3px 0 0 var(--accent) }
 .live .tabular { color:var(--accent) }
</style>
