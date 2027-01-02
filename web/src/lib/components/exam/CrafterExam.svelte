<script module lang="ts">
	import type { CrafterScreen, StepStart } from '#lib/crafter/player.js';
	import type { StepEvent, StepReply } from '#lib/exam/steps.js';

	/** What the server adds for an exam that uses the student page of Aether Quiz Crafter. */
	export interface CrafterSheet { screen: CrafterScreen; files: number[]; animate: boolean }

	/** A quiz that is given question by question; the server decides every step. */
	export interface StepSheet {
		start: StepStart;
		animate: boolean;
		step: (event: StepEvent) => Promise<StepReply>;
		hold: (event: StepEvent | null) => void;
		/** The last question is done. */
		done: () => void;
		/** The student leaves the result. */
		close: () => void;
	}
</script>

<script lang="ts">
	import { onMount, tick } from 'svelte';
	import type { ExamState, ExamView, StepView } from '#lib/crafter/player.js';
	import type { Played, QuestionFiles } from '#lib/exam/files.svelte.js';
	import { examNotice } from '#lib/exam/notice.js';
	import type { ExamPart } from '#lib/exam/parts.js';
	import { progress, type Answer, type Sheet } from '#lib/exam/sheet.js';
	import { toastState } from '#lib/stores/toast.svelte.js';
	import { supportsFullscreen, toggleFullscreen } from '#lib/utils/platform.js';

	interface Props {
		/** One of these two. */
		crafter?: CrafterSheet;
		steps?: StepSheet;
		/** That page cannot be shown here. */
		onfail: () => void;
		sheet: Sheet;
		files: QuestionFiles;
		student: string;
		answers: Answer[];
		unsure: boolean[];
		index: number;
		onanswer: (index: number, answer: Answer) => void;
		onunsure: (index: number) => void;
		onmove: (index: number) => void;
		remaining?: number;
		online: boolean;
		reconnected: boolean;
		timeDelayed: boolean;
		saved: boolean;
		copied: boolean;
		blocked: boolean;
		canFinish: boolean;
		onfinish: () => void;
		/** Of a test in two parts. */
		part?: ExamPart;
		onpart?: () => void;
		/** Said instead of where the answers are kept, for a sample. */
		sample?: string;
	}
	const { crafter, steps, onfail, sheet, files, student, answers, unsure, index, onanswer, onunsure, onmove, remaining, online, reconnected, timeDelayed,
		saved, copied, blocked, canFinish, onfinish, part, onpart, sample }: Props = $props();

	let host = $state<HTMLElement>();
	let view = $state.raw<ExamView>();
	let fullscreen = $state(false);
	let canFullscreen = $state(false);

	// The exam page renews all it passes every second; effects follow only what really changed.
	const covered = $derived(blocked);
	let given = $state.raw<CrafterScreen['files']>({});
	const used = $derived(crafter?.screen.files ?? given);
	const list = $derived(crafter?.files ?? [...new Set(Object.values(given).map(f => f.file))]);
	const unfinished = $derived(sheet.questions.filter((q, i) => i >= (part?.from ?? 0) && q.type !== 'info' && progress(q, answers[i]) !== 'done').length);
	const missing = $derived(list.some(file => files.failed(file)));
	const note = $derived.by<ExamState['note']>(() => {
		const notice = examNotice({ saved, toast: toastState.items.at(-1), online, remaining, unfinished, timeDelayed, reconnected, stepwise: !!steps });
		if (notice) return { kind: notice.kind, text: notice.text };
		if (missing) return { kind: 'warn', text: 'Sebagian gambar atau rekaman belum termuat. Sedang dicoba lagi.' };
		return { kind: 'good', text: sample ?? (online && copied ? 'Jawaban tersimpan' : 'Tersimpan di perangkat ini') };
	});
	const shown = $derived<ExamState>({ left: remaining ?? null, note, canFull: canFullscreen, full: fullscreen });

	$effect(() => view?.update(shown));
	$effect(() => {
		for (const [id, { file }] of Object.entries(used)) {
			const url = files.url(file);
			if (url) view?.file(id, url);
		}
	});
	$effect(() => {
		if (!missing) return;
		const timer = setInterval(() => void files.loadAll(list), 5000);
		return () => clearInterval(timer);
	});
	// Messages belong to the bar of that page. Under a dialog they stay in front.
	$effect(() => {
		toastState.inline = !covered && !!view;
		return () => { toastState.inline = false; };
	});
	// After a message the keyboard goes on inside the question.
	$effect(() => {
		if (covered) return () => void tick().then(() => host?.shadowRoot?.querySelector<HTMLElement>('main')?.focus({ preventScroll: true }));
	});

	/** A download that hangs on a weak connection must not keep the exam waiting. */
	const intime = <T,>(job: Promise<T>): Promise<T> => Promise.race([job, new Promise<never>((_, refuse) => setTimeout(() => refuse(new Error('too slow')), 8000))]);

	async function load(): Promise<typeof import('#lib/crafter/player.js')> {
		for (const wait of [800, 2500]) {
			try {
				return await intime(import('#lib/crafter/player.js'));
			} catch { await new Promise(done => setTimeout(done, wait)); }
		}
		return intime(import('#lib/crafter/player.js'));
	}

	/** Sends what is on the screen, before the quiz is handed in. */
	export const flush = (): Promise<unknown> => (view as StepView | undefined)?.flush?.() ?? Promise.resolve();

	onMount(() => {
		let gone = false;
		const watch = () => { fullscreen = Boolean(document.fullscreenElement); };
		canFullscreen = supportsFullscreen();
		document.addEventListener('fullscreenchange', watch);
		const fail = (error: unknown) => {
			if (gone) return;
			console.error('[exam] Quiz Crafter page', error);
			onfail();
		};
		void (async () => {
			try {
				const { mountExam, mountSteps } = await load();
				// The wrong font first would move the lines while someone reads.
				await Promise.race([document.fonts.load('600 16px Onest'), new Promise(done => setTimeout(done, 1500))]).catch(() => {});
				if (gone || !host) return;
				const sounds = { played: files.played, setPlayed: (key: string, played: Played) => files.setPlayed(key, played) };
				if (steps) {
					view = mountSteps(host, {
						start: steps.start, student, animate: steps.animate, state: shown, sounds,
						on: {
							step: steps.step, hold: steps.hold, finish: steps.done, close: steps.close, full: () => void toggleFullscreen(), failed: fail,
							load: more => {
								given = { ...given, ...more };
								void files.loadAll(list);
							}
						}
					});
				} else if (crafter) view = mountExam(host, {
					screen: crafter.screen, student, animate: crafter.animate, start: { index, answers, unsure }, part, state: shown, sounds,
					on: { answer: onanswer, unsure: onunsure, move: at => { onpart?.(); onmove(at); }, finish: () => { if (canFinish) onfinish(); }, full: () => void toggleFullscreen(), failed: fail }
				});
			} catch (error) { fail(error); }
		})();
		return () => {
			gone = true;
			document.removeEventListener('fullscreenchange', watch);
			view?.close();
		};
	});
</script>

{#if !view}<p class="absolute inset-0 grid place-items-center text-[var(--text-secondary)]" role="status">Memuat soal…</p>{/if}
<div bind:this={host} class="h-full" inert={covered}></div>

<style>
	/* Fonts named inside a shadow root do not load, so they are named here. */
	@font-face { font-family: 'Onest'; src: url('/fonts/crafter/onest.woff2') format('woff2'); font-weight: 100 900; font-display: swap; }
	@font-face { font-family: 'Onest'; src: url('/fonts/crafter/onest-ext.woff2') format('woff2'); font-weight: 100 900; unicode-range: U+100-24F, U+1E00-1EFF, U+20A6-20BF; }
	@font-face { font-family: 'Onest'; src: url('/fonts/crafter/onest-math.woff2') format('woff2'); font-weight: 100 900; unicode-range: U+B1, U+D7, U+F7, U+2190-2199, U+21A9, U+2248, U+2260, U+2264-2265; }
	@font-face { font-family: 'JetBrains Mono'; src: url('/fonts/crafter/mono.woff2') format('woff2'); font-weight: 100 800; }
</style>
