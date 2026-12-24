<script module lang="ts">
	import type { Compare, Direction } from '../utils/listing';

	export interface Column<T> {
		key: string;
		label: string;
		/** A share of the table, so that columns stay where they are between pages and updates. */
		width: string;
		compare?: Compare<T>;
		/** Which way the first click sorts. */
		first?: Direction;
		/** The value changes by itself, so new data must not move the rows. */
		live?: boolean;
	}
</script>

<script lang="ts" generics="T">
	import { untrack, type Snippet } from 'svelte';
	import Button from './Button.svelte';
	import Icon from './Icon.svelte';
	import Input from './Input.svelte';
	import { keepOrder, pageOf, sortRows } from '../utils/listing';

	interface Props {
		rows: readonly T[];
		id: (row: T) => string;
		columns: ReadonlyArray<Column<T>>;
		unit: string;
		placeholder: string;
		searchText: (row: T) => string;
		/** The chosen filters. filterKey changes whenever one of them does. */
		matches?: (row: T) => boolean;
		filterKey?: string;
		onClearFilters?: () => void;
		/** Changes when the person asks for the newest list. */
		refreshed?: number;
		size?: number;
		lead?: Snippet;
		filters?: Snippet;
		/** Said about every row that matches, not only this page. */
		summary?: (rows: T[]) => string;
		cells: Snippet<[T]>;
		empty: string;
	}

	let {
		rows, id, columns, unit, placeholder, searchText, matches = () => true, filterKey = '',
		onClearFilters, refreshed = 0, size = 20, lead, filters, summary, cells, empty
	}: Props = $props();

	let query = $state('');
	let sortKey = $state(untrack(() => columns.find((column) => column.compare)?.key ?? ''));
	let direction = $state<Direction>('asc');
	let wantedPage = $state(0);
	let sortedAgain = $state(0);
	let toolbar = $state<HTMLDivElement>();

	const needle = $derived(query.trim().toLowerCase());
	const sorter = $derived(columns.find((column) => column.key === sortKey && column.compare) ?? columns.find((column) => column.compare));
	const byId = $derived(new Map(rows.map((row) => [id(row), row])));
	const fresh = $derived.by(() => {
		const found = rows.filter((row) => matches(row) && (!needle || searchText(row).toLowerCase().includes(needle)));
		const ties = columns.flatMap((column) => (column.compare && !column.live ? [column.compare] : []));
		return (sorter?.compare ? sortRows(found, sorter.compare, direction, ...ties) : found).map(id);
	});
	const live = $derived(!!sorter?.live);
	const view = $derived([needle, filterKey, sorter?.key, direction, sortedAgain, refreshed].join('\n'));

	let shown = $state.raw<string[]>([]);
	let shownView = '';
	$effect.pre(() => {
		const [next, nextView, keep] = [fresh, view, live] as const;
		untrack(() => {
			shown = keep && nextView === shownView ? keepOrder(shown, next) : next;
			shownView = nextView;
		});
	});

	const current = $derived(pageOf(shown, wantedPage, size));
	const visible = $derived(current.rows.flatMap((key) => byId.get(key) ?? []));
	const outdated = $derived(live && shown.some((key, i) => key !== fresh[i]));
	const told = $derived(summary?.(shown.flatMap((key) => byId.get(key) ?? [])) ?? '');
	const narrowed = $derived(needle !== '' || filterKey !== '');

	// A new search or filter starts at the first page. New data does not.
	let pagedFor = '';
	$effect.pre(() => {
		const next = [needle, filterKey, sorter?.key, direction].join('\n');
		untrack(() => {
			if (next !== pagedFor) wantedPage = 0;
			pagedFor = next;
		});
	});

	function sortBy(column: Column<T>): void {
		if (sorter?.key === column.key) direction = direction === 'asc' ? 'desc' : 'asc';
		else {
			sortKey = column.key;
			direction = column.first ?? 'asc';
		}
	}

	function move(step: number, fromBottom: boolean): void {
		wantedPage = current.page + step;
		if (fromBottom) {
			toolbar?.focus({ preventScroll: true });
			toolbar?.scrollIntoView({ block: 'start' });
		}
	}

	function clearAll(): void {
		query = '';
		onClearFilters?.();
	}
</script>

