<script lang="ts">
	import { onMount, type Snippet } from 'svelte';
	import './soal.css';

	interface Props {
		head: Snippet;
		strip?: Snippet;
		side: Snippet;
		foot: Snippet;
		children: Snippet;
		overlay?: Snippet;
		/** True when the numbers have their own column next to the question. */
		desktop?: boolean;
		scale?: number;
		mode?: string;
		label: string;
	}
	let { head, strip, side, foot, children, overlay, desktop = $bindable(false), scale = 1, mode = '', label }: Props = $props();
	let root = $state<HTMLDivElement>();

	onMount(() => {
		const measure = () => { if (root) desktop = root.clientWidth >= 900 && root.clientHeight > 500; };
		measure();
		const watch = new ResizeObserver(measure);
		if (root) watch.observe(root);
		return () => watch.disconnect();
	});
</script>

<div class="soal" bind:this={root} style:--fs={scale}>
	<div class="app {mode}">
		<header class="hd">{@render head()}</header>
		{@render strip?.()}
		<div class="bd">
			<aside class="side" aria-label="Daftar soal">{@render side()}</aside>
			<div class="col">
				<main aria-label={label}>{@render children()}</main>
				{#if desktop}<div class="ft"><div class="fi">{@render foot()}</div></div>{/if}
			</div>
		</div>
		{#if !desktop}<div class="ft"><div class="fi">{@render foot()}</div></div>{/if}
	</div>
	{@render overlay?.()}
</div>
