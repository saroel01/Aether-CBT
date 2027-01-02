<script lang="ts">
	import { onMount, tick } from 'svelte';
	import { countQuestions, filesOf, numbering, type Passage } from '#lib/exam/sheet.js';
	import { apiPicture, apiRequest } from '#lib/api/client.js';
	import { QuestionFiles } from '#lib/exam/files.svelte.js';
	import { getErrorMessage } from '#lib/utils/errors.js';
	import { lockBodyScroll } from '#lib/utils/platform.js';
	import { asShown, showsBoth, verdict, type Outcome, type ReviewQuestion } from '#lib/utils/studentResults.js';
	import ExamFrame from '#lib/components/exam/ExamFrame.svelte';
	import Glyph, { type GlyphName } from '#lib/components/exam/Glyph.svelte';
	import QuestionSheet, { type Solution } from '#lib/components/exam/QuestionSheet.svelte';
	import SheetDialog from '#lib/components/exam/SheetDialog.svelte';
	import TextSize from '#lib/components/exam/TextSize.svelte';

	/** The questions as the student got them, with their own answer and the key. */
	const { path, name, detail, onclose }: { path: string; name: string; detail: string; onclose: () => void } = $props();
	let busy = $state(true);
	let issue = $state('');
	let questions = $state.raw<ReviewQuestion[]>([]);
	let passages = $state.raw<Passage[]>([]);
	let index = $state(0);
	let keyView = $state(false);
	let desktop = $state(false);
	let scale = $state(1);
	let listOpen = $state(false);
	let box = $state<HTMLDialogElement>();
	const files = new QuestionFiles((file, signal) => apiPicture(path + '/files/' + file, signal));
	const q = $derived(questions[index]);
	const names = $derived(numbering(questions));
	const both = $derived(!!q && showsBoth(q));
	// Without an answer of their own there is only the key to look at.
	const choice = $derived(!!q?.key && !both && q.outcome !== 'empty');
	const withKey = $derived(!!q?.key && (!choice || keyView));
	const solution = $derived<Solution | undefined>(!q ? undefined : withKey ? (q.key as Solution) : both ? {} : asShown(q, q.answer));
	const ICON: Partial<Record<Outcome, GlyphName>> = { right: 'check', partial: 'minus', wrong: 'x' };
	const number = new Intl.NumberFormat('id-ID', { maximumFractionDigits: 2 });
	const tone = (x: ReviewQuestion): Outcome => (x.bonus ? 'right' : x.outcome);

	async function load(): Promise<void> {
		busy = true;
		issue = '';
		try {
			const { data } = await apiRequest<{ questions: ReviewQuestion[]; passages?: Passage[] }>(path);
			passages = data.passages ?? [];
			questions = data.questions ?? [];
		}
		catch (e) { issue = getErrorMessage(e, 'Pembahasan belum dapat dimuat.'); }
		finally { busy = false; }
	}

	function go(i: number): void {
		listOpen = false;
		if (i < 0 || i >= questions.length) return;
		index = i;
		keyView = false;
		void tick().then(() => box?.querySelector('main')?.scrollTo({ top: 0 }));
	}

	// Only what the open question and its neighbours need.
	$effect(() => {
		for (const x of [q, questions[index + 1], questions[index - 1]]) {
			if (!x) continue;
			for (const file of filesOf(x, x.passage === undefined ? undefined : passages[x.passage])) void files.load(file);
		}
	});

	function keys(e: KeyboardEvent): void {
		if (e.defaultPrevented || listOpen || (e.target instanceof HTMLElement && e.target.closest('audio,video')) || box?.querySelector('.soal [role=dialog]')) return;
		if (e.key === 'ArrowRight') go(index + 1);
		if (e.key === 'ArrowLeft') go(index - 1);
	}
	onMount(() => {
		const unlock = lockBodyScroll();
		box?.showModal();
		void load();
		return () => { unlock(); files.close(); };
	});
</script>

