<script lang="ts">
	interface Props {
		label?: string;
	}

	let { label = 'Memuat data...' }: Props = $props();
</script>

<div class="flex items-center justify-center gap-2.5 py-12 text-[var(--text-muted)]" role="status">
	<svg class="h-5 w-5 animate-spin text-[var(--accent)]" viewBox="0 0 24 24" fill="none" aria-hidden="true">
		<circle class="opacity-20" cx="12" cy="12" r="10" stroke="currentColor" stroke-width="3" />
		<path class="opacity-90" fill="currentColor" d="M4 12a8 8 0 0 1 8-8v3a5 5 0 0 0-5 5H4z" />
	</svg>
	<span class="t-sm">{label}</span>
</div>
