<script lang="ts">
	import { onMount, untrack } from 'svelte';
	import { apiRequest } from '#lib/api/client.js';
	import { loadSchoolTimezone } from '#lib/api/school.js';
	import { getErrorMessage } from '#lib/utils/errors.js';
	import { formatDateTime, formatTime, toLocalDateTimeInput, type SchoolTimezone } from '#lib/utils/format.js';
	import { describeFacts, packageFacts, suggestMinutes } from '#lib/utils/packageFacts.js';
	import { MAX_MINUTES, MIN_MINUTES, readKkm, readMinutes, type Quiz, type QuizChoice, type QuizClash } from '#lib/utils/quiz.js';
	import type { ExamScreen } from '#lib/types/api.js';
	import ScreenChoice from '#lib/components/exam/ScreenChoice.svelte';
	import Button from '#lib/components/ui/Button.svelte';
	import Input from '#lib/components/ui/Input.svelte';
	import Modal from '#lib/components/ui/Modal.svelte';
	import Select from '#lib/components/ui/Select.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';
	import QuizTime from './QuizTime.svelte';
	import ReservedNote from './ReservedNote.svelte';

	const { choices, onclose, oncreated }: {
		/** One when opened from the questions themselves. */
		choices: QuizChoice[];
		onclose: () => void;
		oncreated: (id: number) => void;
	} = $props();

	let zone = $state<SchoolTimezone>();
	let held = $state.raw<Quiz[]>([]);
	let loadIssue = $state('');
	let packageId = $state(untrack(() => choices[0]?.id ?? 0));
	let classes = $state<number[]>([]);
	let name = $state('');
	let kkm = $state('75');
	let minutes = $state('40');
	let start = $state<string>();
	let screen = $state<ExamScreen>('cbt');
	let animate = $state(false);
	let counted = $state(false);
	let clashes = $state.raw<QuizClash[]>([]);
	let busy = $state(false);
	let issue = $state('');

	const pkg = $derived(choices.find((c) => c.id === packageId));
	const facts = $derived(describeFacts(packageFacts(pkg?.summary)));
	const sameDay = (c: QuizClash) => toLocalDateTimeInput(c.start_at, zone).slice(0, 10) === toLocalDateTimeInput(c.end_at, zone).slice(0, 10);
	const ready = $derived(Boolean(pkg && classes.length && name.trim() && readKkm(kkm) !== null && readMinutes(minutes) !== null && start !== undefined));

	function suggest(): void {
		if (!pkg) return;
		classes = pkg.classes.length === 1 ? [pkg.classes[0]!.id] : [];
		const own = held.filter((q) => q.subject_id === pkg.subject_id && !q.kind);
		name = own.some((q) => q.name === pkg.name) ? `${pkg.name} (${own.filter((q) => q.package_id === pkg.id).length + 1})` : pkg.name;
		const last = own[0] ?? held.find((q) => !q.kind);
		// A test of ability has no KKM to take over.
		const graded = own.find((q) => !q.ability) ?? held.find((q) => !q.kind && !q.ability);
		if (graded) kkm = String(graded.kkm).replace('.', ',');
		if (last) { minutes = String(last.minutes); }
		// As the teacher chose the last time.
		const before = pkg.crafter ? held.find((q) => q.crafter && !q.kind && Boolean(q.practice) === Boolean(pkg.practice)) : undefined;
		screen = before?.screen ?? 'cbt';
		animate = before?.animate ?? false;
		counted = false;
		minutes = suggestMinutes(packageFacts(pkg.summary), minutes, MIN_MINUTES, MAX_MINUTES);
	}

	async function load(): Promise<void> {
		loadIssue = '';
		try {
			const [loadedZone, list] = await Promise.all([loadSchoolTimezone(), apiRequest<Quiz[]>('/teacher/quizzes')]);
			held = list.data ?? [];
			suggest();
			zone = loadedZone;
		} catch (e) { loadIssue = getErrorMessage(e, 'Formulir belum dapat dimuat.'); }
	}

	// Other exams of these classes at that time. A warning only: the teacher decides.
	let asked = 0;
	$effect(() => {
		const body = { class_ids: [...classes], start_at: start, minutes: readMinutes(minutes) };
		const ticket = ++asked;
		clashes = [];
		if (!body.class_ids.length || body.start_at === undefined || body.minutes === null) return;
		const timer = setTimeout(async () => {
			try {
				const { data } = await apiRequest<QuizClash[]>('/teacher/quizzes/clashes', { method: 'POST', body });
				if (ticket === asked) clashes = data ?? [];
			} catch { /* The quiz can be held without this warning. */ }
		}, 350);
		return () => clearTimeout(timer);
	});

	async function hold(e: SubmitEvent): Promise<void> {
		e.preventDefault();
		if (!ready || busy) return;
		busy = true;
		issue = '';
		try {
			const { data } = await apiRequest<{ id: number }>('/teacher/quizzes', {
				method: 'POST',
				body: { package_id: packageId, class_ids: classes, name: name.trim(), kkm: readKkm(kkm), minutes: readMinutes(minutes), start_at: start,
					...(pkg?.crafter && { screen: pkg.practice ? 'crafter' : screen, animate }), ...(pkg?.practice && { counted }) }
			});
			oncreated(data.id);
		} catch (err) { issue = getErrorMessage(err, 'Ulangan belum dibuat. Coba lagi.'); }
		finally { busy = false; }
	}

	onMount(() => void load());
