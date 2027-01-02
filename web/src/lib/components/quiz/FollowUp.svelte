<script lang="ts">
	import { onMount, untrack } from 'svelte';
	import { apiRequest } from '#lib/api/client.js';
	import { getErrorMessage } from '#lib/utils/errors.js';
	import { formatScore, type SchoolTimezone } from '#lib/utils/format.js';
	import { quizChoices, readMinutes, type Quiz, type QuizKind, type QuizScore } from '#lib/utils/quiz.js';
	import { buildGroups, type Assignment, type TeacherPackage } from '#lib/utils/teaching.js';
	import Button from '#lib/components/ui/Button.svelte';
	import Modal from '#lib/components/ui/Modal.svelte';
	import Select from '#lib/components/ui/Select.svelte';
	import QuizTime from './QuizTime.svelte';
	import ReservedNote from './ReservedNote.svelte';

	const { root, kind, students, zone, onclose, oncreated }: {
		root: Quiz;
		kind: QuizKind;
		/** Who the app will name for it. */
		students: QuizScore[];
		zone: SchoolTimezone;
		onclose: () => void;
		oncreated: (id: number) => void;
	} = $props();

	let packageId = $state(untrack(() => root.package_id));
	let others = $state.raw<{ value: number; label: string }[]>([]);
	let minutes = $state(untrack(() => String(root.minutes)));
	let start = $state<string>();
	let busy = $state(false);
	let issue = $state('');
	const ready = $derived(start !== undefined && readMinutes(minutes) !== null);

	/** Questions of the same subject that cover the class of every student. */
	async function loadOthers(): Promise<void> {
		try {
			const [jobs, packages] = await Promise.all([
				apiRequest<Assignment[]>('/teacher/teaching/assignments'), apiRequest<TeacherPackage[]>('/teacher/teaching/packages')
			]);
			const covers = new Map((packages.data ?? []).map((p) => [p.id, new Set((p.classes ?? []).map((c) => c.class_id))]));
			others = quizChoices(buildGroups(jobs.data ?? [], packages.data ?? []))
				.filter((c) => c.id !== root.package_id && c.subject_id === root.subject_id && Boolean(c.ability) === Boolean(root.ability) && Boolean(c.practice) === Boolean(root.practice) && students.every((s) => covers.get(c.id)?.has(s.class_id)))
				.map((c) => ({ value: c.id, label: c.name }));
		} catch { /* The same questions remain available. */ }
	}

	async function save(e: SubmitEvent): Promise<void> {
		e.preventDefault();
		if (!ready || busy) return;
		busy = true;
		issue = '';
		try {
			const { data } = await apiRequest<{ id: number }>(`/teacher/quizzes/${root.id}/follow-ups`, {
				method: 'POST', body: { kind, package_id: packageId, minutes: readMinutes(minutes), start_at: start }
			});
			oncreated(data.id);
		} catch (err) { issue = getErrorMessage(err, 'Jadwal belum dibuat. Coba lagi.'); }
		finally { busy = false; }
	}

	onMount(() => void loadOthers());
</script>

<Modal open title={kind === 'susulan' ? 'Adakan susulan' : 'Adakan remedial'} {onclose} closeOnBackdrop={!busy}>
	<form id="follow-up" class="grid min-w-0 grid-cols-1 gap-field" onsubmit={save}>
		<p class="t-body text-[var(--text-secondary)]">
			{kind === 'susulan'
				? 'Hanya siswa yang belum ikut ulangan ini yang bisa masuk.'
				: `Hanya siswa dengan nilai di bawah ${formatScore(root.kkm)} yang bisa masuk. Setelah remedial, nilai akhirnya paling tinggi ${formatScore(root.kkm)}.`}
		</p>
		<div class="names">
			<h3 class="t-sm font-semibold">{students.length} siswa</h3>
			<ul>
				{#each students as s (s.id)}
					<li><span>{s.name}</span><span class="tabular">{s.class}{s.original === undefined ? '' : `, nilai ${formatScore(s.original)}`}</span></li>
				{/each}
			</ul>
		</div>
		{#if others.length}
			<Select label="Soal" bind:value={packageId} disabled={busy} options={[{ value: root.package_id, label: 'Soal yang sama' }, ...others]} />
		{/if}
		<ReservedNote {packageId} {zone} />
		<QuizTime {zone} bind:minutes bind:start disabled={busy} />
		{#if issue}<p role="alert" class="t-sm text-[var(--status-danger)]">{issue}</p>{/if}
	</form>
	{#snippet footer()}
		<Button variant="secondary" disabled={busy} onclick={onclose}>Batal</Button>
		<Button type="submit" form="follow-up" disabled={!ready} loading={busy}>{start === '' ? (kind === 'susulan' ? 'Mulai susulan' : 'Mulai remedial') : 'Simpan jadwal'}</Button>
	{/snippet}
</Modal>

<style>
	form { --field-label-gap: var(--spacing-label); }
	.names { border: 1px solid var(--border-default); border-radius: .625rem; overflow: hidden; }
	.names h3 { padding: .625rem 1rem; background: var(--bg-subtle); }
	ul { max-height: 11rem; overflow: auto; }
	li { display: flex; flex-wrap: wrap; justify-content: space-between; gap: .125rem 1rem; padding: .5rem 1rem; border-top: 1px solid var(--border-default); font-size: var(--text-sm); }
	li span:last-child { color: var(--text-muted); }
</style>
