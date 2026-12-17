<script lang="ts">
 import { loadSchoolTimezone } from '#lib/api/school.js';
 import { schoolZoneLabel, type SchoolTimezone } from '#lib/utils/format.js';
 import { onMount } from 'svelte';
 import { page } from '$app/state';
 import StaffingChanges from '#lib/components/staffing/StaffingChanges.svelte';
 import RequestReplacement from '#lib/components/staffing/RequestReplacement.svelte';
 import { canRequestChange } from '#lib/utils/staffingChanges.js';
 import { latestStaffingRequest } from '#lib/utils/staffingSuggestion.js';
 import TeachingWorkspace from '#lib/components/teaching/TeachingWorkspace.svelte';
 import EssayGrading from '#lib/components/admin/EssayGrading.svelte';
 import ItemAnalysis from '#lib/components/admin/ItemAnalysis.svelte';
 import { goto } from '$app/navigation';
 import { apiRequest } from '#lib/api/client.js';
 import { authState } from '#lib/stores/auth.svelte.js';
 import { toastState } from '#lib/stores/toast.svelte.js';
 import { dutyDate, dutyTitle, dutyTime, isOver, type Duty, type PersonalDuty, type Timetable } from '#lib/types/staffing.js';
 import { teacherLoginFor } from '#lib/utils/portal.js';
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
  {id: 'mengawas', label: 'Mengawas', icon: 'calendar', href: '/teacher'},
  {id: 'mengajar', label: 'Mengajar', icon: 'book', href: '/teacher?tab=mengajar'},
  {id: 'analisis', label: 'Analisis', icon: 'bar-chart', href: '/teacher?tab=analisis'}
 ] as const;
 const tab = $derived(tabs.find(t => t.id === page.url.searchParams.get('tab')) ?? tabs[0]!);
 const essayView = $derived(tab.id === 'analisis' && page.url.searchParams.get('view') === 'koreksi');
 const essayLink = $derived.by(() => {
  const url = new URL(page.url.href);
  url.searchParams.set('view', 'koreksi');
  return url.pathname + url.search;
 });
 const allowed = $derived(authState.isAuthenticated && authState.role === 'teacher');

 let rows = $state<PersonalDuty[]>([]);
 const scheduleRequest = latestStaffingRequest();
 let revision = $state(0);
 let requested = $state<Duty>();
 const viewer = $derived(authState.user?.id ?? 0);
 const eligible = $derived(rows.some(r => 'id' in r && r.id === requested?.id &&
  r.start_at === requested.start_at && r.end_at === requested.end_at && canRequestChange(r, viewer, now)));
 let busy = $state(false);
 let zone = $state<SchoolTimezone>('Asia/Jakarta');
 let error = $state('');
 let now = $state(Date.now());
 let offset = 0;
 let past = $state(false);
 let firstLoad = true;
 const name = $derived(authState.user?.full_name?.trim() || 'Guru');
 const initials = $derived(name.split(/\s+/).slice(0, 2).map(part => [...part][0]).join('').toUpperCase());
 let accountOpen = $state(false);
 let passwordOpen = $state(false);
 let passwordBusy = $state(false);
 let current = $state('');
 let next = $state('');
 let passwordError = $state('');
 const visible = $derived(rows.filter(r => isOver(r, now) === past));
 const ordered = $derived(past ? [...visible].reverse() : visible);
 const days = $derived.by(() => {
  const result = new Map<string, PersonalDuty[]>();
  for (const room of ordered) {
   const label = dutyDate(room, zone);
   if (!result.has(label)) result.set(label, []);
   result.get(label)!.push(room);
  }
  return result;
 });

 async function refresh() {
  const currentRequest = scheduleRequest.begin();
  busy = true;
  try {
   const [{ data }, loadedZone] = await Promise.all([apiRequest<Timetable>('/teacher/schedule'), loadSchoolTimezone()]);
   if (!scheduleRequest.isCurrent(currentRequest)) return;
   revision++;
   zone = loadedZone;
   rows = [...(data.rooms ?? []), ...(data.piket ?? [])]
    .sort((a, b) => Date.parse(a.start_at) - Date.parse(b.start_at) || a.session_id - b.session_id);
   offset = Date.parse(data.now) - Date.now();
   now = Date.now() + offset;
   if (firstLoad) {
    past = rows.length > 0 && rows.every(r => isOver(r, now));
    firstLoad = false;
   }
   error = '';
  } catch (e) {
   if (scheduleRequest.isCurrent(currentRequest)) error = getErrorMessage(e);
  } finally { if (scheduleRequest.isCurrent(currentRequest)) busy = false; }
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
  if (!allowed) void goto(teacherLoginFor(page.url.pathname + page.url.search), {replaceState: true});
 });
 $effect(() => {
  if (!allowed || tab.id !== 'mengawas') return;
  queueMicrotask(() => void refresh());
  const tick = setInterval(() => now = Date.now() + offset, 1000);
  const poll = setInterval(() => { if (!document.hidden && !busy) void refresh(); }, 30000);
  return () => { clearInterval(tick); clearInterval(poll); };
 });
