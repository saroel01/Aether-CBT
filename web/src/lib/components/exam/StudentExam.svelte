<script lang="ts">
	import { onMount, tick, untrack } from 'svelte';
	import type { QuestionFiles } from '#lib/exam/files.svelte.js';
	import { examNotice, isLow, type NoticeKind } from '#lib/exam/notice.js';
	import type { ExamPart } from '#lib/exam/parts.js';
	import { countQuestions, numbering, progress, type Answer, type Sheet } from '#lib/exam/sheet.js';
	import { toastState } from '#lib/stores/toast.svelte.js';
	import { supportsFullscreen, toggleFullscreen } from '#lib/utils/platform.js';
	import ExamFrame from './ExamFrame.svelte';
	import Glyph, { type GlyphName } from './Glyph.svelte';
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
		/** Hands in, or ends Part 1 of a test in two parts. */
		onfinish: () => void;
		part?: ExamPart;
		/** Part 2 has just come. */
		partBegins?: boolean;
		onpart?: () => void;
	}
	const { sheet, files, label, student, answers, unsure, index, onanswer, onunsure, onmove, remaining, online, reconnected, timeDelayed, saved, copied,
		blocked, canFinish, onfinish, part, partBegins = false, onpart }: Props = $props();

	const NOTICE_GLYPH: Readonly<Record<NoticeKind, GlyphName>> = { bad: 'alert', off: 'off', warn: 'clock', good: 'check' };
	const SIZE_KEY = 'aether_exam_text_size';
	const questions = $derived(sheet.questions);
	const q = $derived(questions[index]!);
	const names = $derived(numbering(questions));
	const from = $derived(part?.from ?? 0);
	const open = $derived(questions.slice(from).filter(x => x.type !== 'info').length);
	const total = $derived(part?.total ?? countQuestions(questions));
	const endsPart = $derived(part?.part === 1);
	const states = $derived(questions.map((x, i) => progress(x, answers[i])));
	const empty = $derived(numbers(i => states[i] === 'empty'));
	const partly = $derived(numbers(i => states[i] === 'part'));
	const doubtful = $derived(numbers(i => !!unsure[i]));
	const unfinished = $derived(empty.length + partly.length);
	const low = $derived(isLow(remaining));
	const notice = $derived(examNotice({ saved, toast: toastState.items.at(-1), online, remaining, unfinished, timeDelayed, reconnected }));
	let desktop = $state(false);
	let landscape = $state(false);
	let scale = $state(1);
	let hideTime = $state(false);
	let dialog = $state<'' | 'numbers' | 'finish'>('');
	let fullscreen = $state(false);
	let canFullscreen = $state(false);
	/** The option in focus was pressed, not reached with the keyboard. */
	let pressed = false;

	function numbers(match: (i: number) => boolean): number[] {
		return questions.map((_, i) => i).filter(i => i >= from && match(i));
	}
	function go(i: number): void {
		dialog = '';
		if (i < from || i >= questions.length || i === index) return;
		onmove(i);
		toTop();
	}
	function begin(): void {
		onpart?.();
		toTop();
	}
	function toTop(): void {
		void tick().then(() => {
			const main = document.querySelector<HTMLElement>('.soal main');
			main?.scrollTo({ top: 0 });
			// Whoever listens hears the new question, and Tab goes on from there.
			main?.focus({ preventScroll: true });
			document.querySelector('.soal .side [aria-current]')?.scrollIntoView({ block: 'nearest' });
		});
	}
	function clock(seconds: number): string {
		const two = (n: number) => String(n).padStart(2, '0');
		const h = Math.floor(seconds / 3600);
		return (h ? h + ':' : '') + two(Math.floor(seconds / 60) % 60) + ':' + two(seconds % 60);
	}
	/** Keys never change an answer by accident. After a press arrows scroll; whoever comes to the
	 * options with Tab walks through them with arrows and chooses with Space or Enter. */
	/** What the arrows scroll: the text of a long question, else the whole question. */
	function scroller(): Element | null {
		const main = document.querySelector('.soal main');
		return [...document.querySelectorAll('.soal .split>.left,.soal .split>.ans')].find(el => el.scrollHeight > el.clientHeight + 1 && getComputedStyle(el).overflowY === 'auto') ?? main;
	}
	function spoken(seconds: number): string {
		const h = Math.floor(seconds / 3600);
		const m = Math.floor(seconds / 60) % 60;
		return `Sisa waktu ${h ? h + ' jam ' : ''}${h || m ? m + ' menit' : 'kurang dari 1 menit'}`;
	}
	function keys(e: KeyboardEvent): void {
		if (e.key === 'Tab') pressed = false;
		if (blocked || dialog || e.defaultPrevented || e.ctrlKey || e.metaKey || e.altKey || document.querySelector('.soal [role=dialog]')) return;
		const el = e.target instanceof HTMLElement ? e.target : undefined;
		const option = el instanceof HTMLInputElement && (el.type === 'radio' || el.type === 'checkbox') ? el : undefined;
		if (el instanceof HTMLTextAreaElement || (el instanceof HTMLInputElement && !option) || el?.closest('audio,video')) return;
		const marked = !!option && !pressed;
		const step = e.key === 'ArrowDown' ? 1 : e.key === 'ArrowUp' ? -1 : 0;
		if (e.key === 'ArrowRight') go(index + 1);
		else if (e.key === 'ArrowLeft') go(index - 1);
		else if (step && option && marked) {
			const all = [...option.closest('[role=radiogroup],[role=group]')?.querySelectorAll<HTMLInputElement>('input:enabled') ?? []];
			all[all.indexOf(option) + step]?.focus();
		} else if (step && !el?.closest('.side')) scroller()?.scrollBy({ top: step * 60 });
		else if (e.key === 'Enter' && option && marked) option.click();
		// Space after a press must not undo it.
		else if (!(e.key === ' ' && option && !marked)) return;
		e.preventDefault();
	}
	// Notices belong to the bar of the exam. Under a dialog the bar is covered, so there they stay in front.
	$effect(() => {
		toastState.inline = !blocked;
		return () => { toastState.inline = false; };
	});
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

