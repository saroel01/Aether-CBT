<script module lang="ts">
	export interface KeyArea { shape: 'rectangle' | 'oval' | 'freeform'; box: [number, number, number, number]; points?: [number, number][]; correct: boolean }
	/** The key of a question, for teachers. */
	export interface Solution extends Answer {
		accepted?: string[][];
		rule?: string;
		areas?: KeyArea[];
		scores?: number[];
		partial?: boolean;
		penalty?: number;
		case_sensitive?: boolean;
	}
</script>

<script lang="ts">
	import { onDestroy, tick, type Snippet } from 'svelte';
	import {
		contents, currentOrder, hasTray, howTo, isChoice, isFull, isLong, isNumber, isUsed, layout, letter, mark, optionHtml, optionMark, pick, pickedText, pictures, plain, put,
		readable, cropped, isTaken, slotCount, takeOut, takesSeveral, wordCount, type Answer, type Item, type Media, type Part, type Passage, type Question
	} from '#lib/exam/sheet.js';
	import type { QuestionFiles } from '#lib/exam/files.svelte.js';
	import Glyph from './Glyph.svelte';
	import Recording from './Recording.svelte';
	import SheetDialog from './SheetDialog.svelte';
	import ZoomView, { type ZoomPicture } from './ZoomView.svelte';

	interface Props {
		question: Question;
		/** The text this question is about. */
		passage?: Passage;
		/** What the teacher wrote about the right answer. */
		explanation?: Passage;
		/** As it stands in the list; empty for a page to read. */
		number: string;
		answer?: Answer;
		/** Left out on the teacher's screen, where nothing can be changed. */
		onanswer?: (answer: Answer) => void;
		files: QuestionFiles;
		desktop: boolean;
		/** A phone held sideways, with the question and the answer next to each other. */
		landscape?: boolean;
		solution?: Solution;
		/** What the student answered, shown next to the key when they read their result. */
		mine?: Answer;
		info?: Snippet;
	}
	const { question: q, passage, explanation, number, answer: given, onanswer, files, desktop, landscape = false, solution, mine, info }: Props = $props();

	const uid = $props.id();
	const teacher = $derived(!onanswer);
	const answer = $derived(teacher ? solution : given);
	const images = $derived(pictures(q.media));
	const other = $derived((q.media ?? []).filter(m => m.kind !== 'image'));
	/** The picture that carries the marks or the targets is part of the answer. */
	const canvas = $derived(q.type === 'hotspot' || (q.type === 'place' && q.targets?.some(t => t.area)) ? images[0] : undefined);
	const arrangement = $derived(layout(q, passage));
	const figures = $derived(images.filter(m => m !== canvas));
	const tray = $derived(hasTray(q));
	const portrait = $derived(!teacher && !desktop && !landscape);
	const slots = $derived(slotCount(q));
	const optionPicture = (o: Item | undefined): Media | undefined => pictures(o?.media)[0];
	const recordings = (o: Item | undefined): Media[] => (o?.media ?? []).filter(m => m.kind !== 'image');
	/** What stands for an option that is only heard or seen playing. */
	const spoken = (o: Item | undefined, i: number): string => {
		const heard = o?.html || optionPicture(o) ? undefined : recordings(o)[0];
		if (!heard) return '';
		const title = heard.title?.trim();
		const own = title && (q.options ?? []).filter(x => recordings(x)[0]?.title?.trim() === title).length === 1;
		return own ? title : (heard.kind === 'audio' ? 'Suara ' : 'Video ') + letter(i);
	};
	const nameOf = (o: Item | undefined, i: number): string => plain(o?.html) || spoken(o, i) || 'Gambar ' + (i + 1);
	const withPictures = $derived((q.options ?? []).some(o => optionPicture(o)));
	const set = (a: Answer): void => onanswer?.(a);

	// The key lists options next to their places. Without the key a teacher sees them sorted,
	// or the order on the screen would tell the answer.
	const sorted = $derived((q.options ?? []).map((o, i) => ({ i, text: plain(o.html) })).sort((a, b) => a.text.localeCompare(b.text, 'id', { numeric: true })).map(o => o.i));
	const shown = $derived(teacher ? sorted : (q.options ?? []).map((_, i) => i));

	/* Places and tray: press a place, then its option, or the other way round. */
	let active = $state(-1);
	let held = $state(-1);
	let over = $state(-1);
	let menu = $state.raw<{ slot: number; anchor: HTMLElement }>();
	const targetName = (slot: number): string => {
		const target = q.targets?.[slot];
		return plain(target?.html) || (target ? 'kotak nomor ' + (slot + 1) : 'kotak ke-' + (slot + 1));
	};
	function place(slot: number, option: number): void {
		active = held = -1;
		set(put(q, answer, slot, option));
	}
	/** A target for several options that is full takes nothing more; one option is replaced. */
	const refuses = (slot: number): boolean => isTaken(q, answer, slot) && q.targets![slot]!.limit! > 1;
	function pressSlot(slot: number, el: HTMLElement): void {
		if (teacher || performance.now() < quietUntil) return;
		if (q.type === 'select') { active = slot; menu = { slot, anchor: el }; return; }
		if (held >= 0) return place(slot, held);
		const inside = contents(q, answer, slot);
		if (inside.length && q.type !== 'place') { set(takeOut(q, answer, slot, inside[0]!)); active = slot; return; }
		active = active === slot ? -1 : slot;
	}
	function pressOption(option: number): void {
		if (teacher || performance.now() < quietUntil || isUsed(q, answer, option)) return;
		if (active >= 0) return place(active, option);
		held = held === option ? -1 : option;
	}
	const allFilled = $derived(tray && Array.from({ length: slots }, (_, i) => i).every(i => contents(q, answer, i).length > 0));

	/* Dragging an option to its place. */
	let ghost = $state.raw<{ option: number; left: number; top: number; width: number }>();
	let quietUntil = 0;
	let stopDrag: (() => void) | undefined;
	let root = $state<HTMLDivElement>();
	function grabOption(e: PointerEvent, option: number): void {
		if (teacher || e.button || isUsed(q, answer, option)) return;
		const from = (e.currentTarget as HTMLElement).getBoundingClientRect();
		const frame = root!.closest('.soal')!.getBoundingClientRect();
		const lift = e.pointerType === 'touch' ? 18 : 0;
		const scroller = [root!.querySelector<HTMLElement>('.ans'), root!.closest('main')].find(el => el && el.scrollHeight > el.clientHeight + 1 && getComputedStyle(el).overflowY === 'auto');
		const move = (m: PointerEvent): void => {
			if (m.pointerId !== e.pointerId) return;
			const dx = m.clientX - e.clientX;
			const dy = m.clientY - e.clientY;
			if (!ghost && Math.hypot(dx, dy) < 7) return;
			ghost = { option, left: from.left - frame.left + dx, top: from.top - frame.top + dy - lift, width: from.width };
			let near = 44;
			let best = -1;
			for (const el of root!.querySelectorAll<HTMLElement>('[data-slot]')) {
				if (refuses(Number(el.dataset.slot))) continue;
				const r = el.getBoundingClientRect();
				const d = Math.hypot(Math.max(r.left - m.clientX, 0, m.clientX - r.right), Math.max(r.top - m.clientY, 0, m.clientY - r.bottom));
				if (d < near) { near = d; best = Number(el.dataset.slot); }
			}
			over = best;
			if (!scroller) return;
			const area = scroller.getBoundingClientRect();
			if (m.clientY < area.top + 50) scroller.scrollTop -= 10;
			else if (best < 0 && m.clientY > area.bottom - 30) scroller.scrollTop += 10;
		};
		const end = (m: PointerEvent): void => {
			if (m.pointerId !== e.pointerId) return;
			const target = over;
			const dragged = !!ghost;
			stopDrag?.();
			if (!dragged) return;
			quietUntil = performance.now() + 60; // the click that follows a drag is not a press
			if (target >= 0 && m.type === 'pointerup') place(target, option);
		};
		stopDrag?.();
		stopDrag = () => {
			removeEventListener('pointermove', move);
			removeEventListener('pointerup', end);
			removeEventListener('pointercancel', end);
			ghost = undefined;
			over = -1;
			stopDrag = undefined;
		};
		addEventListener('pointermove', move);
		addEventListener('pointerup', end);
		addEventListener('pointercancel', end);
	}

	/* Putting rows in order, with arrows or by dragging the handle. */
	const order = $derived(q.type === 'order' ? (teacher && !solution?.order ? sorted : currentOrder(q, answer)) : []);
	let row = $state.raw<{ from: number; to: number; dy: number; step: number }>();
	let list = $state<HTMLOListElement>();
	function reorder(from: number, to: number): void {
		const next = [...order];
		next.splice(to, 0, ...next.splice(from, 1));
		set({ order: next });
	}
	async function nudge(from: number, step: number): Promise<void> {
		const option = order[from];
		reorder(from, from + step);
		await tick();
		const buttons = list?.querySelectorAll<HTMLButtonElement>(`[data-row="${option}"] .mv button`);
		(buttons?.[step < 0 ? 0 : 1]?.disabled ? buttons[step < 0 ? 1 : 0] : buttons?.[step < 0 ? 0 : 1])?.focus({ preventScroll: true });
	}
	function grabRow(e: PointerEvent, from: number): void {
		if (teacher || e.button || !list) return;
		e.preventDefault();
		const rects = [...list.children].map(el => el.getBoundingClientRect());
		const own = rects[from]!;
		const step = own.height + (rects.length > 1 ? rects[1]!.top - rects[0]!.bottom : 0);
		const move = (m: PointerEvent): void => {
			if (m.pointerId !== e.pointerId) return;
			const dy = Math.min(rects.at(-1)!.bottom - own.bottom, Math.max(rects[0]!.top - own.top, m.clientY - e.clientY));
			let to = from;
			rects.forEach((r, i) => {
				const middle = r.top + r.height / 2;
				if (i > from && own.bottom + dy > middle) to = i;
				if (i < from && own.top + dy < middle) to = Math.min(to, i);
			});
			row = { from, to, dy, step };
		};
		const end = (m: PointerEvent): void => {
			if (m.pointerId !== e.pointerId) return;
			const done = row;
			stopDrag?.();
			if (done && m.type === 'pointerup') reorder(done.from, done.to);
		};
		stopDrag?.();
		stopDrag = () => {
			removeEventListener('pointermove', move);
			removeEventListener('pointerup', end);
			removeEventListener('pointercancel', end);
			row = undefined;
			stopDrag = undefined;
		};
		row = { from, to: from, dy: 0, step };
		addEventListener('pointermove', move);
		addEventListener('pointerup', end);
		addEventListener('pointercancel', end);
	}
	function shift(i: number): string {
		if (!row) return '';
		if (i === row.from) return `translateY(${row.dy}px)`;
		if (i > row.from && i <= row.to) return `translateY(${-row.step}px)`;
		if (i < row.from && i >= row.to) return `translateY(${row.step}px)`;
		return '';
	}
	function rowNumber(i: number): number {
		if (!row) return i + 1;
		if (i === row.from) return row.to + 1;
		return i + 1 + (i > row.from && i <= row.to ? -1 : 0) + (i < row.from && i >= row.to ? 1 : 0);
	}
	onDestroy(() => stopDrag?.());
	// A drag is no scroll gesture. Without this Chrome may swallow the tap right after it.
	$effect(() => {
		const hold = (e: TouchEvent): void => { if ((ghost || row) && e.cancelable) e.preventDefault(); };
		root?.addEventListener('touchmove', hold, { passive: false });
		return () => root?.removeEventListener('touchmove', hold);
	});

	/* Marking a picture. */
	function press(e: MouseEvent): void {
		if (teacher) return;
		const r = (e.currentTarget as HTMLElement).getBoundingClientRect();
		set(mark(q, answer, [(e.clientX - r.left) / r.width, (e.clientY - r.top) / r.height], r.width, r.height));
	}

	/* Pictures in large. */
	let zoom = $state.raw<{ pictures: ZoomPicture[]; at: number }>();
	const gallery = $derived.by<ZoomPicture[]>(() => [
		...pictures(passage?.media).map(m => ({ file: m.file, title: m.alt || 'Gambar bacaan' })),
		...pictures(explanation?.media).map(m => ({ file: m.file, title: m.alt || 'Gambar pembahasan' })),
		...images.map((m, i) => ({ file: m.file, media: m, title: m.alt || (images.length > 1 ? 'Gambar soal ' + (i + 1) : 'Gambar soal') })),
		...(q.options ?? []).flatMap((o, i) => pictures(o.media).map(m => ({
			file: m.file, title: plain(o.html) || (isChoice(q) ? 'Pilihan ' + letter(i) : 'Gambar ' + (i + 1)), ...(isChoice(q) ? { option: i } : {})
		}))),
		...(q.targets ?? []).flatMap((t, i) => pictures(t.media).map(m => ({ file: m.file, title: plain(t.html) || 'Gambar ' + (i + 1) })))
	]);
	function enlarge(file: number): void {
		const at = gallery.findIndex(p => p.file === file);
		zoom = at < 0 ? { pictures: [{ file, title: 'Gambar soal' }], at: 0 } : { pictures: gallery, at };
	}
	/** Pictures inside a text have no button of their own; pressing them enlarges them. */
	function pressText(e: MouseEvent): void {
		if (e.target instanceof HTMLImageElement && e.target.dataset.file) enlarge(Number(e.target.dataset.file));
	}

	/* Options that do not fit become a row that slides sideways under a finger. A mouse cannot
	   slide it, so there they wrap and scroll down. */
	let pieces = $state<HTMLDivElement>();
	let sliding = $state(false);
	async function measure(): Promise<void> {
		sliding = false;
		await tick();
		if (!pieces || teacher || !matchMedia('(pointer: coarse)').matches) return;
		const left = pieces.closest<HTMLElement>('.left');
		sliding = pieces.scrollHeight > pieces.clientHeight + 2
			|| (!!left && getComputedStyle(left).display === 'flex' && left.scrollHeight > left.clientHeight + 2);
	}
	$effect(() => {
		if (!pieces) return;
		const frame = pieces.closest('.soal')!;
		const watch = new ResizeObserver(() => { void measure(); });
		watch.observe(frame);
		return () => watch.disconnect();
	});

	/* On a phone the options of a long question start below the screen. A button that keeps its
	   place leads to them and back. */
	let tall = $state(false);
	let atAnswers = $state(false);
	$effect(() => {
		const main = root?.closest('main');
		const answers = root?.querySelector<HTMLElement>('.ans');
		if (!main || !answers || !portrait || q.type === 'info') { tall = false; return; }
		const look = (): void => {
			const top = answers.getBoundingClientRect().top - main.getBoundingClientRect().top;
			tall = top + main.scrollTop > main.clientHeight - 60;
			atAnswers = top < main.clientHeight - 130;
		};
		const watch = new ResizeObserver(look);
		watch.observe(main);
		watch.observe(root!);
		main.addEventListener('scroll', look, { passive: true });
		look();
		return () => { watch.disconnect(); main.removeEventListener('scroll', look); };
	});
	function jump(): void {
		const main = root?.closest('main');
		const answers = root?.querySelector<HTMLElement>('.ans');
		if (!main || !answers) return;
		if (atAnswers) { main.scrollTo({ top: 0 }); return; }
		// The question itself is the last paragraph; it stays in view when there is room.
		const top = main.getBoundingClientRect().top - main.scrollTop;
		const options = answers.getBoundingClientRect().top - top;
		const ask = root!.querySelector('.q > :last-child')?.getBoundingClientRect();
		const from = ask && options - (ask.top - top) < main.clientHeight * 0.4 ? ask.top - top : options;
		main.scrollTo({ top: from - 24 });
	}

	const typed = (e: Event): string => (e.currentTarget as HTMLInputElement | HTMLTextAreaElement).value;
	function type(e: Event): void {
		let text = typed(e);
		if (q.type === 'number') {
			text = text.replace(/[^0-9.,\-]/g, '');
			(e.currentTarget as HTMLInputElement).value = text;
		}
		set(q.unit ? { ...answer, text } : { text });
	}
	function typeGap(e: Event, gap: number): void {
		const texts = Array.from({ length: slots }, (_, i) => answer?.texts?.[i] ?? '');
		texts[gap] = typed(e);
		set({ texts });
	}
	const points = new Intl.NumberFormat('id-ID', { maximumFractionDigits: 2 });
	const outline = (a: KeyArea): string => a.shape === 'freeform' && a.points?.length
		? a.points.map(p => `${p[0] * 100},${p[1] * 100}`).join(' ') : '';