</script>

<svelte:head><title>{essayView ? 'Koreksi esai' : tab.id === 'mengawas' ? 'Jadwal saya' : tab.label} | Aether CBT</title></svelte:head>

{#if allowed}
 <header class="bg-[var(--bg-surface)]">
  <div class="shell account">
   <BrandMark size="sm" />
   <div class="flex shrink-0 items-center gap-related sm:gap-field">
    <ThemeToggle iconOnly />
    <button class="profile ui-transition" aria-label={'Akun guru: ' + name} aria-haspopup="dialog" onclick={() => accountOpen = true}>
     <span class="initials t-sm">{initials}</span>
     <span class="t-sm hidden max-w-56 truncate sm:block">{name}</span>
     <Icon name="chevron-down" size={16} class="hidden sm:block" />
    </button>
   </div>
  </div>
 </header>
 <nav aria-label="Menu guru" class="sticky top-0 z-20 border-b border-[var(--border-default)] bg-[var(--bg-surface)]">
  <div class="shell links">
   {#each tabs as entry}
    <a href={entry.href} aria-current={entry.id === tab.id ? 'page' : undefined} class="t-sm ui-transition">
     <Icon name={entry.icon} size={16} />{entry.label}
    </a>
   {/each}
  </div>
 </nav>
 <main class="shell py-group [overflow-wrap:anywhere] sm:py-section">
  {#if tab.id === 'mengajar'}
   <TeachingWorkspace />
  {:else if essayView}
   <EssayGrading teacher />
  {:else if tab.id === 'analisis'}
   <div class="grid grid-cols-1 gap-field">
    <div class="flex justify-end">
     <a href={essayLink} class="ui-transition t-sm inline-flex min-h-10 items-center gap-related rounded-lg border border-[var(--border-control)] bg-[var(--bg-surface)] px-field font-medium hover:bg-[var(--bg-subtle)]">
      <Icon name="edit" size={16} />Koreksi esai
     </a>
    </div>
    <ItemAnalysis teacher />
   </div>
  {:else}
   <div class="grid grid-cols-1 gap-group">
    <div class="flex flex-wrap items-center justify-between gap-compact">
     <h1 class="t-section">Jadwal saya</h1>
     <Button variant="secondary" size="sm" aria-label="Segarkan" disabled={busy} onclick={() => void refresh()}><Icon name="refresh" size={16} /><span class="hidden sm:inline">Segarkan</span></Button>
    </div>
    <StaffingChanges {viewer} {zone} {revision} {refresh} locked={busy || !!error} />
    {#if requested}
     <RequestReplacement room={requested} {zone} eligible={eligible && !error} {refresh} close={() => requested = undefined} />
    {/if}
    <div class="switcher" role="group" aria-label="Status jadwal">
     {#each ['Jadwal mengawas', 'Selesai'] as title, i}
      <button class="t-sm ui-transition" aria-pressed={past === !!i} onclick={() => past = !!i}>{title}</button>
     {/each}
    </div>
    {#if error}
     <p role="alert" class="t-body text-[var(--status-danger)]">{error}</p>
    {:else if busy && !rows.length}
     <Spinner label="Memuat jadwal…" />
    {:else if !ordered.length}
     <div class="surface px-field">
      <EmptyState icon="calendar" title={past && rows.length ? 'Belum ada tugas yang selesai' : 'Belum ada jadwal mengawas'} />
     </div>
    {:else}
     {#each days as [date, rooms] (date)}
      <section class="grid grid-cols-1 gap-compact">
       <h2 class="t-body font-semibold">{date}</h2>
       <div class="surface">
        {#each rooms as row ('id' in row ? 'room-'+row.id : 'piket-'+row.session_id)}
         {@const partner = row.teacher1_id === authState.user?.id ? row.teacher2_name : row.teacher1_name}
         {@const live = !past && now >= Date.parse(row.start_at)}
         <article class:live>
          <div class="time">
           <p class="tabular t-body font-semibold">{dutyTime(row, zone)} {schoolZoneLabel(zone)}</p>
           <p class="status t-sm">{live ? 'Berlangsung' : past ? 'Selesai' : 'Terjadwal'}</p>
          </div>
          <div class="grid min-w-0 grid-cols-1 gap-label">
           <h3 class="t-body font-bold">{'room_name' in row ? row.room_name : 'Piket ujian'}</h3>
           <p class="t-body">{dutyTitle(row)}</p>
           {#if !past && row.inactive}
            <p class="t-sm text-[var(--status-warning)]">Akun {partner} nonaktif. Hubungi panitia untuk pengganti.</p>
           {:else if partner}
            <p class="t-sm flex items-center gap-related text-[var(--text-secondary)]"><Icon name="users" class="shrink-0" size={16} />Bersama {partner}</p>
           {/if}
          </div>
          {#if 'id' in row}
           <div class="grid grid-cols-1 gap-related">
            <Button variant={live ? 'primary' : 'secondary'} onclick={() => open(row, live)}>
             {live ? 'Buka ruang' : 'Dokumen ujian'}<Icon name={live ? 'arrow-right' : 'file-text'} size={16} />
            </Button>
            {#if canRequestChange(row, viewer, now)}
             <Button variant="ghost" size="sm" onclick={() => requested = row}>Ajukan pengganti</Button>
            {/if}
           </div>
          {/if}
         </article>
        {/each}
       </div>
      </section>
     {/each}
    {/if}
   </div>
  {/if}
 </main>
 <Modal bind:open={accountOpen} title="Akun guru" size="sm">
  <div class="grid grid-cols-1 gap-field">
   <p class="t-body font-semibold [overflow-wrap:anywhere]">{name}</p>
   <div class="flex flex-wrap gap-related">
    <Button variant="secondary" size="sm" onclick={() => {current = next = passwordError = ''; passwordOpen = true;}}><Icon name="key" size={16} />Ganti kata sandi</Button>
    <Button variant="ghost" size="sm" onclick={logout}><Icon name="logout" size={16} />Keluar</Button>
   </div>
  </div>
 </Modal>
 <Modal bind:open={passwordOpen} title="Ganti kata sandi" size="sm" closeOnBackdrop={!passwordBusy}>
  <form class="grid grid-cols-1 gap-field" onsubmit={changePassword}>
   <PasswordField label="Kata sandi saat ini" bind:value={current} required allowGenerate={false} />
   <div class="new-password"><PasswordField label="Kata sandi baru" bind:value={next} minlength={8} required /></div>
   {#if passwordError}<p role="alert" class="t-sm text-[var(--status-danger)]">{passwordError}</p>{/if}
   <Button type="submit" fullWidth loading={passwordBusy}>Simpan kata sandi</Button>
  </form>
 </Modal>
{/if}
<style>
 .shell { max-width: 72rem; margin-inline: auto; padding-inline: var(--spacing-section); }
 .account, .profile, .links, .links a, .time, .status { display: flex; align-items: center; }
 .account { min-height: 4rem; justify-content: space-between; gap: var(--spacing-related); }
 .profile { gap: var(--spacing-related); min-height: 2.5rem; font-weight: 600; }
 .initials { display: grid; place-items: center; width: 2.25rem; height: 2.25rem; border-radius: 50%; background: var(--accent-soft); color: var(--accent); }
 .profile:hover, .links a:hover { color: var(--accent); }
 .links { gap: var(--spacing-section); }
 .links a { min-height: 3rem; gap: var(--spacing-related); font-weight: 600; border-bottom: 2px solid transparent; color: var(--text-secondary); }
 .links a[aria-current] { color: var(--accent); border-color: currentColor; }
 .switcher { display: inline-flex; width: fit-content; padding: var(--spacing-label); background: var(--bg-subtle); border-radius: .75rem; border: 1px solid var(--border-default); }
 .switcher button { color: var(--text-secondary); padding-inline: var(--spacing-field); min-height: 2.25rem; border-radius: .5rem; font-weight: 500; }
 .switcher [aria-pressed=true] { background: var(--bg-surface); color: var(--text-primary); box-shadow: var(--shadow-surface); }
 .surface { background: var(--bg-surface); border-radius: .75rem; border: 1px solid var(--border-default); }
 article { display: grid; grid-template-columns: 10rem minmax(0,1fr) auto; gap: var(--spacing-group); align-items: center; padding: var(--spacing-group); }
 article + article { border-top: 1px solid var(--border-default); }
 .time { flex-direction: column; align-items: flex-start; gap: var(--spacing-label); }
 .status { gap: var(--spacing-related); color: var(--text-secondary); }
 .live .status { color: var(--accent); font-weight: 600; }
 .live .status::before { content: ''; background: currentColor; width: .5rem; height: .5rem; border-radius: 50%; }
 main :global(:focus-visible) { scroll-margin-top: 4rem; }
 .new-password :global(.flex-1), .new-password :global(input) { min-width: 0; }
 @media (max-width: 42rem) {
  .shell { padding-inline: var(--spacing-field); }
  .links { gap: var(--spacing-related); justify-content: space-between; }
  article { grid-template-columns: minmax(0,1fr); gap: var(--spacing-field); padding: var(--spacing-field); }
  .time { flex-flow: row wrap; align-items: center; justify-content: space-between; }
 }
 @media (max-width: 22rem) {
  .account { padding-inline: var(--spacing-related); }
  .links a { gap: var(--spacing-label); }
  .links a :global(svg) { display: none; }
 }
</style>
