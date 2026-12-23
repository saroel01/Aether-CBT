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

	const dots: Record<StatusTone, string> = {
		neutral: 'bg-[var(--border-control)]',
		accent: 'bg-[var(--accent-vivid)]',
		success: 'bg-[var(--status-success-vivid)]',
		warning: 'bg-[var(--status-warning-vivid)]',
		danger: 'bg-[var(--status-danger)]'
	};

	const styles: Record<StatusTone, string> = {
		neutral: 'bg-[var(--bg-subtle)] text-[var(--text-secondary)]',
		accent: 'bg-[var(--accent-soft)] text-[var(--accent)]',
		success: 'bg-[var(--status-success-soft)] text-[var(--status-success)]',
		warning: 'bg-[var(--status-warning-soft)] text-[var(--status-warning)]',
		danger: 'bg-[var(--status-danger-soft)] text-[var(--status-danger)]'
	};
</script>

<!-- For the state of a thing (exam, student), always in words. -->
<span
	{title}
	class="t-dense inline-flex items-center gap-1.5 rounded-full px-2.5 py-0.5 font-medium whitespace-nowrap {styles[tone]}"
>
	<span class="size-1.5 shrink-0 rounded-full {dots[tone]}" aria-hidden="true"></span>
	{@render children()}
</span>
