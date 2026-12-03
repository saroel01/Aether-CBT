<script lang="ts">
	interface Props {
		checked: boolean;
		label: string;
		description?: string;
		disabled?: boolean;
		onchange: (next: boolean) => void;
	}

	let { checked, label, description = '', disabled = false, onchange }: Props = $props();

	function toggle(): void {
		if (disabled) return;
		onchange(!checked);
	}
</script>

<div class="flex items-start justify-between gap-4">
	<div class="min-w-0">
		<div class="t-body font-medium text-[var(--text-primary)]">{label}</div>
		{#if description}
			<p class="mt-0.5 t-sm text-[var(--text-muted)]">{description}</p>
		{/if}
	</div>
	<button
		type="button"
		role="switch"
		aria-checked={checked}
		aria-label={label}
		{disabled}
		onclick={toggle}
		class="ui-transition relative mt-0.5 inline-flex h-6 w-11 shrink-0 items-center rounded-full border border-transparent disabled:opacity-50 {checked
			? 'bg-[var(--accent)]'
			: 'bg-[var(--border-strong)]'}"
	>
		<span
			class="ui-transition inline-block h-4 w-4 rounded-full bg-white shadow-sm {checked
				? 'translate-x-6'
				: 'translate-x-1'}"
		></span>
	</button>
</div>
