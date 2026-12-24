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
 import QuizWorkspace from '#lib/components/quiz/QuizWorkspace.svelte';
 import QuizPage from '#lib/components/quiz/QuizPage.svelte';
 import TryoutList from '#lib/components/tryout/TryoutList.svelte';
 import TryoutPage from '#lib/components/tryout/TryoutPage.svelte';
 import EssayGrading from '#lib/components/admin/EssayGrading.svelte';
 import ScoreRecap from '#lib/components/admin/ScoreRecap.svelte';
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
 import AccountMenu from '#lib/components/ui/AccountMenu.svelte';
 import PageHead from '#lib/components/ui/PageHead.svelte';
 import SegmentedControl from '#lib/components/ui/SegmentedControl.svelte';
 import StatusBadge from '#lib/components/ui/StatusBadge.svelte';
 import SubjectMark from '#lib/components/ui/SubjectMark.svelte';
import { dutySubject } from '#lib/utils/subject.js';
 import Icon from '#lib/components/ui/Icon.svelte';
 import Spinner from '#lib/components/ui/Spinner.svelte';
 import EmptyState from '#lib/components/ui/EmptyState.svelte';

 const tabs = [
  {id: 'mengawas', label: 'Mengawas', icon: 'calendar', href: '/teacher'},
  {id: 'mengajar', label: 'Mengajar', icon: 'book', href: '/teacher?tab=mengajar'},
  {id: 'ulangan', label: 'Ulangan', icon: 'edit', href: '/teacher?tab=ulangan'},
  {id: 'nilai', label: 'Nilai', icon: 'file-text', href: '/teacher?tab=nilai'},
  {id: 'analisis', label: 'Analisis', icon: 'bar-chart', href: '/teacher?tab=analisis'}
 ] as const;
 const tab = $derived(tabs.find(t => t.id === page.url.searchParams.get('tab')) ?? tabs[0]!);
 const tryoutView = $derived(tab.id === 'nilai' && page.url.searchParams.get('view') === 'tryout');
 const pageId = $derived(Number(page.url.searchParams.get('id')) || 0);
 const quizId = $derived(tab.id === 'ulangan' ? pageId : 0);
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
 let passwordOpen = $state(false);
 let passwordBusy = $state(false);
 let current = $state('');
 let next = $state('');
 let passwordError = $state('');
 const visible = $derived(rows.filter(r => isOver(r, now) === past));
 const ordered = $derived(past ? [...visible].reverse() : visible);
 // The duty that is running, or the next one, leads the page.
 const lead = $derived(past ? undefined : visible.find((r): r is Duty => 'id' in r));
 const days = $derived.by(() => {
  const result = new Map<string, PersonalDuty[]>();
  for (const room of ordered.filter(r => r !== lead)) {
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
 <header class="bar">
  <div class="shell top">
   <BrandMark size="sm" />
   <nav aria-label="Menu guru">
    {#each tabs as entry}
     <a href={entry.href} aria-current={entry.id === tab.id ? 'page' : undefined} class="t-sm ui-transition">
      <Icon name={entry.icon} size={16} />{entry.label}
     </a>
    {/each}
   </nav>
   <AccountMenu {name} onlogout={logout}
    actions={[{ label: 'Ganti kata sandi', icon: 'key', onselect: () => { current = next = passwordError = ''; passwordOpen = true; } }]} />
  </div>
 </header>
 <main class="shell py-group [overflow-wrap:anywhere] sm:py-section">
  {#if tab.id === 'mengajar'}
   <TeachingWorkspace />
  {:else if tab.id === 'ulangan'}
   {#if quizId}{#key quizId}<QuizPage id={quizId} />{/key}{:else}<QuizWorkspace />{/if}
  {:else if tryoutView}
   {#if pageId}{#key pageId}<TryoutPage id={pageId} teacher />{/key}{:else}<TryoutList teacher />{/if}
  {:else if tab.id === 'nilai'}
   <ScoreRecap teacher />
  {:else if essayView}
   <EssayGrading teacher />
  {:else if tab.id === 'analisis'}
   <ItemAnalysis teacher essays={essayLink} />
  {:else}
   <div class="grid grid-cols-1 gap-6">
    <PageHead title="Jadwal saya">
     <SegmentedControl compact ariaLabel="Status jadwal" value={past ? 'past' : 'next'} onchange={value => past = value === 'past'}
      options={[{ value: 'next', label: 'Mendatang' }, { value: 'past', label: 'Selesai' }]} />
     <Button variant="secondary" aria-label="Segarkan" disabled={busy} onclick={() => void refresh()}><Icon name="refresh" size={16} /></Button>
    </PageHead>
    <StaffingChanges {viewer} {zone} {revision} {refresh} locked={busy || !!error} />
    {#if requested}
     <RequestReplacement room={requested} {zone} eligible={eligible && !error} {refresh} close={() => requested = undefined} />
    {/if}
    {#if error}
     <p role="alert" class="t-body text-[var(--status-danger)]">{error}</p>
    {:else if busy && !rows.length}
     <Spinner label="Memuat jadwal…" />
    {:else if !ordered.length}
     <div class="card px-field">
      <EmptyState icon="calendar" title={past && rows.length ? 'Belum ada tugas yang selesai' : 'Belum ada jadwal mengawas'} />
     </div>
    {:else}
     {#if lead}
      {@const live = now >= Date.parse(lead.start_at)}
      {@const partner = lead.teacher1_id === authState.user?.id ? lead.teacher2_name : lead.teacher1_name}
      <section class="lead" aria-label={live ? 'Tugas sekarang' : 'Tugas berikutnya'}>
       <div class="min-w-0">
        <p class="when">{#if live}<span class="pulse" aria-hidden="true"></span>Sedang berlangsung{:else}{dutyDate(lead, zone)}{/if}</p>
        <h2>{lead.room_name}</h2>
        <p class="what">{lead.exam_name || lead.subject}</p>
        <ul>
         <li class="tabular"><Icon name="clock" size={16} />{dutyTime(lead, zone)} {schoolZoneLabel(zone)}</li>
         {#if partner}<li><Icon name="users" size={16} />Bersama {partner}</li>{/if}
        </ul>
        {#if lead.inactive}<p class="mt-3 text-[#F0BE7C]">Akun {partner} nonaktif. Hubungi panitia untuk pengganti.</p>{/if}
       </div>
       <div class="go">
        <button type="button" class="open pressable ui-transition" onclick={() => open(lead, live)}>
         {live ? 'Buka ruang' : 'Dokumen ujian'}<Icon name={live ? 'arrow-right' : 'file-text'} size={17} />
        </button>
        {#if canRequestChange(lead, viewer, now)}
         <button type="button" class="swap pressable ui-transition" onclick={() => requested = lead}>Ajukan perubahan</button>
        {/if}
       </div>
      </section>
     {/if}
     {#each days as [date, rooms] (date)}
      <section class="grid grid-cols-1 gap-compact">
       <h2 class="card-title">{date}</h2>
       <div class="card">
        {#each rooms as row ('id' in row ? 'room-'+row.id : 'piket-'+row.session_id)}
         {@const partner = row.teacher1_id === authState.user?.id ? row.teacher2_name : row.teacher1_name}
         {@const live = !past && now >= Date.parse(row.start_at)}
         <article>
          <p class="time tabular">{dutyTime(row, zone)}</p>
          <div class="flex min-w-0 items-center gap-3">
           <SubjectMark name={dutySubject(row)} />
           <div class="min-w-0">
            <h3 class="t-body font-semibold">{'room_name' in row ? row.room_name : 'Piket ujian'}</h3>
            <p class="t-sm text-[var(--text-muted)]">{row.exam_name || row.subject}{partner ? `, bersama ${partner}` : ''}</p>
            {#if !past && row.inactive}
             <p class="t-sm text-[var(--status-warning)]">Akun {partner} nonaktif. Hubungi panitia untuk pengganti.</p>
            {/if}
           </div>
          </div>
          <div class="state">
           <StatusBadge tone={live ? 'success' : past ? 'neutral' : 'accent'}>{live ? 'Berlangsung' : past ? 'Selesai' : 'Terjadwal'}</StatusBadge>
          </div>
          {#if 'id' in row}
           <div class="acts">
            {#if canRequestChange(row, viewer, now)}
             <Button variant="ghost" size="sm" onclick={() => requested = row}>Ajukan perubahan</Button>
            {/if}
            <Button size="sm" variant={live ? 'primary' : 'secondary'} onclick={() => open(row, live)}>{live ? 'Buka ruang' : 'Dokumen ujian'}</Button>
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
 .shell { max-width: 72rem; margin-inline: auto; padding-inline: 1.5rem; }
 .bar { position: sticky; top: 0; z-index: 20; background: var(--bg-surface); border-bottom: 1px solid var(--border-default); }
 .top { display: grid; grid-template-columns: 1fr auto 1fr; align-items: center; min-height: 3.75rem; }
 .top > :global(:last-child) { justify-self: end; margin-right: -.625rem; }
 nav { display: flex; align-self: stretch; gap: .25rem; }
 nav a { position: relative; display: inline-flex; align-items: center; gap: .5rem; padding-inline: .875rem; font-weight: 500; color: var(--text-secondary); }
 nav a:hover { color: var(--text-primary); }
 nav a[aria-current] { color: var(--accent); font-weight: 600; }
 nav a[aria-current]::after { content: ''; position: absolute; inset: auto .875rem 0; height: 2px; border-radius: 2px 2px 0 0; background: currentColor; }
 nav a:focus-visible { outline-offset: -2px; }

 .lead { display: flex; flex-wrap: wrap; align-items: end; justify-content: space-between; gap: 1.25rem 2rem; padding: 1.5rem; border-radius: .875rem; color: var(--night-text); background: radial-gradient(90% 160% at 0% 0%, #2B4585 0%, transparent 62%), var(--night); box-shadow: var(--shadow-card); }
 .when { display: flex; align-items: center; gap: .5rem; font-size: var(--text-sm); color: #BECAE6; }
 .pulse { width: .5rem; height: .5rem; border-radius: 50%; background: #3BB985; }
 .lead h2 { margin-top: .375rem; font-size: 1.75rem; line-height: 1.15; font-weight: 600; letter-spacing: -.025em; color: #fff; }
 .what { margin-top: .25rem; font-weight: 500; }
 .lead ul { display: flex; flex-wrap: wrap; gap: .375rem 1.25rem; margin-top: .875rem; font-size: var(--text-sm); color: #BECAE6; }
 .lead li { display: flex; align-items: center; gap: .5rem; }
 .go { display: flex; flex-wrap: wrap; gap: .5rem; }
 .open, .swap { display: inline-flex; align-items: center; justify-content: center; gap: .5rem; min-height: 2.75rem; padding-inline: 1.125rem; border-radius: .5rem; font-weight: 600; }
 .open { background: #fff; color: #1C3266; }
 .open:hover { background: #E4EBFB; }
 .swap { order: -1; font-weight: 500; background: rgb(255 255 255 / 13%); }
 .swap:hover { background: rgb(255 255 255 / 20%); }
 .lead :focus-visible { outline-color: #9DB8F5; }

 article { display: grid; grid-template-columns: 7rem minmax(0,1fr) 7rem auto; gap: 1rem; align-items: center; padding: .875rem 1.25rem; }
 article + article { border-top: 1px solid var(--border-default); }
 .time { font-weight: 600; }
 .acts { display: flex; justify-content: end; gap: .375rem; min-width: 8.5rem; }
 main :global(:focus-visible) { scroll-margin-top: 4rem; }
 .new-password :global(.flex-1), .new-password :global(input) { min-width: 0; }
 @media (max-width: 48rem) {
  .shell { padding-inline: 1rem; }
  .top { grid-template-columns: 1fr auto; }
  nav { grid-column: 1 / -1; grid-row: 2; justify-content: space-between; min-height: 2.75rem; }
  nav a { padding-inline: .25rem; }
  nav a[aria-current]::after { inset-inline: .25rem; }
  nav a :global(svg) { display: none; }
  .lead { padding: 1.25rem; }
  .go, .go button { width: 100%; }
  .swap { order: 0; }
  article { grid-template-columns: minmax(0,1fr) auto; gap: .625rem; padding: 1rem; }
  article > .flex { grid-column: 1 / -1; grid-row: 2; }
  .acts { grid-column: 1 / -1; justify-content: start; }
  .acts > :global(:last-child) { order: -1; }
 }
</style>
