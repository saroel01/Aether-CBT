<script module lang="ts">
	import type { IconName } from './Icon.svelte';

	export interface RowAction {
		label: string;
		icon: IconName;
		danger?: boolean;
		href?: string;
		onselect?: () => void;
	}
</script>

<script lang="ts">
	import { tick } from 'svelte';
	import Icon from './Icon.svelte';

	interface Props {
		/** What the actions apply to, for example the student's name. */
		label: string;
		actions: ReadonlyArray<RowAction>;
	}

	let { label, actions }: Props = $props();

	const uid = $props.id();
	let open = $state(false);
	let trigger = $state<HTMLButtonElement>();
	let menu = $state<HTMLDivElement>();
	let position = $state('');

	const itemClass =
		'ui-transition t-sm flex min-h-10 w-full items-center gap-2.5 rounded-lg px-2.5 text-left font-medium hover:bg-[var(--bg-subtle)] focus-visible:bg-[var(--bg-subtle)] focus-visible:-outline-offset-2 pointer-coarse:min-h-11';

	/** Floats in document.body so a table can never clip it. */
	function portal(node: HTMLElement) {
		document.body.appendChild(node);
		return { destroy: () => node.remove() };
	}

	async function show(last = false): Promise<void> {
		if (!trigger) return;
		const rect = trigger.getBoundingClientRect();
		const right = Math.max(8, document.documentElement.clientWidth - rect.right);
		const up = rect.bottom + actions.length * 44 + 24 > window.innerHeight && rect.top > window.innerHeight / 2;
		position = `right:${right}px;` + (up
			? `bottom:${window.innerHeight - rect.top + 4}px;transform-origin:bottom right;`
			: `top:${rect.bottom + 4}px;transform-origin:top right;`);
		open = true;
		await tick();
		const list = entries();
		(last ? list.at(-1) : list[0])?.focus({ preventScroll: true });
	}

	function entries(): HTMLElement[] {
		return Array.from(menu?.querySelectorAll<HTMLElement>('[role=menuitem]') ?? []);
	}

	function close(restoreFocus = true): void {
		open = false;
		if (restoreFocus) trigger?.focus();
	}

	function choose(action: RowAction): void {
		close();
		action.onselect?.();
	}

	function onTriggerKey(e: KeyboardEvent): void {
		if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp') return;
		e.preventDefault();
		void show(e.key === 'ArrowUp');
	}

	function onMenuKey(e: KeyboardEvent): void {
		if (e.key === 'Escape' || e.key === 'Tab') {
			if (e.key === 'Escape') e.preventDefault();
			close();
			return;
		}
		const list = entries();
		const current = list.indexOf(document.activeElement as HTMLElement);
		let next: number;
		if (e.key === 'ArrowDown') next = (current + 1) % list.length;
		else if (e.key === 'ArrowUp') next = (current - 1 + list.length) % list.length;
		else if (e.key === 'Home') next = 0;
		else if (e.key === 'End') next = list.length - 1;
		else return;
		e.preventDefault();
		list[next]?.focus();
	}

	$effect(() => {
		if (!open) return;
		const outside = (e: PointerEvent) => {
			const target = e.target as Node;
			if (!trigger?.contains(target) && !menu?.contains(target)) close(false);
		};
		const dismiss = () => close(false);
		window.addEventListener('pointerdown', outside, true);
		window.addEventListener('resize', dismiss);
		window.addEventListener('scroll', dismiss, { passive: true, capture: true });
		return () => {
			window.removeEventListener('pointerdown', outside, true);
			window.removeEventListener('resize', dismiss);
			window.removeEventListener('scroll', dismiss, true);
		};
	});
</script>

<button
	bind:this={trigger}
	type="button"
	aria-haspopup="menu"
	aria-expanded={open}
	aria-controls={open ? uid : undefined}
	aria-label={`Tindakan untuk ${label}`}
	onclick={() => (open ? close() : void show())}
	onkeydown={onTriggerKey}
	class="ui-transition pressable inline-grid size-9 place-items-center rounded-lg text-[var(--text-muted)] hover:bg-[var(--bg-subtle)] hover:text-[var(--text-primary)] aria-expanded:bg-[var(--bg-subtle)] pointer-coarse:size-11"
>
	<Icon name="more" size={18} />
</button>

{#if open}
	<div
		use:portal
		bind:this={menu}
		id={uid}
		role="menu"
		tabindex="-1"
		aria-label={`Tindakan untuk ${label}`}
		style={position}
		onkeydown={onMenuKey}
		class="fixed z-[45] min-w-48 max-w-[calc(100vw-1rem)] rounded-xl border border-[var(--border-default)] bg-[var(--bg-surface)] p-1.5 shadow-[var(--shadow-elevated)] transition-[opacity,scale] duration-150 ease-[var(--ease-out)] starting:scale-[0.97] starting:opacity-0"
	>
		{#each actions as action, index (action.label)}
			{#if action.danger && index > 0}<div class="mx-1 my-1.5 border-t border-[var(--border-default)]"></div>{/if}
			{#if action.href}
				<a href={action.href} target={action.href.includes('/print-') ? '_blank' : undefined} role="menuitem" tabindex="-1"
					class="{itemClass} text-[var(--text-primary)]" onclick={() => close()}>
					<Icon name={action.icon} size={16} class="shrink-0 text-[var(--text-muted)]" />{action.label}
				</a>
			{:else}
				<button type="button" role="menuitem" tabindex="-1" onclick={() => choose(action)}
					class="{itemClass} {action.danger ? 'text-[var(--status-danger)]' : 'text-[var(--text-primary)]'}">
					<Icon name={action.icon} size={16} class="shrink-0 {action.danger ? '' : 'text-[var(--text-muted)]'}" />{action.label}
				</button>
			{/if}
		{/each}
	</div>
{/if}
