<script lang="ts">
	interface Props {
		checked?: boolean;
		label: string;
		description?: string;
		disabled?: boolean;
		onchange?: (checked: boolean) => void;
	}

	let {
		checked = $bindable(false),
		label,
		description = '',
		disabled = false,
		onchange
	}: Props = $props();

	function toggle(): void {
		if (disabled) return;
		checked = !checked;
		onchange?.(checked);
	}
</script>

<div class="flex items-start justify-between gap-4">
	<div class="flex flex-col gap-0.5">
		<span class="t-body font-medium text-[var(--text-primary)]">{label}</span>
		{#if description}
			<span class="t-sm text-[var(--text-muted)]">{description}</span>
		{/if}
	</div>
	<button
		type="button"
		role="switch"
		aria-checked={checked}
		aria-label={label}
		{disabled}
		onclick={toggle}
		class="ui-transition relative inline-flex pointer-coarse:after:absolute pointer-coarse:after:-inset-2.5 h-6 w-11 shrink-0 items-center rounded-full border border-transparent disabled:opacity-50 {checked
			? 'bg-[var(--accent)]'
			: 'bg-[var(--border-control)]'}"
	>
		<span
			class="ui-transition inline-block h-4 w-4 rounded-full bg-white shadow-sm {checked
				? 'translate-x-5'
				: 'translate-x-1'}"
		></span>
	</button>
</div>