{#snippet pager(bottom: boolean)}
	<div class="flex items-center gap-2">
		<Button variant="secondary" size="sm" aria-label="Halaman sebelumnya" disabled={current.page === 0} onclick={() => move(-1, bottom)}>
			<Icon name="arrow-left" size={16} />
		</Button>
		<span class="t-sm tabular">{current.page + 1} / {current.pages}</span>
		<Button variant="secondary" size="sm" aria-label="Halaman berikutnya" disabled={current.page + 1 >= current.pages} onclick={() => move(1, bottom)}>
			<Icon name="arrow-right" size={16} />
		</Button>
	</div>
{/snippet}

<div class="toolbar" bind:this={toolbar} tabindex="-1">
	<div class="line">
		<div class="w-48"><Input aria-label={placeholder} bind:value={query} {placeholder} /></div>
		{@render lead?.()}
		<div class="ml-auto flex items-center gap-3">
			<!-- Keeps its place while hidden, so an update never shifts the table. -->
			{#if live}<button type="button" class="text-link" class:invisible={!outdated} onclick={() => (sortedAgain += 1)}>Urutkan ulang</button>{/if}
			<p role="status" class="muted tabular">
				{#if current.pages > 1}{current.start + 1}–{current.start + visible.length} dari{' '}{/if}{shown.length} {unit}
			</p>
			{#if current.pages > 1}{@render pager(false)}{/if}
		</div>
	</div>
	{#if filters || told}
		<div class="line">
			{@render filters?.()}
			{#if narrowed}<button type="button" class="text-link" onclick={clearAll}>Hapus filter</button>{/if}
			{#if told}<span class="muted tabular ml-auto">{told}</span>{/if}
		</div>
	{/if}
</div>

{#if !shown.length}
	<div class="empty">
		<p>{narrowed && rows.length ? `Tidak ada ${unit} yang cocok.` : empty}</p>
		{#if narrowed && rows.length}<Button variant="secondary" size="sm" onclick={clearAll}>Hapus filter</Button>{/if}
	</div>
{:else}
	<table>
		<thead>
			<tr>
				{#each columns as column (column.key)}
					{@const active = sorter?.key === column.key}
					<th style:width={column.width} aria-sort={active ? (direction === 'asc' ? 'ascending' : 'descending') : undefined}>
						{#if column.compare}
							<button type="button" class:active onclick={() => sortBy(column)}>
								{column.label}
								<Icon name={active && direction === 'desc' ? 'chevron-down' : 'chevron-up'} size={14} class={active ? '' : 'hint'} />
							</button>
						{:else}{column.label}{/if}
					</th>
				{/each}
			</tr>
		</thead>
		<tbody>
			{#each visible as row (id(row))}<tr>{@render cells(row)}</tr>{/each}
		</tbody>
	</table>
	{#if current.pages > 1}
		<div class="flex justify-end border-t border-[var(--border-default)] px-5 py-3">{@render pager(true)}</div>
	{/if}
{/if}

<style>
	.toolbar { display: flex; flex-direction: column; gap: .75rem; padding: 1rem 1.25rem; outline: none; }
	.line { display: flex; flex-wrap: wrap; align-items: center; gap: .625rem .75rem; min-height: 2.25rem; }
	.empty { display: grid; justify-items: center; gap: .75rem; padding: 2.5rem 1.25rem; border-top: 1px solid var(--border-default); text-align: center; color: var(--text-muted); }
	table { table-layout: fixed; width: 100%; border-collapse: collapse; text-align: left; font-size: var(--text-sm); overflow-wrap: break-word; }
	th { padding: .3125rem .75rem; font-weight: 500; white-space: nowrap; color: var(--text-muted); background: var(--bg-canvas); }
	th button { display: inline-flex; align-items: center; gap: .25rem; min-height: 1.75rem; margin-inline: -.375rem; padding-inline: .375rem; border-radius: .375rem; font-weight: 500; }
	th button:hover, th button.active { color: var(--text-primary); }
	th button :global(.hint) { opacity: 0; }
	th button:is(:hover, :focus-visible) :global(.hint) { opacity: .5; }
	table :global(td) { padding: .625rem .75rem; color: var(--text-secondary); }
	th, table :global(td) { border-top: 1px solid var(--border-default); }
	th:first-child, table :global(td:first-child) { padding-left: 1.25rem; }
	th:last-child, table :global(td:last-child) { padding-right: 1.25rem; }
	table :global(td strong) { display: block; font-size: var(--text-body); font-weight: 500; color: var(--text-primary); }
	table :global(td span) { color: var(--text-muted); }
	table :global(td i) { display: inline-block; padding: .0625rem .5rem; border-radius: .375rem; font-style: normal; font-weight: 500; }
</style>
