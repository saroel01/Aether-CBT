<script lang="ts">
	interface Props {
		size?: 'sm' | 'md';
		/** On a night-blue surface, in both themes. */
		onNight?: boolean;
	}

	let { size = 'md', onNight = false }: Props = $props();
</script>

<span class="inline-flex items-center gap-2.5 select-none">
	<span
		class="inline-flex shrink-0 items-center justify-center rounded-[0.6rem] {onNight ? 'bg-white text-[#1C3266]' : 'bg-[var(--accent)] text-[var(--accent-fg)]'} {size === 'sm'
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
		class="font-semibold tracking-[-0.015em] whitespace-nowrap {onNight ? 'text-white' : 'text-[var(--text-primary)]'} {size === 'sm'
			? 't-body'
			: 'text-[17px]'}"
	>
		Aether CBT
	</span>
</span>
