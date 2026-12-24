<script lang="ts">
	import { apiRequest } from '#lib/api/client.js';
	import { formatDateTime, type SchoolTimezone } from '#lib/utils/format.js';
	import type { QuizClash } from '#lib/utils/quiz.js';

	/** Warns that the committee will use the same questions. The teacher decides. */
	const { packageId, zone }: { packageId: number; zone: SchoolTimezone } = $props();
	let exams = $state.raw<QuizClash[]>([]);

	$effect(() => {
		const id = packageId;
		exams = [];
		apiRequest<QuizClash[]>(`/teacher/quizzes/reserved?package_id=${id}`)
			.then(({ data }) => { if (id === packageId) exams = data ?? []; })
			.catch(() => { /* The quiz can be held without this warning. */ });
	});
</script>

{#if exams.length}
	<div role="status" class="note">
		<p class="font-semibold">Soal ini dipakai ujian yang belum selesai</p>
		{#each exams as e, i (i)}
			<p>{[e.name, e.classes.join(', '), formatDateTime(e.start_at, zone)].filter(Boolean).join(', ')}</p>
		{/each}
		<p>Siswa yang ikut ulangan ini bisa melihat soalnya lebih dulu.</p>
	</div>
{/if}

<style>
	.note { border-radius: .625rem; padding: .75rem 1rem; font-size: var(--text-sm); color: var(--status-warning); background: var(--status-warning-soft); overflow-wrap: anywhere; }
</style>
