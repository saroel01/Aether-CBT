<script lang="ts">
	import { onMount, tick, untrack } from 'svelte';
	import type { QuestionFiles } from '#lib/exam/files.svelte.js';
	import { progress, type Answer, type Sheet } from '#lib/exam/sheet.js';
	import { supportsFullscreen, toggleFullscreen } from '#lib/utils/platform.js';
	import ExamFrame from './ExamFrame.svelte';
	import Glyph from './Glyph.svelte';
	import QuestionSheet from './QuestionSheet.svelte';
	import SheetDialog from './SheetDialog.svelte';
	import TextSize from './TextSize.svelte';

	interface Props {
		sheet: Sheet;
		files: QuestionFiles;
		label: string;
		student: string;
		answers: Answer[];
		unsure: boolean[];
		index: number;
		onanswer: (index: number, answer: Answer) => void;
		onunsure: (index: number) => void;
		onmove: (index: number) => void;
		/** Seconds left, or undefined until the server has told the time. */
		remaining?: number;
		online: boolean;
		reconnected: boolean;
		timeDelayed: boolean;
		/** False when the device refuses to keep the answers. */
		saved: boolean;
		/** False while the server does not take a copy of the answers. */
		copied: boolean;
		/** A message lies over the questions. */
		blocked: boolean;
		canFinish: boolean;
		onfinish: () => void;
	}
	const { sheet, files, label, student, answers, unsure, index, onanswer, onunsure, onmove, remaining, online, reconnected, timeDelayed, saved, copied,
		blocked, canFinish, onfinish }: Props = $props();

	const SIZE_KEY = 'aether_exam_text_size';
	const questions = $derived(sheet.questions);
	const q = $derived(questions[index]!);
	const states = $derived(questions.map((x, i) => progress(x, answers[i])));
	const empty = $derived(numbers(i => states[i] === 'empty'));
	const partly = $derived(numbers(i => states[i] === 'part'));
	const doubtful = $derived(numbers(i => !!unsure[i]));
	const low = $derived(remaining !== undefined && remaining <= 300);
	let desktop = $state(false);
	let scale = $state(1);
	let hideTime = $state(false);
	let dialog = $state<'' | 'numbers' | 'finish'>('');
	let current = $state<ReturnType<typeof QuestionSheet>>();
	let fullscreen = $state(false);
	let canFullscreen = $state(false);

	function numbers(match: (i: number) => boolean): number[] {
		return questions.map((_, i) => i).filter(match);
	}
	function go(i: number): void {
		dialog = '';
		if (i < 0 || i >= questions.length || i === index) return;
		onmove(i);
		void tick().then(() => {
			document.querySelector('.soal main')?.scrollTo({ top: 0 });
			document.querySelector('.soal .side [aria-current]')?.scrollIntoView({ block: 'nearest' });
		});
	}
	function clock(seconds: number): string {
		const two = (n: number) => String(n).padStart(2, '0');
		const h = Math.floor(seconds / 3600);
		return (h ? h + ':' : '') + two(Math.floor(seconds / 60) % 60) + ':' + two(seconds % 60);
	}
	function keys(e: KeyboardEvent): void {
		if (blocked || dialog || e.defaultPrevented || e.ctrlKey || e.metaKey || e.altKey || document.querySelector('.soal [role=dialog]')) return;
		const el = e.target instanceof HTMLElement ? e.target : undefined;
		const radio = el instanceof HTMLInputElement && el.type === 'radio';
		if (el instanceof HTMLTextAreaElement || (el instanceof HTMLInputElement && !radio && el.type !== 'checkbox') || el?.closest('audio,video')) return;
		if (current?.choose(e.key)) e.preventDefault();
		// Arrow keys inside a group of options move between the options.
		else if (e.key === 'ArrowRight' && !radio) go(index + 1);
		else if (e.key === 'ArrowLeft' && !radio) go(index - 1);
	}
	$effect(() => { if (blocked) untrack(() => { dialog = ''; }); });
	$effect(() => {
		const size = scale;
		try { if (size !== 1 || localStorage.getItem(SIZE_KEY)) localStorage.setItem(SIZE_KEY, String(size)); } catch { /* Only a preference. */ }
	});
	onMount(() => {
		try {
			const size = Number(localStorage.getItem(SIZE_KEY));
			if (size === 1.15 || size === 1.3) scale = size;
		} catch { /* Only a preference. */ }
		canFullscreen = supportsFullscreen();
		const watch = () => { fullscreen = Boolean(document.fullscreenElement); };
		document.addEventListener('fullscreenchange', watch);
		return () => document.removeEventListener('fullscreenchange', watch);
	});
</script>

<svelte:window onkeydown={keys} />

