<script lang="ts">
	interface Props {
		subtitle?: string;
	}

	let { subtitle = 'Panel Proktor' }: Props = $props();
</script>

<div class="inline-flex items-center gap-2.5 select-none">
	<span
		class="inline-flex h-8 w-8 shrink-0 items-center justify-center rounded-lg bg-[var(--accent)] text-[var(--accent-fg)] shadow-sm"
		aria-hidden="true"
	>
		<svg
			width="17"
			height="17"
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
	<div class="flex flex-col leading-tight">
		<span class="font-display text-[17px] font-extrabold tracking-[-0.03em] text-[var(--text-primary)]">
			Aether CBT
		</span>
		{#if subtitle}
			<span class="t-sm text-[var(--text-muted)]">{subtitle}</span>
		{/if}
	</div>
</div>
