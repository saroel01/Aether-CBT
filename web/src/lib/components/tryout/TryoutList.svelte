<script lang="ts">
	import { onMount } from 'svelte';
	import { apiRequest } from '#lib/api/client.js';
	import { loadSchoolTimezone } from '#lib/api/school.js';
	import { getErrorMessage } from '#lib/utils/errors.js';
	import { formatDateTime, toLocalDateTimeInput, type SchoolTimezone } from '#lib/utils/format.js';
	import { QUIZ_STATE } from '#lib/utils/quiz.js';
	import { partWord, type Tryout } from '#lib/utils/tryout.js';
	import LoadIssue from '#lib/components/admin/LoadIssue.svelte';
	import PageWindow from '#lib/components/admin/PageWindow.svelte';
	import EmptyState from '#lib/components/ui/EmptyState.svelte';
	import Icon from '#lib/components/ui/Icon.svelte';
	import LinkButton from '#lib/components/ui/LinkButton.svelte';
	import PageHead from '#lib/components/ui/PageHead.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';
	import StatusBadge from '#lib/components/ui/StatusBadge.svelte';

	/** Teachers read the tryouts of their classes; the panitia also makes them. */
	const { teacher = false }: { teacher?: boolean } = $props();
	const link = (id: number) => teacher ? `/teacher?tab=nilai&view=tryout&id=${id}` : `/admin/tryouts?id=${id}`;

	let list = $state.raw<Tryout[]>([]);
	let zone = $state<SchoolTimezone>();
	let loading = $state(true);
	let issue = $state('');

	const open = $derived(list.filter((t) => t.state !== 'over').sort((a, b) => start(a) - start(b)));
	const past = $derived(list.filter((t) => t.state === 'over').sort((a, b) => start(b) - start(a)));

	function start(t: Tryout): number { return Date.parse(t.parts[0]?.start_at ?? ''); }

	/** The days it is held, without the hours. */
	function days(t: Tryout): string {
		const [first, last] = [t.parts[0], t.parts.at(-1)];
		if (!first || !last) return '';
		const text = (iso: string) => formatDateTime(iso, zone).replace(/(\d{4}).*$/, '$1');
		const same = toLocalDateTimeInput(first.start_at, zone).slice(0, 10) === toLocalDateTimeInput(last.start_at, zone).slice(0, 10);
		return same ? text(first.start_at) : `${text(first.start_at)} – ${text(last.start_at)}`;
	}

	async function load(): Promise<void> {
		loading = true;
		issue = '';
		try {
			const [tryouts, loadedZone] = await Promise.all([apiRequest<Tryout[]>(teacher ? '/teacher/tryouts' : '/admin/tryouts'), loadSchoolTimezone()]);
			list = tryouts.data ?? [];
			zone = loadedZone;
		} catch (e) { issue = getErrorMessage(e, 'Daftar tryout belum dapat dimuat.'); }
		finally { loading = false; }
	}
	onMount(() => void load());
</script>

{#snippet rows(shown: Tryout[])}
	{#each shown as t (t.id)}
		<a class="row ui-transition" href={link(t.id)}>
			<span class="min-w-0">
				<span class="t-body block font-semibold">{t.name}</span>
				<span class="t-sm block text-[var(--text-muted)]">{t.classes.map((c) => c.name).join(', ')}</span>
			</span>
			<span class="when t-sm tabular">{days(t)}<span class="block text-[var(--text-muted)]">{t.parts.length} {partWord(t.sequential)}{#if t.parts.some((p) => p.elective)}, {t.parts.filter((p) => p.elective).length} pilihan{/if}</span></span>
			<span class="state"><StatusBadge tone={QUIZ_STATE[t.state].tone}>{QUIZ_STATE[t.state].label}</StatusBadge></span>
			<Icon name="chevron-right" size={16} class="chevron text-[var(--text-muted)]" />
		</a>
	{/each}
{/snippet}

<div class="grid grid-cols-1 gap-6">
	<PageHead title="Tryout">
		{#if teacher}
			<LinkButton variant="secondary" href="/teacher?tab=nilai"><Icon name="arrow-left" size={16} />Nilai siswa</LinkButton>
		{:else}
			<LinkButton variant="secondary" href="/admin/tryouts/electives"><Icon name="branch" size={16} />Mapel pilihan siswa</LinkButton>
			{#if list.length}<LinkButton href="/admin/tryouts/form"><Icon name="plus" size={16} />Buat tryout</LinkButton>{/if}
		{/if}
	</PageHead>
	{#if issue}
		<div class="card overflow-hidden"><LoadIssue message={issue} retry={load} /></div>
	{:else if loading}
		<div class="card"><Spinner label="Memuat tryout…" /></div>
	{:else if !list.length}
		<div class="card px-field">
			<EmptyState icon="target" title="Belum ada tryout"
				description={teacher ? 'Tryout untuk kelas Anda dibuat oleh panitia dan muncul di sini.' : 'Satu tryout berisi beberapa mapel dengan satu token. Nilainya terkumpul dalam satu tabel dengan rata-rata dan peringkat.'}>
				{#snippet action()}{#if !teacher}<LinkButton href="/admin/tryouts/form">Buat tryout</LinkButton>{/if}{/snippet}
			</EmptyState>
		</div>
	{:else}
		{#if open.length}<section class="card overflow-hidden" aria-label="Berlangsung dan terjadwal">{@render rows(open)}</section>{/if}
		{#if past.length}
			<section class="grid grid-cols-1 gap-compact">
				<h2 class="card-title">Selesai</h2>
				<div class="card overflow-hidden"><PageWindow items={past} unit="tryout" placeholder="Cari tryout atau kelas" searchText={(t) => [t.name, ...t.classes.map((c) => c.name)].join(' ')} children={rows} /></div>
			</section>
		{/if}
	{/if}
</div>

<style>
	.row { display: grid; grid-template-columns: minmax(0, 1fr) auto; gap: .375rem .75rem; align-items: center; padding: .875rem 1.25rem; }
	.row + :global(.row) { border-top: 1px solid var(--border-default); }
	.row:hover { background: var(--bg-subtle); }
	.row:focus-visible { outline-offset: -2px; }
	.row :global(.chevron) { display: none; }
	.when { grid-column: 1 / -1; color: var(--text-secondary); }
	.state { grid-column: 2; grid-row: 1; align-self: start; }
	@media (min-width: 48rem) {
		.row { grid-template-columns: minmax(0, 1.4fr) minmax(0, 1fr) 7rem 1rem; gap: 1rem; }
		.row :global(.chevron) { display: block; }
		.when, .state { grid-column: auto; grid-row: auto; align-self: center; }
	}
</style>