{#snippet cells(list: number[])}
	{#each list as i (i)}
		<button type="button" class="cell num" class:d={states[i] === 'done'} class:s={states[i] === 'part'} class:c={i === index} class:r={unsure[i]}
			aria-current={i === index ? 'true' : undefined}
			aria-label="Soal {i + 1}, {states[i] === 'done' ? 'sudah dijawab' : states[i] === 'part' ? 'belum lengkap' : 'belum dijawab'}{unsure[i] ? ', ragu-ragu' : ''}"
			onclick={() => go(i)}>{i + 1}</button>
	{/each}
{/snippet}

{#snippet legend()}
	<div class="leg"><span><i class="d"></i>Dijawab</span><span><i class="s"></i>Belum lengkap</span><span><i></i>Belum</span><span><i class="r"></i>Ragu-ragu</span></div>
{/snippet}

{#snippet saving()}
	{#if !saved}<Glyph name="alert" />Belum tersimpan{:else if online && copied}<Glyph name="saved" />Jawaban tersimpan{:else}<Glyph name="off" />Tersimpan di perangkat ini{/if}
{/snippet}

{#snippet head()}
	<div class="pos num"><b>Soal {index + 1}</b><small>dari {questions.length} soal</small></div>
	<h1 class="ttl"><b>{label}</b>{#if student}<small>{student}</small>{/if}</h1>
	<span class="gap"></span>
	<span class="stt">{@render saving()}</span>
	<button type="button" class="tm num" class:low class:off={hideTime && !low} aria-label="Sisa waktu. Tekan untuk {hideTime ? 'menampilkan' : 'menyembunyikan'}"
		onclick={() => hideTime = !hideTime}>
		{hideTime && !low ? (desktop ? 'Tampilkan waktu' : 'Waktu') : remaining === undefined ? '--:--' : clock(remaining)}
	</button>
	{#if canFullscreen && desktop}
		<button type="button" class="btn ic layar" aria-label={fullscreen ? 'Keluar dari layar penuh' : 'Layar penuh'} onclick={() => void toggleFullscreen()}><Glyph name="full" /></button>
	{/if}
	<button type="button" class="dfs" aria-label="Daftar soal" onclick={() => dialog = 'numbers'}><Glyph name="grid" /><span>Daftar<i>{' soal'}</i></span></button>
	<span class="rel" aria-hidden="true">{#each questions as _, i (i)}<i class={i === index ? 'c' : unsure[i] ? 'r' : states[i] === 'done' ? 'd' : ''}></i>{/each}</span>
{/snippet}

{#snippet strip()}
	{#if !saved}
		<div class="strip" role="alert"><Glyph name="alert" /><span>Jawabanmu tidak bisa disimpan di perangkat ini. Jangan tutup halaman ini dan panggil pengawas.</span></div>
	{:else if !online}
		<div class="strip" role="alert"><Glyph name="off" /><span>Sambungan terputus. Tetap kerjakan, jawabanmu aman di perangkat ini dan dikirim setelah tersambung.</span></div>
	{:else if low}
		<div class="strip" role="status"><Glyph name="clock" /><span>{(remaining ?? 0) <= 60 ? 'Waktu tinggal kurang dari 1 menit. Jawabanmu dikumpulkan otomatis.' : 'Waktu hampir habis.'} {empty.length + partly.length ? `Masih ada ${empty.length + partly.length} soal yang belum selesai dijawab.` : 'Semua soal sudah dijawab.'}</span></div>
	{:else if timeDelayed}
		<div class="strip" role="status"><Glyph name="clock" /><span>Waktu belum diperbarui. Kalau terus begini, panggil pengawas.</span></div>
	{:else if reconnected}
		<div class="strip baik" role="status"><Glyph name="check" /><span>Sudah tersambung lagi.</span></div>
	{/if}
{/snippet}

{#snippet side()}
	<h2>Nomor soal</h2>
	<div class="cells">{@render cells(numbers(() => true))}</div>
	{@render legend()}
	<TextSize bind:value={scale} />
	<button type="button" class="btn sec" disabled={!canFinish} onclick={() => dialog = 'finish'}>Kumpulkan</button>
{/snippet}

{#snippet foot()}
	<button type="button" class="btn quiet ic" aria-label="Soal sebelumnya" disabled={index === 0} onclick={() => go(index - 1)}><Glyph name="left" /></button>
	<button type="button" class="btn quiet flag" aria-pressed={!!unsure[index]} onclick={() => onunsure(index)}><Glyph name="flag" />Ragu-ragu</button>
	{#if index < questions.length - 1}
		<button type="button" class="btn pri" onclick={() => go(index + 1)}>Berikutnya<Glyph name="right" /></button>
	{:else}
		<button type="button" class="btn pri" disabled={!canFinish} onclick={() => dialog = 'finish'}>Selesai</button>
	{/if}
{/snippet}

{#snippet overlay()}
	{#if dialog === 'numbers'}
		<SheetDialog title="Nomor soal" onclose={() => dialog = ''}>
			<div class="cells">{@render cells(numbers(() => true))}</div>
			{@render legend()}
			<TextSize bind:value={scale} />
			<div class="acts"><button type="button" class="btn sec" disabled={!canFinish} onclick={() => dialog = 'finish'}>Selesai dan kumpulkan</button></div>
		</SheetDialog>
	{:else if dialog === 'finish'}
		<SheetDialog title={empty.length || partly.length ? 'Masih ada soal yang belum selesai' : 'Kumpulkan jawaban?'} onclose={() => dialog = ''}>
			{#each [{ list: empty, text: 'belum dijawab' }, { list: partly, text: 'belum lengkap' }, { list: doubtful, text: 'masih ragu-ragu' }].filter(g => g.list.length) as group (group.text)}
				<div class="sum"><b>{group.list.length} {group.text}</b><div class="miss">{@render cells(group.list)}</div></div>
			{/each}
			<p>Setelah dikumpulkan, jawaban tidak bisa diubah lagi.</p>
			<div class="acts">
				<button type="button" class="btn sec" onclick={() => dialog = ''}>Periksa lagi</button>
				<button type="button" class="btn pri" onclick={() => { dialog = ''; onfinish(); }}>Kumpulkan</button>
			</div>
		</SheetDialog>
	{/if}
{/snippet}

<ExamFrame {head} {strip} {side} {foot} {overlay} bind:desktop {scale} label="Soal nomor {index + 1}">
	{#key index}
		<QuestionSheet bind:this={current} question={q} number={index + 1} answer={answers[index]} onanswer={a => onanswer(index, a)} {files} {desktop} />
	{/key}
</ExamFrame>
