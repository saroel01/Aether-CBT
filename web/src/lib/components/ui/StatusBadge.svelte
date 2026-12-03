<script module lang="ts">
	export type StatusTone = 'neutral' | 'accent' | 'success' | 'warning' | 'danger';
</script>

<script lang="ts">
	import type { Snippet } from 'svelte';

	interface Props {
		tone?: StatusTone;
		title?: string;
		children: Snippet;
	}

	let { tone = 'neutral', title = '', children }: Props = $props();

	const styles: Record<StatusTone, string> = {
		neutral: 'bg-[var(--bg-subtle)] text-[var(--text-secondary)]',
		accent: 'bg-[var(--accent-soft)] text-[var(--accent)]',
		success: 'bg-[var(--status-success-soft)] text-[var(--status-success)]',
		warning: 'bg-[var(--status-warning-soft)] text-[var(--status-warning)]',
		danger: 'bg-[var(--status-danger-soft)] text-[var(--status-danger)]'
	};
</script>

<!-- Reserved strictly for genuine semantic status cells inside data tables -->
<span
	{title}
	class="t-dense inline-flex items-center rounded-md px-2 py-0.5 font-medium whitespace-nowrap {styles[tone]}"
>
	{@render children()}
</span>
