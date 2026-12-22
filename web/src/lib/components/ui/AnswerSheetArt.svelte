<script lang="ts">
	// A pencil-marked answer sheet: every row has one filled choice. Decoration only.
	const choices = ['A', 'B', 'C', 'D', 'E'] as const;
	const rows = 20;
	const marks = [1, 3, 0, 2, 4, 1, 2, 0, 3, 1, 4, 2, 0, 3, 2, 1, 4, 0, 2, 3, 1, 0, 4, 2, 3, 1, 0, 2, 4, 3, 1, 3, 0, 4, 2, 2, 1, 3, 0, 4];
	const cell = 44;
	const at = (row: number, column: number) => ({
		x: column * 320 + 74,
		y: row * cell + 34
	});
</script>

<svg class="art" viewBox="0 0 620 {rows * cell + 24}" aria-hidden="true">
	{#each marks as mark, index (index)}
		{@const origin = at(index % rows, Math.floor(index / rows))}
		<text x={origin.x - 40} y={origin.y + 5} class="number">{index + 1}</text>
		{#each choices as choice, position (choice)}
			<circle cx={origin.x + position * cell} cy={origin.y} r="15" class:filled={position === mark} style="--delay:{(index % rows) * 45}ms" />
			{#if position !== mark}<text x={origin.x + position * cell} y={origin.y + 4.5} class="choice">{choice}</text>{/if}
		{/each}
	{/each}
</svg>

<style>
	.art { display: block; width: 100%; }
	circle { fill: none; stroke: rgb(169 190 238 / 30%); stroke-width: 1.25; }
	.filled { fill: #9DB8F5; stroke: #9DB8F5; animation: mark 420ms var(--ease-out) var(--delay) backwards; }
	text { font: 500 12px var(--font-sans); fill: rgb(190 206 243 / 45%); text-anchor: middle; }
	.number { font-weight: 600; fill: rgb(190 206 243 / 60%); }
	@keyframes mark { from { fill-opacity: 0; stroke-opacity: .3; } }
	@media (prefers-reduced-motion: reduce) { .filled { animation: none; } }
</style>