</script>

{#snippet rich(html: string | undefined)}{@html readable(html, files.url)}{/snippet}

{#snippet image(m: Media, alt: string, cls = '')}
	{@const url = files.url(m.file)}
	{@const cut = cropped(m)}
	{#if url && cut}
		<svg class="potong {cls}" viewBox="0 0 {cut.width} {cut.height}" width={cut.width} height={cut.height} role="img" aria-label={m.alt || alt}><g transform={cut.move}><image href={url} x={cut.x} y={cut.y} width={m.width} height={m.height} /></g></svg>
	{:else if url}<img class={cls} src={url} width={m.width || undefined} height={m.height || undefined} alt={m.alt || alt} draggable="false" />
	{:else if files.failed(m.file)}<button type="button" class="lost {cls}" onclick={e => { e.preventDefault(); e.stopPropagation(); void files.load(m.file); }}>Gambar belum termuat. Muat lagi</button>
	{:else}<span class="wait {cls}" role="status" aria-label="Memuat gambar"></span>{/if}
{/snippet}

{#snippet sound(m: Media, at: string = q.type === 'info' ? 'bacaan' : number)}<Recording media={m} {files} place={at} free={teacher} />{/snippet}

{#snippet figure(m: Media, alt: string)}
	<div class="fig">
		<button type="button" class="lihat" aria-label="Perbesar {alt.toLowerCase()}" tabindex="-1" onclick={() => enlarge(m.file)}>{@render image(m, alt)}</button>
		<button type="button" class="big" onclick={() => enlarge(m.file)}><Glyph name="big" />Perbesar gambar</button>
	</div>
{/snippet}

{#snippet sounds(o: Item)}{#each (o.media ?? []).filter(m => m.kind !== 'image') as m (m.file)}{@render sound(m)}{/each}{/snippet}

{#snippet thumb(m: Media, alt: string)}
	<button type="button" class="th" aria-label="Perbesar {alt}" onclick={() => enlarge(m.file)}>{@render image(m, alt)}</button>
{/snippet}

{#snippet slot(n: number, cls = '', style = '')}
	{@const inside = contents(q, answer, n)}
	{@const listed = q.type === 'select'}
	{@const option = inside[0]}
	{@const item = !listed && option !== undefined ? q.options?.[option] : undefined}
	{@const chosen = listed && option !== undefined ? q.lists?.[n]?.[option] : undefined}
	{@const pic = optionPicture(item)}
	<button type="button" data-slot={n} class="slot {cls}" {style} class:mn={listed} class:on={option !== undefined} class:act={!listed && active === n}
		class:siap={held >= 0 && option === undefined} class:over={over === n} class:open={menu?.slot === n}
		aria-haspopup={listed && !teacher ? 'dialog' : undefined} aria-pressed={listed || teacher ? undefined : active === n}
		aria-label="{targetName(n)}: {option === undefined ? 'belum diisi' : chosen ?? nameOf(item, option)}"
		tabindex={teacher ? -1 : undefined} onclick={e => pressSlot(n, e.currentTarget)}>
		{#if chosen !== undefined}<span>{chosen}</span>
		{:else if item}{#if pic}{@render image(pic, '', 'pi')}{/if}{#if item.html}<span>{@render rich(item.html)}</span>{:else if spoken(item, option!)}<span>{spoken(item, option!)}</span>{/if}
		{:else}<span>{teacher ? '\u00a0' : listed ? 'Pilih jawaban' : active === n ? 'Pilih' : q.type === 'words' ? '\u00a0' : 'Kosong'}</span>{/if}
		{#if listed}<Glyph name="down" />{:else if item && !teacher}<Glyph name="x" />{/if}
	</button>
{/snippet}

{#snippet bin(n: number)}
	{@const inside = contents(q, answer, n)}
	<div data-slot={n} class="slot" class:on={inside.length} class:act={active === n} class:siap={held >= 0 && !inside.length} class:over={over === n}
		role="group" aria-label={targetName(n)}>
		{#each inside as option (option)}
			{@const item = q.options?.[option]}
			{@const pic = optionPicture(item)}
			<button type="button" class="in" disabled={teacher} aria-label="Keluarkan {nameOf(item, option)}"
				onclick={() => { if (held >= 0 && !refuses(n)) place(n, held); else { active = n; set(takeOut(q, answer, n, option)); } }}>
				{#if pic}{@render image(pic, '', 'pi')}{/if}
				{#if item?.html}<span>{@render rich(item.html)}</span>{:else if spoken(item, option)}<span>{spoken(item, option)}</span>{/if}
				{#if !teacher}<Glyph name="x" />{/if}
			</button>
		{/each}
		{#if !teacher && !isTaken(q, answer, n) && (!inside.length || !allFilled || active === n || held >= 0)}
			<button type="button" class="add" aria-pressed={active === n} aria-label="Isi {targetName(n)}" onclick={e => pressSlot(n, e.currentTarget)}>
				{active === n ? 'Pilih' : inside.length ? 'Tambah' : 'Kosong'}
			</button>
		{/if}
	</div>
{/snippet}

{#snippet choices()}
	{@const several = q.type === 'multiple'}
	{@const tiles = withPictures}
	{@const n = q.options?.length ?? 0}
	<div class={tiles ? 'tiles n' + n + (n > 4 ? ' banyak' : '') : 'opts'} class:multi={several} role={several ? 'group' : 'radiogroup'} aria-label="Pilihan jawaban">
		{#each q.options ?? [] as o, i (i)}
			{@const on = answer?.picks?.includes(i) ?? false}
			{@const pic = optionPicture(o)}
			{@const chosen = mine?.picks?.includes(i) ?? false}
			<label class={tiles ? 'tile' : 'opt'} class:mine={chosen}>
				<input type={several ? 'checkbox' : 'radio'} name="{uid}-p" value={i} checked={on} disabled={teacher || (!on && isFull(q, answer))}
					onchange={e => { set(pick(q, answer, i)); e.currentTarget.checked = answer?.picks?.includes(i) ?? false; }} />
				{#if tiles}
					<span class="pic">{#if pic}{@render image(pic, plain(o.html) || 'Pilihan ' + letter(i))}{/if}</span>
				{/if}
				<span class={tiles ? 'cap' : 'baris'}>
					<span class="mk">{#if several}<Glyph name="check" />{:else}{optionMark(q, i)}{/if}</span>
					{#if several}<b class="hrf">{letter(i)}</b>{/if}
					<span class="tx">{@render rich(optionHtml(q, o))}{@render sounds(o)}{#if chosen}<em class="jwb">Jawaban Anda</em>{/if}</span>
					{#if teacher && solution?.scores?.length}<span class="poin num">{points.format(solution.scores[i] ?? 0)}</span>{/if}
					{#if pic}<button type="button" class="zoom" aria-label="Perbesar gambar {letter(i)}" onclick={e => { e.preventDefault(); enlarge(pic.file); }}><Glyph name="big" /></button>{/if}
				</span>
			</label>
		{/each}
	</div>
{/snippet}

{#snippet accepted(list: string[] | undefined, empty = 'Kunci disembunyikan')}
	<div class="acc" class:no-key={!list}>{#each list ?? [empty] as text, i (i)}<span>{text}</span>{/each}</div>
{/snippet}

{#snippet run(parts: Part[])}
	{#each parts as part, j (j)}
		{#if part.table}
			<div class="gulir"><table><tbody>
				{#each part.table as cells, r (r)}
					<tr>{#each cells as cell, c (c)}<svelte:element this={cell.header ? 'th' : 'td'} colspan={cell.span} rowspan={cell.down}>{@render run(cell.parts)}</svelte:element>{/each}</tr>
				{/each}
			</tbody></table></div>
		{:else if part.gap === undefined}{@render rich(part.html)}
		{:else if q.type !== 'blanks'}{@render slot(part.gap)}
		{:else if teacher}<span class="slot on" style="min-width:64px">{solution?.accepted?.[part.gap]?.join(' / ') ?? '\u00a0'}</span>
		{:else}
			<input class="gapin" aria-label="Bagian kosong {part.gap + 1}" autocomplete="off" autocapitalize="off" autocorrect="off" spellcheck="false" maxlength="500"
				style:width="{Math.max(92, 40 + 10 * (answer?.texts?.[part.gap]?.length ?? 0))}px" value={answer?.texts?.[part.gap] ?? ''} oninput={e => typeGap(e, part.gap!)} />
		{/if}
	{/each}
{/snippet}

{#snippet paragraphs()}
	{#each q.text ?? [] as paragraph, i (i)}<div class="para" dir="auto">{@render run(paragraph)}</div>{/each}
{/snippet}

{#snippet statements()}
	<div class="nyata">
		{#each q.targets ?? [] as t, row (row)}
			{@const pic = optionPicture(t)}
			{@const own = mine?.slots?.[row] ?? -1}
			<fieldset class="baris-nyata" style:--n={q.options?.length}>
				<legend class="tx">{#if pic}{@render thumb(pic, plain(t.html) || 'gambar ' + (row + 1))}{/if}{@render rich(t.html)}{@render sounds(t)}</legend>
				<div class="kolom">
					{#each q.options ?? [] as o, i (i)}
						<label class:mine={own === i}>
							<input type="radio" name="{uid}-b{row}" value={i} checked={answer?.slots?.[row] === i} disabled={teacher} onchange={() => set(put(q, answer, row, i))} />
							<span>{@render rich(o.html)}{#if own === i}<em class="jwb">Jawaban Anda</em>{/if}</span>
						</label>
					{/each}
				</div>
			</fieldset>
		{/each}
	</div>
{/snippet}

{#snippet options()}
	{#if tray}
		<section class="tray" aria-label="Pilihan">
			<h2>
				<span aria-live="polite">
					{#if teacher}Pilihan yang tersedia
					{:else if active >= 0}Pilih untuk: <b>{targetName(active)}</b>
					{:else if held >= 0}Sekarang tekan kotaknya
					{:else if allFilled}Semua terisi. Tekan kotak untuk mengubahnya.
					{:else}{q.type === 'match' ? 'Pilihan pasangan' : withPictures ? 'Pilihan gambar' : q.type === 'words' ? 'Pilihan kata' : 'Pilihan'}{/if}
				</span>
				{#if tall && atAnswers}<button type="button" onclick={jump}><Glyph name="up" />Ke soal</button>
				{:else if withPictures}<button type="button" onclick={() => enlarge(optionPicture(q.options?.find(o => optionPicture(o)))!.file)}>Perbesar</button>{/if}
			</h2>
			<div class="ps n{q.options?.length}" class:rol={sliding} bind:this={pieces}>
				{#each shown as i (i)}
					{@const o = q.options![i]!}
					{@const pic = optionPicture(o)}
					{@const gone = !teacher && isUsed(q, answer, i)}
					<button type="button" class="piece" class:im={pic} class:gone class:pg={held === i} style:opacity={ghost?.option === i ? 0.25 : undefined}
						tabindex={teacher || gone ? -1 : undefined} aria-hidden={gone || undefined} aria-pressed={teacher ? undefined : held === i}
						aria-label={nameOf(o, i)} onpointerdown={e => grabOption(e, i)} onclick={() => pressOption(i)}>
						{#if pic}{@render image(pic, '')}{/if}
						{#if o.html}<span>{@render rich(o.html)}</span>{:else if spoken(o, i)}<span>{spoken(o, i)}</span>{/if}
					</button>
				{/each}
			</div>
		</section>
	{/if}
{/snippet}

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
<div class="sheet {arrangement}" class:tinggi={tall && !tray} bind:this={root} onclick={pressText}>
	{#if number}<span class="no num">{number}</span>{/if}
	<div class="left" {...(desktop && /\bsplit\b(?! wide)/.test(arrangement) ? { tabindex: 0, role: 'region', 'aria-label': 'Bacaan soal' } : {})}>
		{#if passage}{@render reading(passage, passage.title || 'Bacaan', 'bacaan', !passage.folded)}{/if}
		<div class="ask">
			<div class="q" class:long={isLong(q)} dir="auto">{@render rich(q.html)}</div>
			{#if q.opinion && !teacher}<p class="how pendapat">Pertanyaan ini tidak dinilai. Jawablah sesuai pendapat Anda.</p>{/if}
			{#each other as m (m.file)}{@render sound(m)}{/each}
			{#each figures as m (m.file)}{@render figure(m, 'Gambar soal')}{/each}
		</div>
		{#if !teacher && landscape}{@render options()}{/if}
	</div>
	<div class="ans">
		{#if takesSeveral(q)}
			<div class="banyakan">
				<p><Glyph name="checks" />{howTo(q)}</p>
				{#if !teacher}<span class="num" aria-live="polite">{pickedText(q, answer)}</span>{/if}
			</div>
		{:else if !teacher && howTo(q)}<p class="how">{howTo(q)}</p>{/if}
		{#if tray && q.options?.some(o => recordings(o).length)}
			<div class="dengar">
				{#each q.options as o, i (i)}{#if recordings(o).length}<div>{#if nameOf(o, i) !== recordings(o)[0]!.title?.trim()}<b>{nameOf(o, i)}</b>{/if}{#each recordings(o) as m (m.file)}{@render sound(m)}{/each}</div>{/if}{/each}
			</div>
		{/if}
		{#if isChoice(q)}
			{@render choices()}
		{:else if q.type === 'text' || q.type === 'number'}
			{#if teacher}{@render accepted(q.type === 'number' ? (solution?.rule ? [solution.rule] : undefined) : solution?.accepted?.[0])}
			{:else}
				<input class="field" class:num={q.type === 'number'} aria-label={q.type === 'number' ? 'Jawaban angka' : 'Jawaban'} placeholder={q.type === 'number' ? 'Tulis angka' : 'Tulis jawaban'}
					inputmode={q.type === 'number' ? 'decimal' : undefined} autocomplete="off" autocapitalize="off" autocorrect="off" spellcheck="false" enterkeyhint="done" maxlength="2000"
					value={answer?.text ?? ''} oninput={type} onkeydown={e => { if (e.key === 'Enter') e.currentTarget.blur(); }} />
				{#if q.type === 'number' && answer?.text?.trim() && !isNumber(answer.text)}<p class="how angka">Tulis angka saja, misalnya 12,5.</p>{/if}
				{#if q.unit}
					<label class="satuan"><span>Satuan</span>
						<input class="field" placeholder="Tulis satuan" autocomplete="off" autocapitalize="off" autocorrect="off" spellcheck="false" enterkeyhint="done" maxlength="100"
							value={answer?.unit ?? ''} oninput={e => set({ ...answer, unit: typed(e) })} onkeydown={e => { if (e.key === 'Enter') e.currentTarget.blur(); }} />
					</label>
				{/if}
			{/if}
		{:else if q.type === 'essay'}
			{#if teacher && mine}<div class="tulisan">{mine.text ?? ''}</div>
			{:else if teacher}{@render accepted(undefined, 'Dibaca dan dinilai oleh guru')}
			{:else}
				<textarea class="field" aria-label="Jawaban esai" placeholder="Tulis jawaban" maxlength="20000" value={answer?.text ?? ''} oninput={type}></textarea>
				<p class="count num">{wordCount(answer?.text, q)}</p>
			{/if}
		{:else if q.type === 'order'}
			<ol class="seq" bind:this={list}>
				{#each order as option, i (option)}
					{@const o = q.options![option]!}
					{@const pic = optionPicture(o)}
					<li class="row" data-row={option} class:drag={row?.from === i} class:geser={row && row.from !== i} style:transform={shift(i)}>
						{#if !teacher}<span class="grab" aria-hidden="true" onpointerdown={e => grabRow(e, i)}><Glyph name="grip" /></span>{/if}
						<span class="nn num">{teacher && !solution?.order ? '' : rowNumber(i)}</span>
						{#if pic}{@render thumb(pic, plain(o.html) || 'gambar')}{/if}
						<span class="tx">{@render rich(o.html)}{@render sounds(o)}</span>
						{#if !teacher}
							<span class="mv">
								<button type="button" class="sq" aria-label="Naikkan" disabled={i === 0} onclick={() => nudge(i, -1)}><Glyph name="up" /></button>
								<button type="button" class="sq" aria-label="Turunkan" disabled={i === order.length - 1} onclick={() => nudge(i, 1)}><Glyph name="down" /></button>
							</span>
						{/if}
					</li>
				{/each}
			</ol>
			{#if !teacher && !answer?.order?.length}
				<button type="button" class="btn sesuai" onclick={() => set({ order })}><Glyph name="check" />Urutannya sudah sesuai</button>
			{/if}
		{:else if q.type === 'table'}{@render statements()}
		{:else if q.type === 'match'}
			<div class="pairs">
				{#each q.targets ?? [] as t, i (i)}
					{@const pic = optionPicture(t)}
					<div class="pair" class:besar={withPictures}>
						<div class="kiri">{#if pic}{@render thumb(pic, plain(t.html) || 'gambar ' + (i + 1))}{/if}{#if t.html}<span>{@render rich(t.html)}</span>{/if}{@render sounds(t)}</div>
						{@render slot(i)}
					</div>
				{/each}
			</div>
		{:else if q.type === 'place' && canvas}
			<div class="kanvas"><div class="gbr"><div class="fig hs peta"><span class="hsw">
				{@render image(canvas, 'Gambar soal')}
				{#each q.targets ?? [] as t, i (i)}
					<!-- Names would cover the picture, so it carries numbers and the boxes stand next to it. -->
					{#if t.area}
						<button type="button" class="nomor" data-slot={i} disabled={teacher} class:over={over === i} class:on={contents(q, answer, i).length} class:act={active === i} style:left="{(t.area[0] + t.area[2] / 2) * 100}%" style:top="{(t.area[1] + t.area[3] / 2) * 100}%"
							aria-label="Isi {targetName(i)}" onclick={e => pressSlot(i, e.currentTarget)}>{i + 1}</button>
					{/if}
				{/each}
			</span></div>
			<div class="tools"><button type="button" class="btn" onclick={() => enlarge(canvas.file)}><Glyph name="big" />Perbesar</button></div></div>
				{#if q.targets?.some(t => t.area)}
					<div class="pairs">
						{#each q.targets ?? [] as t, i (i)}{#if t.area}<div class="pair bernomor"><span class="nomor">{i + 1}</span><div>{#if t.html}<span class="nama">{@render rich(t.html)}</span>{/if}{@render bin(i)}</div></div>{/if}{/each}
					</div>
				{/if}
			</div>
			{#if q.targets?.some(t => !t.area)}{@render bins()}{/if}
		{:else if q.type === 'place'}
			{@render bins()}
		{:else if q.type === 'hotspot' && canvas}
			<div class="kanvas"><div class="gbr"><div class="fig hs">
				<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
				<span class="hsw" onclick={press}>
					{@render image(canvas, 'Gambar soal')}
					{#if teacher && solution?.areas}
						<svg class="areas" viewBox="0 0 100 100" preserveAspectRatio="none" aria-hidden="true">
							{#each solution.areas.filter(a => a.correct) as a, i (i)}
								{#each ['luar', 'dalam'] as cls (cls)}
									{#if outline(a)}<polygon class={cls} points={outline(a)} />
									{:else if a.shape === 'oval'}<ellipse class={cls} cx={(a.box[0] + a.box[2] / 2) * 100} cy={(a.box[1] + a.box[3] / 2) * 100} rx={a.box[2] * 50} ry={a.box[3] * 50} />
									{:else}<rect class={cls} x={a.box[0] * 100} y={a.box[1] * 100} width={a.box[2] * 100} height={a.box[3] * 100} />{/if}
								{/each}
							{/each}
						</svg>
					{/if}
					{#if !teacher || mine}{#each (mine ?? answer)?.points ?? [] as p, i (i)}<i class="pin" style:left="{p[0] * 100}%" style:top="{p[1] * 100}%"></i>{/each}{/if}
				</span>
			</div>
			<div class="tools">
				<button type="button" class="btn" onclick={() => enlarge(canvas.file)}><Glyph name="big" />Perbesar</button>
				{#if !teacher}<button type="button" class="btn" disabled={!answer?.points?.length} onclick={() => set({ points: [] })}>Hapus tanda</button>{/if}
			</div></div></div>
		{:else}
			{@render paragraphs()}
		{/if}
		{#if teacher || !landscape}{@render options()}{/if}
		{#if explanation}{@render reading(explanation, 'Pembahasan', 'pembahasan', true)}{/if}
		{@render info?.()}
	</div>
</div>
{#if tall && !(tray && atAnswers)}
	<div class="loncat">
		<button type="button" onclick={jump}><Glyph name={atAnswers ? 'up' : 'down'} />{atAnswers ? 'Kembali ke soal' : 'Lihat jawaban'}</button>
	</div>
{/if}

{#snippet reading(text: Passage, title: string, what: string, open: boolean)}
	<details class="bacaan teks" {open}>
		<summary><Glyph name="down" />{title}</summary>
		<div class="isi" dir="auto">
			{@render rich(text.html)}
			{#each pictures(text.media) as m (m.file)}{@render figure(m, 'Gambar ' + what)}{/each}
			{#each (text.media ?? []).filter(m => m.kind !== 'image') as m (m.file)}{@render sound(m, what)}{/each}
		</div>
	</details>
{/snippet}

{#snippet bins()}
	<div class="bins n{q.targets?.length}">
		{#each q.targets ?? [] as t, i (i)}
			{@const pic = optionPicture(t)}
			{#if !t.area || !canvas}
				<div class="bin">{@render sounds(t)}{#if pic}{@render thumb(pic, plain(t.html) || 'gambar ' + (i + 1))}{/if}{#if t.html}<span>{@render rich(t.html)}</span>{:else if !pic}<span>Kotak {i + 1}</span>{/if}{@render bin(i)}</div>
			{/if}
		{/each}
	</div>
{/snippet}

{#if ghost}
	{@const o = q.options![ghost.option]!}
	{@const pic = optionPicture(o)}
	<div class="piece fly" class:im={pic} style:width="{ghost.width}px" style:transform="translate({ghost.left}px,{ghost.top}px)" aria-hidden="true">
		{#if pic}{@render image(pic, '')}{/if}
		{#if o.html}<span>{@render rich(o.html)}</span>{:else if spoken(o, ghost.option)}<span>{spoken(o, ghost.option)}</span>{/if}
	</div>
{/if}

{#if menu}
	{@const n = menu.slot}
	{@const current = contents(q, answer, n)[0]}
	{@const close = () => { menu = undefined; active = -1; }}
	<SheetDialog title="Pilih kata yang tepat" onclose={close} anchor={desktop ? menu.anchor : undefined}>
		<div class="ml" role="listbox" aria-label="Pilihan jawaban">
			{#each q.lists?.[n] ?? [] as text, i (i)}
				<button type="button" class="mi" role="option" aria-selected={current === i} data-first={i === 0 ? '' : undefined} onclick={() => { set(put(q, answer, n, i)); close(); }}>
					<span>{text}</span>{#if current === i}<Glyph name="check" />{/if}
				</button>
			{/each}
		</div>
		{#if current !== undefined}<button type="button" class="btn kos" onclick={() => { set(takeOut(q, answer, n, current)); close(); }}>Kosongkan kotak ini</button>{/if}
	</SheetDialog>
{/if}

{#if zoom}
	<ZoomView pictures={zoom.pictures} start={zoom.at} url={files.url} onclose={() => zoom = undefined}
		picks={answer?.picks} onpick={teacher ? undefined : i => set(pick(q, answer, i))}
		points={answer?.points} onmark={!teacher && q.type === 'hotspot' && zoom.pictures[zoom.at]?.file === canvas?.file ? (p, w, h) => set(mark(q, answer, p, w, h)) : undefined} />
{/if}