<svelte:window onkeydown={keys} onpointerdown={() => pressed = true} />

{#snippet cells(list: number[])}
	{#each list as i (i)}
		<button type="button" class="cell num" class:d={states[i] === 'done'} class:s={states[i] === 'part'} class:c={i === index} class:r={unsure[i]}
			aria-current={i === index ? 'true' : undefined}
			aria-label="{names[i]!.name}{questions[i]!.type === 'info' ? '' : states[i] === 'done' ? ', sudah dijawab' : states[i] === 'part' ? ', belum lengkap' : ', belum dijawab'}{unsure[i] ? ', ragu-ragu' : ''}"
			onclick={() => go(i)}>{names[i]!.mark}</button>
	{/each}
{/snippet}

{#snippet legend()}
	<div class="leg"><span><i class="d"></i>Dijawab</span><span><i class="s"></i>Belum lengkap</span><span><i></i>Belum</span><span><i class="r"></i>Ragu-ragu</span></div>
{/snippet}

{#snippet saving()}
	{#if !saved}<Glyph name="alert" />Belum tersimpan{:else if online && copied}<Glyph name="saved" />Jawaban tersimpan{:else}<Glyph name="off" />Tersimpan di perangkat ini{/if}
{/snippet}

{#snippet head()}
	<div class="pos num"><b>{names[index]!.name}</b><small>{part ? `Bagian ${part.part} · ${total} soal` : q.type === 'info' ? total + ' soal' : `dari ${total} soal`}</small></div>
	<h1 class="ttl"><b>{label}</b>{#if part}<small>Bagian {part.part} dari 2{student ? ` · ${student}` : ''}</small>{:else if student}<small>{student}</small>{/if}</h1>
	<span class="gap"></span>
	{#if desktop}<span class="stt">{@render bar()}</span>{/if}
	{#if low || !hideTime}
		<span class="tm num" class:low role="timer" aria-label={remaining === undefined ? 'Sisa waktu belum diketahui' : spoken(remaining)}>{remaining === undefined ? '--:--' : clock(remaining)}</span>
	{/if}
	{#if canFullscreen && desktop}
		<button type="button" class="btn ic" aria-label={fullscreen ? 'Keluar dari layar penuh' : 'Layar penuh'} onclick={() => void toggleFullscreen()}><Glyph name="full" /></button>
	{/if}
	<button type="button" class="dfs" aria-label="Daftar soal" onclick={() => dialog = 'numbers'}><Glyph name="grid" /><span>Daftar<i>{' soal'}</i></span></button>
	<span class="rel" aria-hidden="true" style:--p="{100 * (1 - unfinished / Math.max(1, open))}%"></span>
{/snippet}

{#snippet message(icon: GlyphName, text: string, role: 'alert' | 'status', good = false)}
	<span class="pesan" class:baik={good} {role}><Glyph name={icon} /><span>{text}</span></span>
{/snippet}

<!-- One place that is always there, so a message never moves the options under a finger. -->
{#snippet bar()}
	{#if notice}{@render message(NOTICE_GLYPH[notice.kind], notice.text, notice.urgent ? 'alert' : 'status', notice.kind === 'good')}
	{:else}<span class="aman">{@render saving()}<span class="maju num">{unfinished ? `${unfinished} belum selesai` : 'Semua sudah dijawab'}</span></span>{/if}
{/snippet}

{#snippet strip()}
	{#if !desktop}<div class="pita" role="region" aria-label="Keadaan ujian">{@render bar()}</div>{/if}
{/snippet}

{#snippet settings()}
	<TextSize bind:value={scale} />
	<div class="fsz">
		<span>Sisa waktu</span>
		<div class="seg" role="group" aria-label="Sisa waktu">
			<button type="button" aria-pressed={!hideTime} onclick={() => hideTime = false}>Tampil</button>
			<button type="button" aria-pressed={hideTime} onclick={() => hideTime = true}>Sembunyi</button>
		</div>
	</div>
{/snippet}

{#snippet side()}
	<h2>Daftar soal<small class="num">{unfinished ? `${unfinished} belum selesai` : 'Semua dijawab'}</small></h2>
	<div class="cells">{@render cells(numbers(() => true))}</div>
	{@render legend()}
	<div class="atur">
		{@render settings()}
		<button type="button" class="btn" disabled={!canFinish} onclick={() => dialog = 'finish'}>{endsPart ? 'Selesaikan Bagian 1' : 'Kumpulkan'}</button>
	</div>
{/snippet}

{#snippet foot()}
	<button type="button" class="btn ic" aria-label="Soal sebelumnya" disabled={index <= from} onclick={() => go(index - 1)}><Glyph name="left" /></button>
	<button type="button" class="btn flag" aria-pressed={!!unsure[index]} onclick={() => onunsure(index)}><Glyph name="flag" />Ragu-ragu</button>
	{#if index < questions.length - 1}
		<button type="button" class="btn pri" onclick={() => go(index + 1)}>Berikutnya<Glyph name="right" /></button>
	{:else}
		<button type="button" class="btn pri" disabled={!canFinish} onclick={() => dialog = 'finish'}>{endsPart ? 'Selesaikan Bagian 1' : 'Selesai'}</button>
	{/if}
{/snippet}

{#snippet overlay()}
	{#if partBegins && !blocked}
		<SheetDialog title="Bagian 1 selesai" onclose={begin}>
			<p class="ingat">Masih ada {open} soal di Bagian 2. Soalnya bisa berbeda dengan soal teman Anda. Waktu tetap berjalan.</p>
			<div class="acts"><button type="button" class="btn pri" onclick={begin}>Mulai Bagian 2</button></div>
		</SheetDialog>
	{:else if dialog === 'numbers'}
		<SheetDialog title="Daftar soal" onclose={() => dialog = ''}>
			<div class="cells">{@render cells(numbers(() => true))}</div>
			{@render legend()}
			<div class="atur">{@render settings()}</div>
			<div class="acts"><button type="button" class="btn" disabled={!canFinish} onclick={() => dialog = 'finish'}>{endsPart ? 'Selesaikan Bagian 1' : 'Selesai dan kumpulkan'}</button></div>
		</SheetDialog>
	{:else if dialog === 'finish'}
		<SheetDialog title={empty.length || partly.length ? 'Masih ada soal yang belum selesai' : endsPart ? 'Selesaikan Bagian 1?' : 'Kumpulkan jawaban?'} onclose={() => dialog = ''}>
			<p class="ingat">{endsPart ? 'Setelah itu Bagian 1 tidak bisa dibuka lagi.' : 'Setelah dikumpulkan, jawaban tidak bisa diubah lagi.'}</p>
			{#each [{ list: empty, text: 'belum dijawab' }, { list: partly, text: 'belum lengkap' }, { list: doubtful, text: 'masih ragu-ragu' }].filter(g => g.list.length) as group (group.text)}
				<div class="sum"><b>{group.list.length} {group.text}</b><div class="cells">{@render cells(group.list)}</div></div>
			{/each}
			<div class="acts">
				<button type="button" class="btn" class:pri={unfinished} onclick={() => dialog = ''}>Periksa lagi</button>
				<button type="button" class="btn" class:pri={!unfinished} onclick={() => { dialog = ''; onfinish(); }}>{endsPart ? 'Selesaikan Bagian 1' : 'Kumpulkan'}</button>
			</div>
		</SheetDialog>
	{/if}
{/snippet}

<ExamFrame {head} {strip} {side} {foot} {overlay} bind:desktop bind:landscape {scale} label={names[index]!.name}>
	{#key index}
		<QuestionSheet question={q} passage={q.passage === undefined ? undefined : sheet.passages?.[q.passage]} number={q.type === 'info' ? '' : names[index]!.mark} answer={answers[index]} onanswer={a => onanswer(index, a)} {files} {desktop} {landscape} />
	{/key}
</ExamFrame>
