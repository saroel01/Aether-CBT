<script lang="ts">
	import { onMount, type Snippet } from 'svelte';
	import Glyph from './Glyph.svelte';

	interface Props {
		title: string;
		onclose: () => void;
		children: Snippet;
		/** On a desktop the dialog opens next to this element instead of in the middle. */
		anchor?: HTMLElement;
		width?: number;
	}
	const { title, onclose, children, anchor, width = 300 }: Props = $props();
	let panel = $state<HTMLDivElement>();
	let place = $state('');

	onMount(() => {
		const before = document.activeElement;
		if (anchor && panel) {
			const frame = panel.closest('.soal')!.getBoundingClientRect();
			const r = anchor.getBoundingClientRect();
			const w = Math.max(r.width, width);
			panel.style.width = w + 'px';
			const h = panel.offsetHeight;
			const above = r.bottom + 8 + h > frame.bottom - 12 && r.top - 8 - h > frame.top;
			const left = Math.min(Math.max(12, r.left - frame.left), frame.width - w - 12);
			const top = above ? r.top - frame.top - 8 - h : Math.min(r.bottom - frame.top + 8, frame.height - h - 12);
			place = `width:${w}px;left:${left}px;top:${Math.max(12, top)}px;transform-origin:50% ${above ? '100%' : '0'}`;
		}
		(panel?.querySelector<HTMLElement>('[aria-selected=true],[data-first]') ?? panel)?.focus({ preventScroll: true });
		return () => { if (before instanceof HTMLElement && before.isConnected) before.focus({ preventScroll: true }); };
	});

	function keys(e: KeyboardEvent): void {
		const step = /^Arrow(Up|Down|Left|Right)$/.test(e.key) ? (/Down|Right/.test(e.key) ? 1 : -1) : 0;
		if (e.key === 'Escape') { e.preventDefault(); onclose(); }
		else if (step && e.target instanceof HTMLElement && e.target.closest('[role=option]')) {
			e.preventDefault();
			const list = [...panel!.querySelectorAll<HTMLElement>('[role=option]')];
			list[(list.indexOf(e.target.closest<HTMLElement>('[role=option]')!) + step + list.length) % list.length]?.focus();
		} else if (e.key === 'Tab') {
			const list = [...panel!.querySelectorAll<HTMLElement>('button:not(:disabled),input')].filter(el => el.getClientRects().length);
			const i = list.indexOf(document.activeElement as HTMLElement);
			if (i < 0 || (e.shiftKey ? i === 0 : i === list.length - 1)) { e.preventDefault(); (e.shiftKey ? list.at(-1) : list[0])?.focus(); }
		}
		e.stopPropagation();
	}
</script>

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
<div class="veil masuk" class:pop={anchor} onclick={e => { if (e.target === e.currentTarget) onclose(); }}>
	<div class="dlg" bind:this={panel} role="dialog" aria-modal="true" aria-label={title} tabindex="-1" style={place} onkeydown={keys}>
		<div class="dh"><h2>{title}</h2><button type="button" class="btn ic" aria-label="Tutup" onclick={onclose}><Glyph name="x" /></button></div>
		{@render children()}
	</div>
</div>
