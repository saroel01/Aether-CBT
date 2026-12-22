<script module lang="ts">
	export interface SelectOption<V extends string | number = string | number> {
		value: V;
		label: string;
		disabled?: boolean;
	}

	export type SelectSize = 'sm' | 'md';
</script>

<script lang="ts" generics="T extends string | number">
	import { tick } from 'svelte';
	import Icon from './Icon.svelte';

	interface Props {
		options: ReadonlyArray<SelectOption<T>>;
		value?: T;
		label?: string;
		ariaLabel?: string;
		placeholder?: string;
		error?: string;
		hint?: string;
		disabled?: boolean;
		required?: boolean;
		size?: SelectSize;
		id?: string;
		class?: string;
		onchange?: (value: T) => void;
	}

	let {
		options,
		value = $bindable(),
		label = '',
		ariaLabel = '',
		placeholder = 'Pilih opsi',
		error = '',
		hint = '',
		disabled = false,
		required = false,
		size = 'md',
		id,
		class: className = '',
		onchange
	}: Props = $props();

	const uid = Math.random().toString(36).slice(2, 9);
	const triggerId = $derived(id ?? `select-${uid}`);
	const listboxId = `listbox-${uid}`;

	let open = $state(false);
	let highlightedIndex = $state(-1);
	let triggerEl = $state<HTMLButtonElement | null>(null);
	let menuEl = $state<HTMLDivElement | null>(null);
	let menuStyle = $state('');
	let opensUp = $state(false);

	const selectedOption = $derived(options.find((opt) => opt.value === value) ?? null);

	/** Moves the floating listbox into document.body so tables/modals never clip it. */
	function portal(node: HTMLElement) {
		document.body.appendChild(node);
		return {
			destroy() {
				if (node.parentNode) {
					node.parentNode.removeChild(node);
				}
			}
		};
	}

	function updatePosition(): void {
		if (!triggerEl) return;
		const rect = triggerEl.getBoundingClientRect();
		const viewportH = window.innerHeight;
		const viewportW = window.innerWidth;
		const estimatedHeight = Math.min(options.length * 44 + 16, 268);
		const spaceBelow = viewportH - rect.bottom - 12;
		const spaceAbove = rect.top - 12;

		const shouldFlipUp = spaceBelow < estimatedHeight && spaceAbove > spaceBelow;
		opensUp = shouldFlipUp;

		const maxH = Math.max(120, Math.min(264, shouldFlipUp ? spaceAbove - 6 : spaceBelow - 6));
		const minWidth = Math.max(rect.width, size === 'sm' ? 148 : rect.width);
		const clampedLeft = Math.max(8, Math.min(rect.left, viewportW - minWidth - 8));

		if (shouldFlipUp) {
			const bottomOffset = viewportH - rect.top + 6;
			menuStyle = `left:${clampedLeft}px;bottom:${bottomOffset}px;min-width:${minWidth}px;max-width:${viewportW - 16}px;max-height:${maxH}px;`;
		} else {
			const topOffset = rect.bottom + 6;
			menuStyle = `left:${clampedLeft}px;top:${topOffset}px;min-width:${minWidth}px;max-width:${viewportW - 16}px;max-height:${maxH}px;`;
		}
	}

	function findFirstEnabled(): number {
		return options.findIndex((o) => !o.disabled);
	}

	function findLastEnabled(): number {
		for (let i = options.length - 1; i >= 0; i--) {
			if (!options[i]?.disabled) return i;
		}
		return -1;
	}

	function moveHighlight(step: 1 | -1): void {
		if (options.length === 0) return;
		let idx = highlightedIndex;
		for (let tries = 0; tries < options.length; tries++) {
			idx = (idx + step + options.length) % options.length;
			if (!options[idx]?.disabled) {
				highlightedIndex = idx;
				scrollOptionIntoView(idx);
				return;
			}
		}
	}

	function scrollOptionIntoView(index: number): void {
		if (!menuEl) return;
		const item = menuEl.querySelector<HTMLElement>(`[data-option-index="${index}"]`);
		item?.scrollIntoView({ block: 'nearest' });
	}

	async function openMenu(): Promise<void> {
		if (disabled || options.length === 0) return;
		const currentIdx = options.findIndex((o) => o.value === value && !o.disabled);
		highlightedIndex = currentIdx >= 0 ? currentIdx : findFirstEnabled();
		updatePosition();
		open = true;
		await tick();
		updatePosition();
		if (highlightedIndex >= 0) {
			scrollOptionIntoView(highlightedIndex);
		}
	}

	function closeMenu(restoreFocus = false): void {
		open = false;
		if (restoreFocus) {
			triggerEl?.focus();
		}
	}

	function toggleMenu(): void {
		if (open) {
			closeMenu(false);
		} else {
			void openMenu();
		}
	}

	function commitOption(opt: SelectOption<T>): void {
		if (opt.disabled) return;
		const changed = value !== opt.value;
		value = opt.value;
		closeMenu(true);
		if (changed) {
			onchange?.(opt.value);
		}
	}

	function handleTriggerKeydown(e: KeyboardEvent): void {
		if (disabled) return;
		if (e.key === 'ArrowDown') {
			e.preventDefault();
			if (!open) {
				void openMenu();
			} else {
				moveHighlight(1);
			}
		} else if (e.key === 'ArrowUp') {
			e.preventDefault();
			if (!open) {
				void openMenu();
			} else {
				moveHighlight(-1);
			}
		} else if (e.key === 'Home' && open) {
			e.preventDefault();
			highlightedIndex = findFirstEnabled();
			scrollOptionIntoView(highlightedIndex);
		} else if (e.key === 'End' && open) {
			e.preventDefault();
			highlightedIndex = findLastEnabled();
			scrollOptionIntoView(highlightedIndex);
		} else if (e.key === 'Enter' || e.key === ' ') {
			e.preventDefault();
			if (!open) {
				void openMenu();
			} else {
				const opt = options[highlightedIndex];
				if (opt && !opt.disabled) {
					commitOption(opt);
				}
			}
		} else if (e.key === 'Tab' && open) {
			closeMenu(false);
		}
	}

	$effect(() => {
		if (!open) return;

		const onPointerDown = (e: PointerEvent) => {
			const target = e.target as Node | null;
			if (!target) return;
			if (triggerEl?.contains(target) || menuEl?.contains(target)) return;
			closeMenu(false);
		};

		const onKeydownCapture = (e: KeyboardEvent) => {
			if (e.key === 'Escape') {
				e.preventDefault();
				e.stopImmediatePropagation();
				closeMenu(true);
			}
		};

		const onViewportChange = (e: Event) => {
			if (menuEl && e.target instanceof Node && menuEl.contains(e.target)) {
				return;
			}
			updatePosition();
		};

		window.addEventListener('pointerdown', onPointerDown, true);
		window.addEventListener('keydown', onKeydownCapture, true);
		window.addEventListener('resize', onViewportChange, { passive: true });
		window.addEventListener('scroll', onViewportChange, { passive: true, capture: true });

		return () => {
			window.removeEventListener('pointerdown', onPointerDown, true);
			window.removeEventListener('keydown', onKeydownCapture, true);
			window.removeEventListener('resize', onViewportChange);
			window.removeEventListener('scroll', onViewportChange, true);
		};
	});
