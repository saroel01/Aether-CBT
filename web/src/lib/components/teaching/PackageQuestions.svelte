<script module lang="ts">
	export interface PackageQuestion {
		question_id: string; bank_position: number; question_type: string; group_name: string;
		question_text: string; paragraphs: string[] | null; points: number; images?: string[];
		choices?: { text: string; images?: string[]; correct: boolean }[];
		pairs?: [string, string][];
		order?: string[];
	}
</script>

<script lang="ts">
	import { onMount } from 'svelte';
	import { apiRequest } from '#lib/api/client.js';
	import LoadIssue from '#lib/components/admin/LoadIssue.svelte';
	import PageWindow from '#lib/components/admin/PageWindow.svelte';
	import Button from '#lib/components/ui/Button.svelte';
	import Icon from '#lib/components/ui/Icon.svelte';
	import Modal from '#lib/components/ui/Modal.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';
	import { getErrorMessage } from '#lib/utils/errors.js';
	import { typeLabel } from '#lib/utils/responseAnalysis.js';
	import PackagePicture from './PackagePicture.svelte';

	const { path, name, onclose }: { path: string; name: string; onclose: () => void } = $props();
	let busy = $state(true);
	let issue = $state('');
	let questions = $state.raw<PackageQuestion[]>([]);
	let showKey = $state(false);
	const points = new Intl.NumberFormat('id-ID', { maximumFractionDigits: 2 });

	async function load() {
		busy = true;
		issue = '';
		try {
			const { data } = await apiRequest<{ show_key: boolean; questions: PackageQuestion[] }>(path + '/questions');
			questions = data.questions ?? [];
			showKey = data.show_key;
		} catch (e) { issue = getErrorMessage(e); }
		finally { busy = false; }
	}
	onMount(() => { void load(); });
</script>

{#snippet pictures(list: string[] | undefined, label: string)}
	{#each list ?? [] as image (image)}
		<PackagePicture path={path + '/questions/image/' + encodeURIComponent(image)} {label} />
	{/each}
{/snippet}

<Modal open title={name} size="xl" {onclose}>
	{#if busy}
		<Spinner label="Memuat soal…" />
	{:else if issue}
		<LoadIssue message={issue} retry={load} />
	{:else}
		<div class="overflow-hidden rounded-xl border border-[var(--border-default)]">
			<PageWindow items={questions} unit="soal" size={10} placeholder="Cari soal"
				searchText={q => [q.bank_position, q.question_text, q.group_name].join(' ')}>
				{#snippet children(visible)}
					<ol class="divide-y divide-[var(--border-default)]">
						{#each visible as q (q.question_id)}
							<li class="question">
								<span class="number tabular">{q.bank_position}</span>
								<div class="grid min-w-0 gap-compact">
									<p class="t-sm text-[var(--text-muted)]">{typeLabel(q.question_type)}{q.group_name ? ', ' + q.group_name : ''}{q.points ? ', nilai ' + points.format(q.points) : ''}</p>
									<div class="t-body grid gap-related whitespace-pre-wrap">
										{#each q.paragraphs?.length ? q.paragraphs : [q.question_text] as text, i (i)}<p>{text}</p>{/each}
									</div>
									{@render pictures(q.images, 'Gambar soal ' + q.bank_position)}
									{#if q.choices?.length}
										<ul class="grid gap-label">
											{#each q.choices as choice, i (i)}
												<li class="choice t-body" class:key={choice.correct}>
													<span class="w-5 shrink-0 font-semibold">{String.fromCharCode(65 + i)}</span>
													<span class="grid min-w-0 flex-1 gap-related">
														{#if choice.text}<span class="whitespace-pre-wrap">{choice.text}</span>{/if}
														{@render pictures(choice.images, 'Pilihan ' + String.fromCharCode(65 + i))}
													</span>
													{#if choice.correct}<span class="t-sm flex shrink-0 items-center gap-1 font-medium"><Icon name="check" size={16} />Kunci</span>{/if}
												</li>
											{/each}
										</ul>
									{/if}
									{#if q.pairs?.length}
										<ul class="t-body grid gap-label">
											{#each q.pairs as [left, right], i (i)}<li class="choice"><span class="flex-1">{left}</span><Icon name="arrow-right" size={16} /><span class="flex-1">{right}</span></li>{/each}
										</ul>
									{/if}
									{#if q.order?.length}
										<ol class="t-body grid gap-label">
											{#each q.order as item, i (i)}<li class="choice"><span class="w-5 shrink-0 font-semibold">{i + 1}</span>{item}</li>{/each}
										</ol>
									{/if}
								</div>
							</li>
						{/each}
					</ol>
				{/snippet}
			</PageWindow>
		</div>
		{#if showKey}<p class="t-sm mt-field text-[var(--text-secondary)]">Kunci jawaban ikut tampil. Jangan buka halaman ini di dekat siswa.</p>{/if}
	{/if}
	{#snippet footer()}<Button variant="secondary" size="sm" onclick={onclose}>Tutup</Button>{/snippet}
</Modal>

<style>
	.question { display: grid; grid-template-columns: 2rem minmax(0,1fr); gap: var(--spacing-compact); padding: var(--spacing-field); overflow-wrap: anywhere; }
	.number { font-weight: 600; text-align: right; color: var(--text-secondary); }
	.choice { display: flex; align-items: flex-start; gap: var(--spacing-related); border-radius: .5rem; padding: .375rem .625rem; }
	.choice.key { background: var(--status-success-soft); color: var(--status-success); }
	@media (max-width: 40rem) {
		.question { grid-template-columns: 1.5rem minmax(0,1fr); padding: var(--spacing-compact); gap: var(--spacing-related); }
	}
</style>
