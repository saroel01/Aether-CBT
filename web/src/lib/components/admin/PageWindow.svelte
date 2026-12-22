<script lang="ts" generics="T">
	import { untrack, type Snippet } from 'svelte';
	import Button from '#lib/components/ui/Button.svelte';
	import type { ResultPagination } from '#lib/types/api.js';
	import Icon from '#lib/components/ui/Icon.svelte';

	interface Props {
		items: T[];
		unit: string;
		placeholder?: string;
		searchText?: (item: T) => string;
		size?: number;
		initialPage?: number;
		server?: { info: ResultPagination; busy: boolean; move: (page: number) => void };
		/** Extra controls beside the search field. */
		filters?: Snippet;
		children: Snippet<[T[]]>;
	}
	let { items, unit, placeholder, searchText, size = 20, initialPage = 1, server, filters, children }: Props = $props();
	let query = $state('');
	let current = $state(untrack(() => initialPage));
	let toolbar: HTMLDivElement;
	const normalized = $derived(query.toLowerCase().trim());
	const matches = $derived.by(() => {
		const stringify = searchText;
		if (!normalized || !stringify) return items;
		return items.filter((item) => stringify(item).toLowerCase().includes(normalized));
	});
	const total = $derived(server?.info.total ?? matches.length);
	const perPage = $derived(server?.info.page_size ?? size);
	const pages = $derived(Math.max(1, Math.ceil(total / perPage)));
	const page = $derived(server?.info.page ?? Math.min(current, pages));
	const start = $derived((page - 1) * perPage);
	const visible = $derived(server ? items : matches.slice(start, start + perPage));

	function move(next: number, fromBottom: boolean) {
		const requested = Math.max(1, Math.min(next, pages));
		if (server) server.move(requested);
		else current = requested;
		if (fromBottom) {
			toolbar.focus({ preventScroll: true });
			toolbar.scrollIntoView({ block: 'start' });
		}
	}
</script>

{#snippet controls(bottom: boolean)}
	<div class="flex items-center gap-2">
		<Button variant="secondary" size="sm" aria-label="Halaman sebelumnya" disabled={page === 1 || server?.busy}
			onclick={() => move(page - 1, bottom)}>
			<Icon name="arrow-left" size={16} />
		</Button>
		<span class="t-sm tabular">{page} / {pages}</span>
		<Button variant="secondary" size="sm" aria-label="Halaman berikutnya" disabled={page === pages || server?.busy}
			onclick={() => move(page + 1, bottom)}>
			<Icon name="arrow-right" size={16} />
		</Button>
	</div>
{/snippet}

<div class="listing" aria-busy={server?.busy}>
	<div class="toolbar" bind:this={toolbar} tabindex="-1">
		{#if searchText}
			<div class="relative max-w-full flex-auto sm:max-w-72">
				<Icon name="search" size={16} class="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-[var(--text-muted)]" />
				<input type="search" aria-label={placeholder} {placeholder} bind:value={query} oninput={() => (current = 1)}
					class="t-sm h-10 w-full rounded-lg border border-[var(--border-control)] bg-[var(--bg-surface)] pr-3 pl-9 pointer-coarse:h-11 placeholder:text-[var(--text-muted)]" />
			</div>
		{/if}
		{@render filters?.()}
		<p role="status" class="t-sm tabular ml-auto text-[var(--text-muted)]">
			{#if pages > 1}{start + 1}–{start + visible.length} dari{' '}{/if}{total} {unit}
		</p>
		{#if pages > 1}{@render controls(false)}{/if}
	</div>
	{#if matches.length === 0}
		<div class="flex flex-wrap items-center justify-center gap-3 p-5 text-center">
			<p class="t-sm">Tidak ada {unit} yang cocok.</p>
			<Button variant="secondary" size="sm" onclick={() => { query = ''; current = 1; toolbar.querySelector('input')?.focus(); }}>
				Hapus pencarian
			</Button>
		</div>
	{:else}
		{@render children(visible)}
		{#if pages > 1}
			<div class="flex justify-end border-t border-[var(--border-default)] px-4 py-3">{@render controls(true)}</div>
		{/if}
	{/if}
</div>

<style>
	.listing { container-type: inline-size; }
	.toolbar {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: .625rem .75rem;
		padding: .875rem 1.25rem;
		border-bottom: 1px solid var(--border-default);
		scroll-margin-top: 4.75rem;
	}
	.listing :global(th) { background: var(--bg-canvas); color: var(--text-muted); font-size: var(--text-dense); font-weight: 500; }
	.listing :global(td), .listing :global(th) { padding-inline: .75rem; overflow-wrap: break-word; }
	.listing :global(:is(td, th):first-child) { padding-left: 1.25rem; }
	.listing :global(:is(td, th):last-child) { padding-right: 1.25rem; }
	.listing :global(td .inline-flex:not(.rounded-full)), .listing :global(td .flex) { flex-wrap: wrap; }
	.listing :global(td .keep) { flex-wrap: nowrap; }
	@container (max-width: 42rem) {
		.toolbar > :global(div.relative) { flex-basis: 100%; max-width: none; }
		.toolbar { padding-inline: 1rem; }
		.listing :global(table), .listing :global(tbody) { display: block; }
		.listing :global(thead) { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); }
		.listing :global(tr) { display: grid; gap: var(--listing-stack-gap, .35rem); padding: 1rem; }
		.listing :global(td) { display: block; max-width: none; min-width: 0; text-align: left; padding: 0; overflow-wrap: anywhere; }
		.listing :global(td[data-label]::before) {
			content: attr(data-label) '  ';
			display: inline-block;
			min-width: 29%;
			color: var(--text-muted);
			font-size: .78rem;
			font-weight: 500;
			padding-right: var(--listing-stack-gap, .6rem);
		}
		.listing :global(td[data-label] > div:first-child:not(.flex)) { display: inline; }
		.listing :global(td[data-label] > div.flex:first-child) { display: inline-flex; }
		.listing :global(tr:has(> .row-menu)) { position: relative; padding-right: 3.75rem; }
		.listing :global(td.row-menu) { position: absolute; top: .5rem; right: .5rem; margin: 0; }
		.listing :global(td:is(:first-child, :last-child)) { padding-inline: 0; }
		.listing :global(td:last-child:not([data-label], .row-menu)) { margin-top: .45rem; }
		.listing :global(td > .inline-flex) { justify-content: start; }
		.listing :global(td :is(a,button)) { min-height: 2.6rem; }
	}
</style>