</script>

<div class="flex flex-col gap-[var(--field-label-gap,0.375rem)] {className}">
	{#if label}
		<label for={triggerId} class="t-sm font-medium text-[var(--text-secondary)]">
			{label}
			{#if required}
				<span class="text-[var(--status-danger)]" aria-hidden="true">*</span>
			{/if}
		</label>
	{/if}

	<button
		bind:this={triggerEl}
		id={triggerId}
		type="button"
		role="combobox"
		aria-expanded={open}
		aria-haspopup="listbox"
		aria-controls={listboxId}
		aria-label={ariaLabel || label || placeholder}
		aria-invalid={error ? 'true' : undefined}
		{disabled}
		onclick={toggleMenu}
		onkeydown={handleTriggerKeydown}
		class="ui-transition inline-flex w-full items-center justify-between gap-2 border bg-[var(--bg-surface)] text-left disabled:cursor-not-allowed disabled:opacity-60 {size === 'sm'
			? 'h-10 pointer-coarse:min-h-11 rounded-lg px-3 t-sm'
			: 'h-11 rounded-lg px-3.5 t-body'} {error
			? 'border-[var(--status-danger)]'
			: open
				? 'border-[var(--accent)] ring-2 ring-[var(--accent)]/15'
				: 'border-[var(--border-control)] hover:border-[var(--text-secondary)]'}"
	>
		<span
			class="truncate {selectedOption
				? 'text-[var(--text-primary)]'
				: 'text-[var(--text-muted)]'}"
		>
			{selectedOption ? selectedOption.label : placeholder}
		</span>
		<Icon
			name="chevron-down"
			size={size === 'sm' ? 15 : 16}
			class="ui-transition shrink-0 text-[var(--text-muted)] {open ? 'rotate-180 text-[var(--accent)]' : ''}"
		/>
	</button>

	{#if error}
		<p class="t-sm text-[var(--status-danger)]">{error}</p>
	{:else if hint}
		<p class="t-sm text-[var(--text-muted)]">{hint}</p>
	{/if}
</div>

{#if open}
	<div
		use:portal
		bind:this={menuEl}
		id={listboxId}
		role="listbox"
		aria-label={ariaLabel || label || placeholder}
		style={menuStyle}
		class="fixed z-[70] overflow-y-auto transition-[opacity,scale] duration-150 ease-[var(--ease-out)] starting:scale-[0.97] starting:opacity-0 rounded-xl border border-[var(--border-default)] bg-[var(--bg-surface)] p-1.5 shadow-[var(--shadow-elevated)] {opensUp
			? 'origin-bottom'
			: 'origin-top'}"
	>
		{#each options as opt, index (String(opt.value))}
			{@const isSelected = opt.value === value}
			{@const isHighlighted = index === highlightedIndex}
			<button
				type="button"
				role="option"
				aria-selected={isSelected}
				disabled={opt.disabled}
				data-option-index={index}
				onpointerenter={() => {
					if (!opt.disabled) highlightedIndex = index;
				}}
				onclick={() => commitOption(opt)}
				class="ui-transition flex w-full items-center justify-between gap-3 min-h-10 pointer-coarse:min-h-11 rounded-lg px-3 py-2 text-left disabled:cursor-not-allowed disabled:opacity-45 {size === 'sm'
					? 't-sm'
					: 't-body'} {isSelected
					? 'bg-[var(--accent-soft)] font-medium text-[var(--accent)]'
					: isHighlighted
						? 'bg-[var(--bg-subtle)] text-[var(--text-primary)]'
						: 'text-[var(--text-primary)] hover:bg-[var(--bg-subtle)]'}"
			>
				<span class="truncate">{opt.label}</span>
				{#if isSelected}
					<Icon name="check" size={15} class="shrink-0 text-[var(--accent)]" />
				{/if}
			</button>
		{/each}
	</div>
{/if}
