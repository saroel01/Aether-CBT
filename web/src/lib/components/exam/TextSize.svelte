<script lang="ts">
	let { value = $bindable(1), class: cls = '' }: { value?: number; class?: string } = $props();
	const sizes = [{ v: 1, name: 'Biasa' }, { v: 1.15, name: 'Besar' }, { v: 1.3, name: 'Sangat besar' }];
</script>

<div class="fsz {cls}">
	<span>Ukuran tulisan</span>
	<div class="seg" role="group" aria-label="Ukuran tulisan">
		{#each sizes as s, i (s.v)}
			<button type="button" aria-pressed={value === s.v} aria-label={s.name} style:font-size="{14 + i * 3}px" onclick={() => value = s.v}>A</button>
		{/each}
	</div>
</div>
