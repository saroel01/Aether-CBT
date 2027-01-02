<script module lang="ts">
	export interface ZoomPicture {
		file: number;
		title: string;
		/** Given when the picture may be cropped or turned. */
		media?: Media;
		/** Set for the picture of an option that can be chosen here. */
		option?: number;
	}
</script>

<script lang="ts">
	import { onMount, untrack } from 'svelte';
	import { cropped, letter, type Media } from '#lib/exam/sheet.js';
	import Glyph from './Glyph.svelte';

	interface Props {
		pictures: ZoomPicture[];
		start: number;
		url: (file: number) => string;
		onclose: () => void;
		picks?: number[];
		onpick?: (option: number) => void;
		points?: [number, number][];
		/** Given for a hotspot question: pressing the picture marks a point. */
		onmark?: (point: [number, number], width: number, height: number) => void;
	}
	const { pictures, start, url, onclose, picks = [], onpick, points = [], onmark }: Props = $props();

	let at = $state(untrack(() => start));
	const picture = $derived(pictures[at]!);
	const chosen = $derived(picture.option !== undefined && picks.includes(picture.option));
	const cut = $derived(picture.media && cropped(picture.media));
	let box = $state<HTMLDivElement>();
	let stage = $state<HTMLDivElement>();
	let natural = $state({ w: 0, h: 0 });
	let base = $state(1);
	let scale = $state(1);
	let x = $state(0);
	let y = $state(0);
	const width = $derived(natural.w * base * scale);
	const height = $derived(natural.h * base * scale);
	const MAX = 6;

	function settle(): void {
		if (!stage) return;
		const { clientWidth: w, clientHeight: h } = stage;
		x = width <= w ? (w - width) / 2 : Math.min(0, Math.max(w - width, x));
		y = height <= h ? (h - height) / 2 : Math.min(0, Math.max(h - height, y));
	}
	function fit(img: { naturalWidth: number; naturalHeight: number }): void {
		if (!stage || !img.naturalWidth) return;
		natural = { w: img.naturalWidth, h: img.naturalHeight };
		scale = 1;
		base = Math.min(stage.clientWidth / natural.w, stage.clientHeight / natural.h, natural.w < 300 ? 2.5 : 4);
		// A table of a question opens as large as it is, also when it is wider than the phone.
		if (picture.option === undefined && !onmark) scale = Math.min(MAX, Math.max(1, Math.min(1 / base, stage.clientHeight / (natural.h * base))));
		x = 0;
		y = 0;
		settle();
	}
	const size = (): { naturalWidth: number; naturalHeight: number } | null | undefined =>
		cut ? { naturalWidth: cut.width, naturalHeight: cut.height } : stage?.querySelector('img');
	$effect(() => { if (cut) { const now = size()!; untrack(() => fit(now)); } });
	function zoomTo(next: number, cx: number, cy: number): void {
		const to = Math.min(MAX, Math.max(1, next));
		x = cx - ((cx - x) * to) / scale;
		y = cy - ((cy - y) * to) / scale;
		scale = to;
		settle();
	}
	const step = (factor: number): void => { if (stage) zoomTo(scale * factor, stage.clientWidth / 2, stage.clientHeight / 2); };

	// One finger moves, two fingers zoom, a double tap switches between whole and close.
	const fingers = new Map<number, [number, number]>();
	let moved = 0;
	let startGap = 1;
	let startScale = 1;
	let lastTap = 0;
	const local = (e: PointerEvent | WheelEvent): [number, number] => {
		const r = stage!.getBoundingClientRect();
		return [e.clientX - r.left, e.clientY - r.top];
	};
	const gap = (): number => {
		const [a, b] = [...fingers.values()];
		return a && b ? Math.max(1, Math.hypot(a[0] - b[0], a[1] - b[1])) : 1;
	};
	function down(e: PointerEvent): void {
		stage?.setPointerCapture(e.pointerId);
		fingers.set(e.pointerId, local(e));
		if (fingers.size === 1) moved = 0;
		if (fingers.size === 2) { startGap = gap(); startScale = scale; moved = 99; }
	}
	function move(e: PointerEvent): void {
		const old = fingers.get(e.pointerId);
		if (!old) return;
		const now = local(e);
		fingers.set(e.pointerId, now);
		if (fingers.size === 2) {
			const [a, b] = [...fingers.values()];
			zoomTo((startScale * gap()) / startGap, (a![0] + b![0]) / 2, (a![1] + b![1]) / 2);
			return;
		}
		moved += Math.hypot(now[0] - old[0], now[1] - old[1]);
		if (moved > 5) { x += now[0] - old[0]; y += now[1] - old[1]; settle(); }
	}
	function up(e: PointerEvent): void {
		if (!fingers.delete(e.pointerId) || moved > 5 || fingers.size) return;
		const [cx, cy] = local(e);
		if (onmark) return onmark([(cx - x) / width, (cy - y) / height], width, height);
		if (performance.now() - lastTap < 320) { zoomTo(scale > 1 ? 1 : 2.5, cx, cy); lastTap = 0; }
		else lastTap = performance.now();
	}
	function wheel(e: WheelEvent): void {
		e.preventDefault();
		const [cx, cy] = local(e);
		zoomTo(scale * Math.exp(-e.deltaY / 400), cx, cy);
	}
	function keys(e: KeyboardEvent): void {
		if (e.key === 'Escape') { e.preventDefault(); onclose(); }
		else if (e.key === 'ArrowRight' && at < pictures.length - 1) at += 1;
		else if (e.key === 'ArrowLeft' && at > 0) at -= 1;
		else if (e.key === 'Tab' && box) {
			const list = [...box.querySelectorAll<HTMLElement>('button:not(:disabled)')];
			const i = list.indexOf(document.activeElement as HTMLElement);
			if (i < 0 || (e.shiftKey ? i === 0 : i === list.length - 1)) { e.preventDefault(); (e.shiftKey ? list.at(-1) : list[0])?.focus(); }
		} else return;
		e.stopPropagation();
	}
	onMount(() => {
		const before = document.activeElement;
		box?.focus();
		// The browser would scroll or zoom the page itself when the listener is passive.
		stage?.addEventListener('wheel', wheel, { passive: false });
		const watch = new ResizeObserver(() => { const img = size(); if (img) fit(img); });
		if (stage) watch.observe(stage);
		return () => { watch.disconnect(); if (before instanceof HTMLElement) before.focus({ preventScroll: true }); };
	});