{#snippet numbers()}
	<div class="cells">
		{#each questions as x, i (i)}
			{@const sign = ICON[tone(x)]}
			<button type="button" class="cell num {tone(x)}" class:kini={i === index} aria-current={i === index ? 'true' : undefined} aria-label="{names[i]!.name}{x.type === 'info' ? '' : ', ' + verdict(x)}" onclick={() => go(i)}>
				{names[i]!.mark}{#if sign}<sup><Glyph name={sign} /></sup>{/if}
			</button>
		{/each}
	</div>
	<div class="leg"><span><i class="right"></i>Benar</span><span><i class="partial"></i>Benar sebagian</span><span><i class="wrong"></i>Salah</span><span><i></i>Tidak dijawab</span></div>
{/snippet}

{#snippet head()}
	<button type="button" class="btn ic kembali" aria-label="Tutup pembahasan" onclick={() => box?.close()}><Glyph name="x" /></button>
	<div class="pos num"><b>{names[index]?.name ?? 'Soal'}</b>{#if questions.length}<small>dari {countQuestions(questions)} soal</small>{/if}</div>
	<h1 class="ttl"><b>Pembahasan {name}</b><small>{detail}</small></h1>
	<span class="gap"></span>
	<button type="button" class="dfs" aria-label="Daftar soal" disabled={!questions.length} onclick={() => (listOpen = true)}><Glyph name="grid" /><span>Daftar</span></button>
{/snippet}

{#snippet side()}{#if questions.length}<h2>Daftar soal</h2>{@render numbers()}<TextSize bind:value={scale} class="g" />{/if}{/snippet}

{#snippet foot()}
	<button type="button" class="btn ic" aria-label="Soal sebelumnya" disabled={index === 0} onclick={() => go(index - 1)}><Glyph name="left" /></button>
	<button type="button" class="btn pri" disabled={index >= questions.length - 1} onclick={() => go(index + 1)}>Berikutnya<Glyph name="right" /></button>
{/snippet}

{#snippet overlay()}
	{#if listOpen}<SheetDialog title="Daftar soal" onclose={() => (listOpen = false)}>{@render numbers()}<TextSize bind:value={scale} /></SheetDialog>{/if}
{/snippet}

<svelte:window onkeydown={keys} />

<dialog bind:this={box} class="layar-soal" aria-label="Pembahasan {name}" {onclose}
	oncancel={(e) => { if (box?.querySelector('.soal [role=dialog]')) e.preventDefault(); }}>
	<ExamFrame {head} {side} {foot} {overlay} bind:desktop {scale} mode={withKey ? 'guru kunci ulas' : both ? 'guru ulas netral' : 'guru ulas'} label="Pembahasan">
		{#if q}
			{@const sign = ICON[tone(q)]}
			{#if q.type !== 'info'}
				<div class="vonis {tone(q)}">
					<b>{#if sign}<Glyph name={sign} />{/if}{verdict(q)}</b>
					{#if !q.pending && q.outcome !== 'unscored'}<span class="num">{number.format(q.awarded)} dari {number.format(q.max)} poin</span>{/if}
					{#if q.right_share !== undefined && !q.bonus}<span class="num">{q.right_share}% peserta menjawab benar</span>{/if}
					{#if withKey && !both && !choice}<span>Di bawah ini kuncinya.</span>{/if}
					{#if choice}
						<div class="seg" role="group" aria-label="Yang ditampilkan">
							<button type="button" aria-pressed={!keyView} onclick={() => (keyView = false)}>Jawaban Anda</button>
							<button type="button" aria-pressed={keyView} onclick={() => (keyView = true)}>Kunci</button>
						</div>
					{/if}
					{#if q.bonus}<p class="catat">Ada kesalahan pada soal ini, jadi semua siswa mendapat nilai penuh.</p>{/if}
				</div>
			{/if}
			{#key `${index}-${withKey}`}
				<QuestionSheet question={q} passage={q.passage === undefined ? undefined : passages[q.passage]} number={q.type === 'info' ? '' : names[index]!.mark} explanation={withKey || !choice ? q.explanation : undefined} {files} {desktop} {solution} mine={both || q.type === 'essay' ? q.answer : undefined} />
			{/key}
		{:else if busy}<p class="memuat" role="status">Memuat pembahasan…</p>
		{:else}
			<div class="memuat" role="alert"><div><p>{issue || 'Tidak ada soal untuk ditampilkan.'}</p>{#if issue}<button type="button" class="btn" onclick={load}>Coba lagi</button>{/if}</div></div>
		{/if}
	</ExamFrame>
</dialog>

<style>
	.layar-soal { width: 100vw; height: 100dvh; max-width: none; max-height: none; margin: 0; padding: 0; border: 0; overflow: hidden; background: var(--bg-exam-stage); color: var(--text-primary); }
	.layar-soal::backdrop { background: var(--bg-exam-stage); }
</style>
