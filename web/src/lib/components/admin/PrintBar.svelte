<script lang="ts">
	import { printShortcutLabel } from '#lib/utils/platform.js';
	import Button from '#lib/components/ui/Button.svelte';
	import Icon from '#lib/components/ui/Icon.svelte';
	import LinkButton from '#lib/components/ui/LinkButton.svelte';

	let { back, title, action, disabled, downloading = false, onPrint }: {
		back: string; title: string; action: string; disabled: boolean; downloading?: boolean; onPrint?: () => void;
	} = $props();
</script>

<header class="no-print">
	<div class="mx-auto flex max-w-6xl flex-wrap items-center gap-3 px-4 py-3 sm:px-8">
		<LinkButton href={back} variant="secondary" size="sm">
			<Icon name="arrow-left" size={15} /> Kembali
		</LinkButton>
		<div class="order-last w-full min-w-0 flex-auto sm:order-none sm:w-40">
			<h1 class="t-body font-semibold">{title}</h1>
			<p class="t-sm text-[var(--text-muted)]">A4 potret{#if !onPrint} · {printShortcutLabel()}{/if}</p>
		</div>
		<Button variant="primary" size="sm" {disabled} loading={downloading} onclick={() => onPrint ? onPrint() : window.print()}>
			<Icon name="printer" size={15} /> {action}
		</Button>
	</div>
</header>

<style>
	header { background: var(--bg-surface); border-bottom: 1px solid var(--border-default); overflow-wrap: anywhere; }
	@media screen and (min-height: 34rem) {
		header { position: sticky; top: 0; z-index: 20; }
	}
</style>
