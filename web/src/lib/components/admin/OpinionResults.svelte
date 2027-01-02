<script lang="ts">
	import { opinionType, type OpinionItem } from '#lib/utils/responseAnalysis.js';

	const { items, several }: { items: OpinionItem[]; several: boolean } = $props();
	const number = new Intl.NumberFormat('id-ID');
	// The question itself stands at the end, after whatever there is to read.
	const short = (text: string) => (text.length > 280 ? '… ' + text.slice(-240).replace(/^\S*\s/, '') : text);
	const percent = (n: number, of: number) => (of ? Math.round((100 * n) / of) : 0);
</script>

{#snippet bar(label: string, n: number, of: number)}
	<li>
		<span class="name">{label}</span>
		<span class="count tabular"><strong>{number.format(n)}</strong> siswa, {percent(n, of)}%</span>
		<span class="track" aria-hidden="true"><i style:width="{percent(n, of)}%"></i></span>
	</li>
{/snippet}

<div class="list t-sm">
	<p class="note">Jawaban di sini tidak dinilai dan nama siswa tidak ditampilkan.</p>
	{#each items as q (q.soal_package_id + ':' + q.question_id)}
		<article>
			<h3 class="t-body font-semibold">{short(q.question_text) || 'Pertanyaan tanpa teks'}</h3>
			<p class="meta tabular">{[opinionType(q), several ? q.package_nama : '', `${number.format(q.answered)} siswa menjawab`, q.empty ? `${number.format(q.empty)} tidak menjawab` : ''].filter(Boolean).join(' · ')}</p>
			{#if q.rows?.length && q.rows[0]?.name}
				<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
				<div class="scroll" role="region" aria-label="Jawaban untuk setiap pernyataan" tabindex="0">
					<table class="tabular">
						<thead><tr><th scope="col">Pernyataan</th>{#each q.choices ?? [] as choice}<th scope="col">{choice}</th>{/each}</tr></thead>
						<tbody>
							{#each q.rows as row}
								<tr>
									<th scope="row">{row.name}</th>
									{#each row.counts as n}
										<td style:--share="{percent(n, row.answered) * 0.45}%"><strong>{percent(n, row.answered)}%</strong><span>{number.format(n)} siswa</span></td>
									{/each}
								</tr>
							{/each}
						</tbody>
					</table>
				</div>
			{:else if q.rows?.[0]}
				<ul>{#each q.choices ?? [] as choice, i}{@render bar(choice, q.rows[0].counts[i] ?? 0, q.rows[0].answered)}{/each}</ul>
			{:else if q.texts?.length}
				<ul class="texts">
					{#each q.texts as t}<li><span class="name" dir="auto">{t.text}</span>{#if t.count > 1}<span class="count tabular">{number.format(t.count)} siswa</span>{/if}</li>{/each}
				</ul>
				{#if q.more}<p class="meta">Masih ada {number.format(q.more)} jawaban lain. Pilih satu kelas untuk melihat lebih banyak.</p>{/if}
			{/if}
			{#if q.answered > 0 && q.answered < 5}<p class="meta">Yang menjawab hanya {number.format(q.answered)} siswa, jadi jawabannya mungkin bisa dikenali.</p>{/if}
		</article>
	{/each}
</div>

<style>
	.list { padding: var(--spacing-compact) var(--spacing-field) var(--spacing-field); }
	.note, .meta { color: var(--text-muted); }
	article { padding-block: var(--spacing-field); overflow-wrap: anywhere; }
	article + article { border-top: 1px solid var(--border-default); }
	.meta { margin-top: .25rem; }
	.scroll { margin-top: var(--spacing-compact); overflow-x: auto; border: 1px solid var(--border-default); border-radius: .5rem; }
	table { width: 100%; border-collapse: collapse; text-align: center; overflow-wrap: normal; }
	thead th { background: var(--bg-subtle); font-weight: 500; color: var(--text-secondary); }
	th, td { padding: var(--spacing-related) var(--spacing-compact); min-width: 5.5rem; vertical-align: middle; }
	th:first-child { min-width: 12rem; text-align: left; font-weight: 500; }
	tbody tr + tr > * { border-top: 1px solid var(--border-default); }
	td { background: color-mix(in srgb, var(--accent) var(--share), transparent); }
	td span { display: block; color: var(--text-secondary); white-space: nowrap; }
	ul { display: grid; gap: var(--spacing-compact); margin-top: var(--spacing-compact); }
	li { display: grid; grid-template-columns: 1fr auto; gap: .25rem var(--spacing-field); }
	.count { color: var(--text-secondary); white-space: nowrap; }
	.track { grid-column: 1 / -1; height: .5rem; border-radius: 1rem; background: var(--bg-subtle); overflow: hidden; }
	.track i { display: block; height: 100%; border-radius: inherit; background: var(--accent); }
	.texts { gap: 0; max-height: 24rem; overflow-y: auto; border: 1px solid var(--border-default); border-radius: .5rem; }
	.texts li { padding: var(--spacing-related) var(--spacing-compact); }
	.texts li + li { border-top: 1px solid var(--border-default); }
	.texts .name { white-space: pre-line; }
</style>
