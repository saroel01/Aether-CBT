<script lang="ts">
	import Button from '#lib/components/ui/Button.svelte';
	import Icon, { type IconName } from '#lib/components/ui/Icon.svelte';
	import { toastState } from '#lib/stores/toast.svelte.js';
	import { copyText } from '#lib/utils/clipboard.js';
	import { checkAspects, checkVerdict, findingPlace, repairList, titleOfOtherGrade, type AspectState, type FindingGroup, type PackageCheck } from '#lib/utils/packageCheck.js';

	const { report, name, refused = false }: { report: PackageCheck; name: string; refused?: boolean } = $props();
	const verdict = $derived(checkVerdict(report, refused));
	const aspects = $derived(checkAspects(report));
	const amount = $derived(report.total_questions + ' soal' + (report.questions_per_student && report.questions_per_student < report.total_questions ? `, setiap siswa mendapat ${report.questions_per_student}` : '') + (report.opinions ? `, ditambah ${report.opinions} yang tidak dinilai` : ''));
	const firstPlaces = 5;
	let closed = $state<Record<string, boolean>>({});
	let expanded = $state<Record<string, boolean>>({});
	const uid = $props.id();

	const icons: Record<AspectState, IconName> = { error: 'x', warning: 'alert', ok: 'check', unknown: 'clock' };

	// A finding about the package as a whole has no place worth repeating.
	function hasPlaces(group: FindingGroup): boolean {
		const only = group.places.length === 1 ? group.places[0] : undefined;
		return !only || Boolean(only.question || only.group || only.code === 'asset');
	}

	async function copy() {
		if (await copyText(repairList(report, name))) toastState.success('Daftar perbaikan disalin.');
		else toastState.error('Daftar belum bisa disalin.');
	}
</script>

