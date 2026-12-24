<script lang="ts">
	import type { LiveStudentStatus } from '#lib/types/api.js';

	/** Progress per room; choosing one shows only its students. */
	interface Props {
		students: ReadonlyArray<LiveStudentStatus>;
		keyOf: (student: LiveStudentStatus) => string;
		value: string;
	}

	let { students, keyOf, value = $bindable() }: Props = $props();

	const order = new Intl.Collator('id-ID', { numeric: true });

	function nameOf(s: LiveStudentStatus): string {
		if (s.placement === 'no_room') return 'Belum punya ruang';
		if (s.placement === 'other_room') return 'Ruang di luar jadwal';
		return s.nama_ruang || 'Tanpa ruang';
	}

	const rooms = $derived(
		[...Map.groupBy(students, keyOf)]
			.map(([key, list]) => ({
				key,
				name: nameOf(list[0]!),
				stray: Boolean(list[0]!.placement),
				total: list.length,
				done: list.filter((s) => s.status === 'submitted').length,
				working: list.filter((s) => s.status === 'in_progress').length,
				help: list.filter((s) => s.locked && s.status !== 'submitted').length
			}))
			.sort((a, b) => Number(b.stray) - Number(a.stray) || order.compare(a.name, b.name))
	);
</script>

{#if rooms.length > 1}
	<section class="card overflow-hidden" aria-labelledby="rooms-heading">
		<h2 id="rooms-heading" class="card-title px-5 pt-4 pb-2">Ruang</h2>
		<ul>
			<li>
				<button type="button" class="ui-transition" aria-pressed={value === ''} onclick={() => (value = '')}>
					<span class="name">Semua ruang</span><span class="count tabular">{students.length} siswa</span>
				</button>
			</li>
			{#each rooms as room (room.key)}
				<li>
					<button type="button" class="ui-transition" aria-pressed={value === room.key} onclick={() => (value = value === room.key ? '' : room.key)}>
						<span class="name" class:stray={room.stray}>{room.name}</span>
						<span class="count tabular">{room.done} dari {room.total} selesai</span>
						<span class="bar" aria-hidden="true">
							{#if room.done}<span class="done" style:flex-grow={room.done}></span>{/if}
							{#if room.working}<span class="working" style:flex-grow={room.working}></span>{/if}
							{#if room.help}<span class="help" style:flex-grow={room.help}></span>{/if}
							{#if room.total > room.done + room.working + room.help}<span class="rest" style:flex-grow={room.total - room.done - room.working - room.help}></span>{/if}
						</span>
						{#if room.help}<span class="note">{room.help} siswa perlu dibantu</span>{/if}
					</button>
				</li>
			{/each}
		</ul>
	</section>
{/if}

<style>
	ul { max-height: 24rem; overflow-y: auto; padding: 0 .5rem .5rem; }
	button { display: grid; grid-template-columns: minmax(0, 1fr) auto; align-items: center; gap: .375rem .75rem; width: 100%; min-height: 2.75rem; padding: .5rem .75rem; border-radius: .625rem; text-align: left; }
	button:hover { background: var(--bg-subtle); }
	button[aria-pressed='true'] { background: var(--accent-soft); }
	button:focus-visible { outline-offset: -2px; }
	.name { font-weight: 500; overflow-wrap: anywhere; }
	.stray { color: var(--status-warning); }
	.count, .note { font-size: var(--text-sm); color: var(--text-muted); }
	.note { grid-column: 1 / -1; color: var(--status-warning); }
	.bar { grid-column: 1 / -1; display: flex; gap: 2px; height: .3125rem; }
	.bar span { min-width: .25rem; flex-basis: 0; border-radius: 2px; }
	.done { background: var(--status-success-vivid); }
	.working { background: var(--accent-vivid); }
	.help { background: var(--status-warning-vivid); }
	.rest { background: var(--border-strong); }
</style>