</script>

<Modal open title="Adakan ulangan" {onclose} closeOnBackdrop={!busy}>
	{#if loadIssue}
		<p role="alert" class="t-body mb-4 text-[var(--status-danger)]">{loadIssue}</p>
		<Button variant="secondary" onclick={() => void load()}>Coba lagi</Button>
	{:else if !zone || !pkg}
		<Spinner label="Menyiapkan formulir…" />
	{:else}
		<form id="hold-quiz" class="grid min-w-0 grid-cols-1 gap-field" onsubmit={hold}>
			{#if choices.length > 1}
				<Select label="Soal" bind:value={packageId} onchange={suggest} disabled={busy}
					options={choices.map((c) => ({ value: c.id, label: c.name === c.subject ? c.name : `${c.name}, ${c.subject}` }))} />
				{#if facts}<p class="facts t-sm text-[var(--text-secondary)]">{facts}</p>{/if}
			{:else}
				<div class="rounded-lg bg-[var(--bg-subtle)] px-4 py-3 [overflow-wrap:anywhere]">
					<p class="font-semibold">{pkg.name}</p>
					<p class="t-sm text-[var(--text-secondary)]">{pkg.subject}</p>
					{#if facts}<p class="t-sm mt-1 text-[var(--text-secondary)]">{facts}</p>{/if}
				</div>
			{/if}
			<Input label="Nama ulangan" hint="Nama ini terlihat oleh siswa." bind:value={name} maxlength={120} required disabled={busy} />
			<fieldset class="min-w-0" disabled={busy}>
				<legend class="t-sm mb-1 font-medium text-[var(--text-secondary)]">Kelas</legend>
				<div class="picks">
					{#each pkg.classes as c (c.id)}
						<label class="choice" class:chosen={classes.includes(c.id)}>
							<input type="checkbox" value={c.id} bind:group={classes} />{c.name}
						</label>
					{/each}
				</div>
			</fieldset>
			<QuizTime {zone} bind:minutes bind:start disabled={busy} />
			{#if pkg.crafter}<ScreenChoice bind:screen bind:animate bind:counted practice={pkg.practice} path={`/teacher/teaching/packages/${pkg.id}`} name={pkg.name} disabled={busy} />{/if}
			{#if !pkg.ability}<div class="kkm">
				<Input label="KKM" type="text" inputmode="decimal" maxlength={5} bind:value={kkm} required disabled={busy}
					error={kkm && readKkm(kkm) === null ? 'Isi antara 0 dan 100.' : ''} />
			</div>{/if}
			{#if clashes.length}
				<div role="status" class="note">
					<p class="font-semibold">Ada jadwal lain di jam yang sama</p>
					{#each clashes as c, i (i)}
						<p>{c.name}, {c.classes.join(', ')}, {formatDateTime(c.start_at, zone)} sampai {sameDay(c) ? formatTime(c.end_at, zone).slice(0, 5) : formatDateTime(c.end_at, zone)}</p>
					{/each}
				</div>
			{/if}
			<ReservedNote {packageId} {zone} />
			{#if pkg.shared.length}
				<p class="note">Soal ini juga dipakai kelas {pkg.shared.join(', ')}. Setelah ulangan dimulai, soalnya tidak bisa diganti lagi.</p>
			{/if}
			{#if issue}<p role="alert" class="t-sm text-[var(--status-danger)]">{issue}</p>{/if}
		</form>
	{/if}
	{#snippet footer()}
		<Button variant="secondary" disabled={busy} onclick={onclose}>Batal</Button>
		<Button type="submit" form="hold-quiz" disabled={!ready} loading={busy}>{start === '' ? 'Mulai ulangan' : 'Simpan jadwal'}</Button>
	{/snippet}
</Modal>

<style>
	form { --field-label-gap: var(--spacing-label); }
	.picks { display: flex; flex-wrap: wrap; gap: var(--spacing-related); }
	.choice { display: inline-flex; align-items: center; gap: var(--spacing-related); min-height: 2.5rem; padding: .375rem var(--spacing-compact); border: 1px solid var(--border-control); border-radius: .625rem; cursor: pointer; font-size: var(--text-sm); font-weight: 500; color: var(--text-secondary); }
	.choice input { width: 1rem; height: 1rem; accent-color: var(--accent); }
	.chosen { border-color: var(--accent); background: var(--accent-soft); color: var(--accent); }
	.facts { margin-top: calc(var(--spacing-related) - var(--spacing-field)); }
	.kkm { max-width: 8rem; }
	.note { border-radius: .625rem; padding: .75rem 1rem; font-size: var(--text-sm); color: var(--status-warning); background: var(--status-warning-soft); overflow-wrap: anywhere; }
	@media (pointer: coarse) { .choice { min-height: 2.75rem; } }
</style>