{#snippet line(state: AspectState, label: string, summary: string)}
	<span class="mark {state}"><Icon name={icons[state]} size={14} /></span>
	<span class="flex min-w-0 flex-1 flex-col sm:flex-row sm:items-baseline sm:justify-between sm:gap-4">
		<span class="t-body font-semibold">{label}</span>
		<span class="summary t-sm font-medium {state} sm:text-right">{summary}</span>
	</span>
{/snippet}

<div class="grid min-w-0 grid-cols-1 gap-group [overflow-wrap:anywhere]">
	<div role={verdict.state === 'error' ? 'alert' : 'status'} class="banner {verdict.state}">
		<span class="mark big {verdict.state}"><Icon name={icons[verdict.state]} size={24} /></span>
		<div class="grid min-w-0 gap-label">
			<h3 class="verdict text-xl leading-snug font-bold">{verdict.title}</h3>
			<p class="t-body">{verdict.advice}</p>
			<p class="t-sm text-[var(--text-muted)]">{name}{report.readable ? ' · ' + amount : ''}</p>
		</div>
	</div>

	{#if !refused && report.quiz_title && titleOfOtherGrade(report, name)}
		<div role="status" class="t-sm grid gap-label rounded-lg bg-[var(--status-warning-soft)] px-4 py-3 text-[var(--status-warning)]">
			<p class="font-semibold">Judul di dalam berkas soal masih “{report.quiz_title}”.</p>
			<p>Siswa tetap melihat judul yang benar. Pastikan berkas yang dipilih memang soal untuk {name}.</p>
		</div>
	{/if}

	<section class="grid min-w-0 grid-cols-1 gap-related">
		<div class="flex min-h-9 flex-wrap items-center justify-between gap-x-4">
			<h3 class="t-body font-semibold">Yang diperiksa</h3>
			{#if report.findings.length}
				<Button variant="ghost" size="sm" onclick={copy}><Icon name="copy" size={16} />Salin daftar perbaikan</Button>
			{/if}
		</div>
		<ul class="divide-y divide-[var(--border-default)] overflow-hidden rounded-xl border border-[var(--border-default)]">
			{#each aspects as aspect (aspect.key)}
				{@const panel = uid + '-' + aspect.key}
				<li>
					{#if aspect.groups.length}
						<h4 class="font-sans">
							<button type="button" class="row ui-transition hover:bg-[var(--bg-subtle)]" aria-expanded={!closed[aspect.key]} aria-controls={panel}
								onclick={() => closed[aspect.key] = !closed[aspect.key]}>
								{@render line(aspect.state, aspect.label, aspect.summary)}
								<Icon name="chevron-down" size={18} class="ui-transition shrink-0 text-[var(--text-muted)] {closed[aspect.key] ? '' : 'rotate-180'}" />
							</button>
						</h4>
						<div id={panel} hidden={closed[aspect.key]} class="detail">
							{#each aspect.groups as group, i (i)}
								{@const id = aspect.key + i}
								{@const places = expanded[id] ? group.places : group.places.slice(0, firstPlaces)}
								<div class="problem grid gap-compact">
									<p class="t-body">{group.message}</p>
									{#if group.fix}
										<p class="t-sm rounded-lg bg-[var(--bg-subtle)] px-3 py-2.5"><strong class="font-semibold">{group.severity === 'warning' ? 'Saran:' : 'Cara memperbaiki:'}</strong> {group.fix}</p>
									{/if}
									{#if hasPlaces(group)}
										<ul class="grid gap-compact">
											{#each places as place, n (n)}
												<li class="place {group.severity}">
													<p class="t-sm font-semibold">{findingPlace(place)}</p>
													{#if place.text}<p class="t-sm text-[var(--text-secondary)]">{place.question ? '“' + place.text + '”' : place.text}</p>{/if}
												</li>
											{/each}
										</ul>
										{#if group.places.length > places.length}
											<button type="button" class="t-sm min-h-9 w-fit font-medium text-[var(--accent)] hover:underline" onclick={() => expanded[id] = true}>Tampilkan {group.places.length - places.length} lainnya</button>
										{/if}
									{/if}
								</div>
							{/each}
						</div>
					{:else}
						<div class="row">{@render line(aspect.state, aspect.label, aspect.summary)}</div>
					{/if}
				</li>
			{/each}
		</ul>
	</section>

	{#if report.readable && !report.error_count}
		<p class="t-sm text-[var(--text-secondary)]">Sistem memeriksa apakah kunci sudah diisi, bukan apakah jawabannya benar. Pastikan sendiri kuncinya sudah tepat.</p>
	{/if}
</div>

<style>
	.error { --tone: var(--status-danger); --soft: var(--status-danger-soft); }
	.warning { --tone: var(--status-warning); --soft: var(--status-warning-soft); }
	.ok { --tone: var(--status-success); --soft: var(--status-success-soft); }
	.unknown { --tone: var(--text-muted); --soft: var(--bg-subtle); }
	.banner { display: flex; align-items: flex-start; gap: var(--spacing-field); padding: var(--spacing-field); border-radius: .875rem; background: var(--soft); }
	.verdict, .summary { color: var(--tone); }
	.mark { display: grid; place-items: center; flex-shrink: 0; width: 1.5rem; height: 1.5rem; border-radius: 50%; background: var(--soft); color: var(--tone); }
	/* The surface color reads on every status color in both themes. */
	.big { width: 3rem; height: 3rem; background: var(--tone); color: var(--bg-surface); }
	.row { display: flex; width: 100%; align-items: center; gap: var(--spacing-compact); padding: var(--spacing-compact) var(--spacing-field); text-align: left; }
	button.row:focus-visible { outline-offset: -2px; }
	.detail { padding: var(--spacing-label) var(--spacing-field) var(--spacing-field); }
	.problem + .problem { margin-top: var(--spacing-field); padding-top: var(--spacing-field); border-top: 1px solid var(--border-default); }
	.place { border-left: 3px solid var(--tone); padding-left: var(--spacing-compact); }
	@media (min-width: 40rem) {
		/* Details line up with the label, past the status icon. */
		.detail { padding-left: calc(var(--spacing-field) + 1.5rem + var(--spacing-compact)); }
	}
</style>
