<script module lang="ts">
	import type { IconName } from './Icon.svelte';

	export interface AccountAction {
		label: string;
		icon: IconName;
		onselect: () => void;
	}
</script>

<script lang="ts">
	import { tick } from 'svelte';
	import { themeState, type ThemePreference } from '#lib/stores/theme.svelte.js';
	import Avatar from './Avatar.svelte';
	import Icon from './Icon.svelte';

	interface Props {
		name: string;
		actions?: ReadonlyArray<AccountAction>;
		onlogout: () => void;
		logoutDisabled?: boolean;
	}

	let { name, actions = [], onlogout, logoutDisabled = false }: Props = $props();

	const themes: ReadonlyArray<{ value: ThemePreference; label: string; icon: IconName }> = [
		{ value: 'light', label: 'Terang', icon: 'sun' },
		{ value: 'dark', label: 'Gelap', icon: 'moon' },
		{ value: 'system', label: 'Ikuti perangkat', icon: 'monitor' }
	];

	const itemClass =
		'ui-transition t-body flex min-h-11 w-full items-center gap-3 rounded-lg px-3 text-left text-[var(--text-primary)] hover:bg-[var(--bg-subtle)] focus-visible:bg-[var(--bg-subtle)] focus-visible:-outline-offset-2 disabled:opacity-50';

	const uid = Math.random().toString(36).slice(2, 9);
	let open = $state(false);
	let triggerEl = $state<HTMLButtonElement>();
	let menuEl = $state<HTMLDivElement>();
	let menuStyle = $state('');

	/** Same approach as Select: float in document.body so no ancestor can clip it. */
	function portal(node: HTMLElement) {
		document.body.appendChild(node);
		return { destroy: () => node.remove() };
	}

	function updatePosition(): void {
		if (!triggerEl) return;
		const rect = triggerEl.getBoundingClientRect();
		const right = Math.max(8, document.documentElement.clientWidth - rect.right);
		menuStyle = `right:${right}px;top:${rect.bottom + 6}px;max-height:${window.innerHeight - rect.bottom - 14}px;`;
	}

	function items(): HTMLElement[] {
		return Array.from(menuEl?.querySelectorAll<HTMLElement>('button:not(:disabled)') ?? []);
	}

	async function openMenu(last = false): Promise<void> {
		updatePosition();
		open = true;
		await tick();
		(last ? items().at(-1) : items()[0])?.focus({ preventScroll: true });
	}

	function close(restoreFocus = true): void {
		open = false;
		if (restoreFocus) triggerEl?.focus();
	}

	function choose(action: () => void): void {
		close();
		action();
	}

	function handleTriggerKeydown(e: KeyboardEvent): void {
		if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp') return;
		e.preventDefault();
		void openMenu(e.key === 'ArrowUp');
	}

	function handleMenuKeydown(e: KeyboardEvent): void {
		if (e.key === 'Escape') {
			e.preventDefault();
			close();
			return;
		}
		if (e.key === 'Tab') {
			// Focus returns to the trigger first, so Tab continues from the header.
			close();
			return;
		}
		const list = items();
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
		const onPointerDown = (e: PointerEvent) => {
			const target = e.target as Node;
			if (!triggerEl?.contains(target) && !menuEl?.contains(target)) close(false);
		};
		window.addEventListener('pointerdown', onPointerDown, true);
		window.addEventListener('resize', updatePosition, { passive: true });
		window.addEventListener('scroll', updatePosition, { passive: true, capture: true });
		return () => {
			window.removeEventListener('pointerdown', onPointerDown, true);
			window.removeEventListener('resize', updatePosition);
			window.removeEventListener('scroll', updatePosition, true);
		};
	});
</script>

<button
	bind:this={triggerEl}
	type="button"
	aria-haspopup="menu"
	aria-expanded={open}
	aria-controls={open ? `account-${uid}` : undefined}
	aria-label={`Akun ${name}`}
	onclick={() => (open ? close() : void openMenu())}
	onkeydown={handleTriggerKeydown}
	class="ui-transition pressable t-sm inline-flex h-11 min-w-11 items-center justify-center gap-2 rounded-lg px-2.5 font-medium text-[var(--text-primary)] hover:bg-[var(--bg-subtle)]"
>
	<Avatar {name} size="sm" />
	<span class="max-w-40 truncate max-[26rem]:hidden">{name}</span>
	<Icon name="chevron-down" size={15} class="shrink-0 text-[var(--text-muted)] max-[26rem]:hidden" />
</button>

{#if open}
	<div
		use:portal
		bind:this={menuEl}
		id={`account-${uid}`}
		role="menu"
		tabindex="-1"
		aria-label={`Akun ${name}`}
		style={menuStyle}
		onkeydown={handleMenuKeydown}
		class="fixed z-[70] w-64 max-w-[calc(100vw-1rem)] origin-top-right overflow-y-auto rounded-xl border border-[var(--border-default)] bg-[var(--bg-surface)] p-1.5 shadow-[var(--shadow-elevated)] transition-[opacity,scale] duration-150 ease-[var(--ease-out)] starting:scale-[0.97] starting:opacity-0"
	>
		<p class="t-sm px-3 py-2 font-medium [overflow-wrap:anywhere] text-[var(--text-secondary)]">{name}</p>
		<div role="group" aria-label="Tema" class="border-t border-[var(--border-default)] py-1.5">
			{#each themes as theme (theme.value)}
				{@const checked = themeState.preference === theme.value}
				<button type="button" role="menuitemradio" aria-checked={checked} tabindex="-1" class={itemClass} onclick={() => themeState.set(theme.value)}>
					<Icon name={theme.icon} size={17} class="shrink-0 text-[var(--text-muted)]" />
					<span class="flex-1">{theme.label}</span>
					{#if checked}<Icon name="check" size={16} class="shrink-0 text-[var(--accent)]" />{/if}
				</button>
			{/each}
		</div>
		<div class="border-t border-[var(--border-default)] pt-1.5">
			{#each actions as action (action.label)}
				<button type="button" role="menuitem" tabindex="-1" class={itemClass} onclick={() => choose(action.onselect)}>
					<Icon name={action.icon} size={17} class="shrink-0 text-[var(--text-muted)]" />
					{action.label}
				</button>
			{/each}
			<button type="button" role="menuitem" tabindex="-1" class={itemClass} disabled={logoutDisabled} onclick={() => choose(onlogout)}>
				<Icon name="logout" size={17} class="shrink-0 text-[var(--text-muted)]" />
				Keluar
			</button>
		</div>
	</div>
{/if}
