<script lang="ts">
	interface Props {
		size?: 'sm' | 'md';
	}

	let { size = 'md' }: Props = $props();
</script>

<span class="inline-flex items-center gap-2.5 select-none">
	<span
		class="inline-flex shrink-0 items-center justify-center rounded-lg bg-[var(--accent)] text-[var(--accent-fg)] shadow-sm {size === 'sm'
			? 'h-7 w-7'
			: 'h-8 w-8'}"
		aria-hidden="true"
	>
		<svg
			width={size === 'sm' ? 15 : 17}
			height={size === 'sm' ? 15 : 17}
			viewBox="0 0 24 24"
			fill="none"
			stroke="currentColor"
			stroke-width="2.2"
			stroke-linecap="round"
			stroke-linejoin="round"
		>
			<path d="M12 3L4 20h4.2l1.6-3.8h4.4L15.8 20H20L12 3z" />
			<path d="M10.9 12.6h2.2" />
		</svg>
	</span>
	<span
		class="font-display font-extrabold tracking-[-0.03em] text-[var(--text-primary)] {size === 'sm'
			? 'text-[17px]'
			: 'text-[19px]'}"
	>
		Aether CBT
	</span>
</span>