</script>

<div class="lb" bind:this={box} role="dialog" aria-modal="true" aria-label={picture.title} tabindex="-1" onkeydown={keys}>
	<div class="lbt">
		<span>{picture.title}{onmark ? '. Tekan untuk memberi tanda' : ''}</span>
		<button type="button" class="btn ic" aria-label="Tutup" onclick={onclose}><Glyph name="x" /></button>
	</div>
	<!-- svelte-ignore a11y_no_static_element_interactions -->
	<div class="lbs" bind:this={stage} onpointerdown={down} onpointermove={move} onpointerup={up} onpointercancel={e => fingers.delete(e.pointerId)}>
		<div class="lbw" style:width="{width}px" style:height="{height}px" style:transform="translate({x}px,{y}px)">
			{#if cut}<svg viewBox="0 0 {cut.width} {cut.height}" role="img" aria-label={picture.title}><g transform={cut.move}><image href={url(picture.file)} x={cut.x} y={cut.y} width={picture.media!.width} height={picture.media!.height} /></g></svg>
			{:else}{#key picture.file}<img src={url(picture.file)} alt={picture.title} draggable="false" onload={e => fit(e.currentTarget as HTMLImageElement)} />{/key}{/if}
			{#if onmark}{#each points as p, i (i)}<i class="pin" style:left="{p[0] * 100}%" style:top="{p[1] * 100}%"></i>{/each}{/if}
		</div>
	</div>
	<div class="lbb">
		{#if pictures.length > 1}<button type="button" class="btn ic" aria-label="Gambar sebelumnya" disabled={at === 0} onclick={() => at -= 1}><Glyph name="left" /></button>{/if}
		<button type="button" class="btn ic" aria-label="Perkecil" disabled={scale <= 1} onclick={() => step(1 / 1.5)}><Glyph name="minus" /></button>
		<button type="button" class="btn ic" aria-label="Perbesar" disabled={scale >= MAX} onclick={() => step(1.5)}><Glyph name="plus" /></button>
		{#if onpick && picture.option !== undefined}
			<button type="button" class="btn {chosen ? "" : "w"}" onclick={() => onpick(picture.option!)}>
				{#if chosen}<Glyph name="check" />Dipilih{:else}Pilih {letter(picture.option)}{/if}
			</button>
		{/if}
		{#if pictures.length > 1}<button type="button" class="btn ic" aria-label="Gambar berikutnya" disabled={at === pictures.length - 1} onclick={() => at += 1}><Glyph name="right" /></button>{/if}
	</div>
</div>
