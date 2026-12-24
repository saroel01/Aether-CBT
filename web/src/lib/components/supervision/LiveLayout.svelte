<script lang="ts">
	import type { Snippet } from 'svelte';

	interface Props {
		main: Snippet;
		side: Snippet;
		sideLabel: string;
	}

	let { main, side, sideLabel }: Props = $props();
</script>

<div class="board">
	<div class="stack main-column">{@render main()}</div>
	<aside class="stack side-column" aria-label={sideLabel}>{@render side()}</aside>
</div>

<style>
	/* On phones: token, help, side cards, then students. On wide screens the side column stands beside the list. */
	.board { display: flex; flex-direction: column; gap: 1rem; margin-top: 1.25rem; }
	.stack { display: flex; flex-direction: column; gap: 1rem; min-width: 0; }
	.main-column, .side-column { display: contents; }
	.side-column > :global(*) { order: 3; }
	.side-column > :global(.token-card) { order: 1; }
	.main-column > :global(*) { order: 4; }
	.main-column > :global(.help) { order: 2; }
	@media (min-width: 64rem) {
		.board { display: grid; grid-template-columns: minmax(0, 1fr) 20rem; align-items: start; gap: 1.25rem; }
		.main-column { display: flex; }
		.side-column { display: flex; position: sticky; top: 1.25rem; }
	}
</style>
