<script lang="ts">
	import { onMount, tick } from 'svelte';
	import { goto, afterNavigate } from '$app/navigation';
	import { page } from '$app/state';
	import { apiRequest } from '#lib/api/client.js';
	import BlueprintDialog from '#lib/components/admin/BlueprintDialog.svelte';
	import Modal from '#lib/components/ui/Modal.svelte';
	import CorrectScore from '#lib/components/teaching/CorrectScore.svelte';
	import StatusBadge from '#lib/components/ui/StatusBadge.svelte';
	import { tagLabel } from '#lib/utils/blueprint.js';
	import { toastState } from '#lib/stores/toast.svelte.js';
	import LoadIssue from '#lib/components/admin/LoadIssue.svelte';
	import OpinionResults from '#lib/components/admin/OpinionResults.svelte';
	import PageWindow from '#lib/components/admin/PageWindow.svelte';
	import Button from '#lib/components/ui/Button.svelte';
	import LinkButton from '#lib/components/ui/LinkButton.svelte';
	import EmptyState from '#lib/components/ui/EmptyState.svelte';
	import Icon from '#lib/components/ui/Icon.svelte';
	import Select from '#lib/components/ui/Select.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';
	import { formatDateTime } from '#lib/utils/format.js';
	import { ApiError, getErrorMessage } from '#lib/utils/errors.js';
	import {
		breakdown, coverageFor, evidenceFor, groupLabel, meanShare, noClassReason, outcomes, packageLabel, powerLabel, rateLabel, rowsFor, warningsFor,
		type Analysis, type AnalysisRow, type ResponseItem, type View
	} from '#lib/utils/responseAnalysis.js';

	const { teacher = false, essays = '' }: { teacher?: boolean; essays?: string } = $props();
	const endpoint = $derived(teacher ? '/teacher/teaching/item-analysis' : '/admin/results/item-analysis');

	const views = {
		item: { label: 'Per soal', title: 'Pertanyaan', unit: 'soal', search: 'Cari soal, jenis, atau kelompok' },
		type: { label: 'Jenis soal', title: 'Jenis soal', unit: 'jenis soal', search: 'Cari jenis soal' },
		group: { label: 'Kelompok soal', title: 'Kelompok soal', unit: 'kelompok', search: 'Cari kelompok atau paket' },
		material: { label: 'Materi', title: 'Materi', unit: 'kelompok', search: 'Cari materi atau paket' },
		tp: { label: 'Tujuan pembelajaran', title: 'Tujuan pembelajaran', unit: 'kelompok', search: 'Cari tujuan atau paket' }
	};
	const modes: View[] = ['item', 'type', 'group', 'material', 'tp'];
	const number = new Intl.NumberFormat('id-ID');
	const bandLabel = (band?: string) => tagLabel('difficulty', band);
	const decimal = new Intl.NumberFormat('id-ID', { minimumFractionDigits: 2, maximumFractionDigits: 2 });
	const rate = new Intl.NumberFormat('id-ID', { maximumFractionDigits: 1 });
	let loading = $state(true);
	let loadError = $state('');
	let data = $state.raw<Analysis>({ packages: [], sessions: [], classes: [], items: [] });
	let packageId = $state(0);
	let sessionId = $state(0);
	let classId = $state(0);
	let deciding = $state('');
	let opinionsOpen = $state(false);
	let view = $state<View>('item');
	let drill = $state.raw<AnalysisRow | null>(null);
	let viewBar = $state<HTMLDivElement>();
	let request = 0;
	let choosingPackage = $state(false);
	let correcting = $state.raw<ResponseItem>();
	let target = $state<Analysis['packages'][number]>();
	const selectedPackage = $derived(data.packages.find(p => p.id === packageId) ??
		(!packageId && data.packages.length === 1 ? data.packages[0] : undefined));

	function openBlueprint() {
		if (selectedPackage) target = selectedPackage;
		else choosingPackage = true;
	}

	function closeBlueprint(changed: boolean) {
		if (changed) {
			packageId = target!.id;
			void loadAnalysis();
		}
		target = undefined;
	}

	function correctionPath(q: ResponseItem) {
		return (teacher ? '/teacher' : '/admin') + '/teaching/packages/' + q.soal_package_id + '/corrections/' + encodeURIComponent(q.question_id);
	}

	/** A question without a label can take the one that its results point to. */
	const offered = (q: ResponseItem) => !!q.can_label && !q.difficulty && !!q.suggestion;

	/** Changes the label to what the results say, keeps it, or takes the last answer back. */
	async function decide(q: ResponseItem, action: 'change' | 'keep' | 'undo') {
		if (deciding) return;
		deciding = q.question_id;
		try {
			const res = await apiRequest<{ difficulty: ResponseItem['difficulty']; decision: ResponseItem['decision'] }>(
				(teacher ? '/teacher' : '/admin') + '/teaching/packages/' + q.soal_package_id + '/label-decision',
				{ method: 'POST', body: { question_id: q.question_id, action, to: q.suggestion ?? '' } });
			if (action === 'undo') {
				toastState.success('Keputusan dibatalkan.');
				await loadAnalysis();
				return;
			}
			data = { ...data, items: data.items.map(x => x.soal_package_id === q.soal_package_id && x.question_id === q.question_id
				? { ...x, difficulty: res.data.difficulty, decision: res.data.decision ?? undefined, suggestion: undefined } : x) };
			toastState.success(action === 'change' ? 'Label kesulitan sudah diubah.' : 'Label tidak diubah.');
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Label belum tersimpan.'));
		} finally {
			deciding = '';
		}
	}

	function closeCorrection(saved: boolean) {
		correcting = undefined;
		if (!saved) return;
		toastState.success('Nilai sudah dikoreksi.');
		void loadAnalysis();
	}

	const opinions = $derived(opinionsOpen && !drill && data.opinions?.length ? data.opinions : undefined);
	const hasFilters = $derived(Boolean(packageId || sessionId || classId));
	const selectedItems = $derived(data.items);
	const current = $derived(drill ? 'item' : view);
	const active = $derived(views[current]);
	const coverage = $derived(current === 'material' || current === 'tp' ? coverageFor(selectedItems, current) : null);
	const tpCoverage = $derived(new Map((data.tp_coverage ?? []).map(c =>
		[JSON.stringify([c.soal_package_id, c.tp.trim()]), c])));
	const items = $derived(drill?.items ?? selectedItems);
	const sessions = $derived(new Map(data.sessions.map(s => [s.id, s.name])));
	const rows = $derived(rowsFor(items, current, sessions));
	const total = $derived(breakdown(items));
	const shown = $derived(items.filter(q => q.total_attempts > 0).length);

	function options(label: string, choices: Analysis['packages']) {
		return [{ value: 0, label }, ...choices.map(({ id, name }) => ({ value: id, label: name }))];
	}

	async function loadAnalysis(): Promise<void> {
		const ticket = ++request;
		drill = null;
		loading = true;
		loadError = '';
		const params = new URLSearchParams({ view: 'responses' });
		if (packageId) params.set('package_id', String(packageId));
		if (sessionId) params.set('session_id', String(sessionId));
		if (classId) params.set('class_id', String(classId));
		try {
			const res = await apiRequest<Analysis | null>(endpoint + '?' + params);
			if (ticket !== request) return;
			const report = res.data;
			data = {
				packages: report?.packages ?? [], sessions: report?.sessions ?? [],
				classes: report?.classes ?? [], items: report?.items ?? [], tp_coverage: report?.tp_coverage, no_overall: report?.no_overall, opinions: report?.opinions
			};
			if ((view === 'material' || view === 'tp') && !coverageFor(data.items, view).linked) view = 'item';
		} catch (err: unknown) {
			if (ticket !== request) return;
			// On very large cohorts the server still supplies the available filters.
			if (teacher) data = { packages: [], sessions: [], classes: [], items: [] };
			if (err instanceof ApiError && err.status === 422 && err.data) {
				const filters = err.data as Partial<Analysis>;
				data = {
					packages: filters.packages ?? [], sessions: filters.sessions ?? [],
					classes: filters.classes ?? [], items: []
				};
				loadError = 'Data terlalu banyak. Pilih soal, jadwal, atau kelas untuk mempersempit hasil.';
			} else {
				loadError = getErrorMessage(err, 'Gagal memuat analisis soal.');
			}
		} finally {
			if (ticket === request) loading = false;
		}
	}

	// A teacher can open a specific package from Mengajar. Keep Back, reload
	// and a cleared selection consistent without navigating on every filter.
	function restoreFilters() {
		const id = (key: string) => {
			const raw = page.url.searchParams.get(key) ?? '';
			return /^[1-9]\d*$/.test(raw) && Number.isSafeInteger(Number(raw)) ? Number(raw) : 0;
		};
		const pkg = id('package_id'), session = id('session_id'), cls = id('class_id');
		if (request && packageId === pkg && sessionId === session && classId === cls) return;
		packageId = pkg;
		sessionId = session;
		classId = cls;
		void loadAnalysis();
	}

	afterNavigate(() => { if (teacher) restoreFilters(); });

	function filterChanged() {
		drill = null;
		if (teacher) {
			const url = new URL(page.url.href);
			for (const [key, id] of Object.entries({ package_id: packageId, session_id: sessionId, class_id: classId })) {
				if (id) url.searchParams.set(key, String(id));
				else url.searchParams.delete(key);
			}
			void goto(url, { replace: true, reset: false });
		}
		void loadAnalysis();
	}

	function resetFilters() {
		packageId = sessionId = classId = 0;
		filterChanged();
	}

	async function switchDrill(row: AnalysisRow | null) {
		drill = row;
		await tick();
		if (!viewBar) return;
		viewBar.querySelector<HTMLButtonElement>(row ? 'button' : 'button[aria-pressed=true]')?.focus();
		viewBar.scrollIntoView({ block: 'nearest' });
	}

	function searchRow(row: AnalysisRow) {
		const first = row.items[0]!;
		return [row.label, row.subtitle, current === 'item'
			? [first.question_id, groupLabel(first), packageLabel(first, sessions), first.material, first.tp, first.indicator].join(' ') : ''].join(' ');
	}

	onMount(() => {
		if (teacher) restoreFilters();
		else void loadAnalysis();
	});
</script>

<svelte:head>
	<title>Analisis soal | Aether CBT</title>
</svelte:head>

<div class="analysis" class:teacher>
	<header class="flex flex-wrap items-center justify-between gap-related">
		<h1 class="t-section">Analisis soal</h1>
		<div class="flex flex-wrap gap-related">
			{#if hasFilters}
				<Button variant="ghost" size="sm" onclick={resetFilters}>Hapus filter</Button>
			{/if}
			{#if essays}<LinkButton href={essays} variant="secondary"><Icon name="essay" size={16} />Koreksi esai</LinkButton>{/if}
			{#if !teacher && data.packages.length}
				<Button variant="secondary" size="sm" disabled={loading} onclick={openBlueprint}>
					<Icon name="blueprint" size={16} /> Isi kisi-kisi
				</Button>
			{/if}
		</div>
	</header>

	{#if (!teacher && !loading) || data.packages.length || data.sessions.length || data.classes.length}
		<div class="filters">
			<Select label="Soal" placeholder={teacher ? 'Soal tanpa hasil' : undefined} options={options('Semua soal', data.packages)} bind:value={packageId} onchange={filterChanged} />
				<Select label="Jadwal ujian" options={options('Semua', data.sessions)} bind:value={sessionId} onchange={filterChanged} />
				<Select label="Kelas" ariaLabel="Kelas saat hasil dicatat" options={options('Semua', data.classes)} bind:value={classId} onchange={filterChanged} />
		</div>
	{/if}

	{#if loading}
		<Spinner label="Memuat analisis…" />
	{:else if loadError}
		<LoadIssue message={loadError} retry={loadAnalysis} />
	{:else if selectedItems.length === 0}
		<div class="panel">
			<EmptyState icon="analysis" title={teacher && packageId && !selectedPackage
				? 'Belum ada hasil untuk soal ini' : hasFilters ? 'Tidak ada hasil untuk pilihan ini'
					: teacher ? 'Belum ada hasil ujian yang selesai' : 'Belum ada hasil ujian'} />
		</div>
	{:else}
		<section class="panel summary" aria-label="Ringkasan jawaban">
			<div class="flex flex-wrap items-baseline justify-between gap-related">
				<h2 class="t-body font-semibold">{drill?.label ?? 'Ringkasan jawaban'}</h2>
				<p class="t-sm tabular text-[var(--text-secondary)]" role="status">
					{number.format(shown)}{shown !== items.length ? ' dari ' + number.format(items.length) : ''} soal · {number.format(total.total_attempts)} kali tampil
				</p>
			</div>
			{#if total.total_attempts > 0}
				<div class="strip" aria-hidden="true">
					{#each outcomes as outcome}
						<span style:background={outcome.color} style:flex-grow={total[outcome.key]}></span>
					{/each}
				</div>
				<dl>
					{#each outcomes as outcome}
						<div>
							<dt class="t-sm"><span style:background={outcome.color}></span>{outcome.label}</dt>
							<dd class="tabular">{number.format(total[outcome.key])}</dd>
						</div>
					{/each}
				</dl>
			{/if}
		</section>

		<section class="panel" aria-label="Rincian jawaban">
			<div class="views" bind:this={viewBar}>
				{#if drill}
					<button type="button" onclick={() => void switchDrill(null)}>
						<Icon name="arrow-left" size={16} /> Kembali ke {views[view].title.toLowerCase()}
					</button>
				{:else}
					{#each modes as mode}
						{#if mode === 'item' || mode === 'type' || mode === 'group' || selectedItems.some(q => q[mode]?.trim())}
							<button type="button" aria-pressed={mode === view && !opinions} onclick={() => { view = mode; opinionsOpen = false; }}>
								{views[mode].label}
							</button>
						{/if}
					{/each}
					{#if data.opinions?.length}<button type="button" aria-pressed={!!opinions} onclick={() => (opinionsOpen = true)}>Pendapat siswa</button>{/if}
				{/if}
			</div>
			{#if opinions}<OpinionResults items={opinions} several={new Set(opinions.map(o => o.soal_package_id)).size > 1} />{:else}
			{#if coverage}
				<div class="coverage t-sm tabular">
					<strong>{coverage.linked} dari {selectedItems.length} soal memiliki {active.title.toLowerCase()}</strong>
					<span>{coverage.shown} di antaranya tampil</span>
				</div>
			{/if}
			{#key current + ':' + packageId}
				<PageWindow items={rows} unit={active.unit} placeholder={active.search} searchText={searchRow} size={10}>
					{#snippet children(visible)}
						<table aria-label={active.title} class="t-sm tabular">
							<thead>
								<tr>
									<th scope="col">{active.title}</th>
									<th scope="col">Tampil</th>
									{#each outcomes as outcome}
										<th scope="col">{outcome.label}</th>
									{/each}
									<th scope="col">Rata-rata nilai</th>
								</tr>
							</thead>
							<tbody>
								{#each visible as row (row)}
									{@const first = row.items[0]!}
									{@const s = row.stats}
									{@const tp = current === 'tp' && first.tp ? tpCoverage.get(JSON.stringify([first.soal_package_id, first.tp.trim()])) : null}
									{@const advice = (current === 'material' || current === 'tp') && first[current]
										? evidenceFor(row.items, current) : null}
									<tr>
										<td>
											{#if current === 'item'}
												<p class="whitespace-pre-wrap">{row.label}</p>
												<p class="meta">
													{row.subtitle}{first.group_index > 0 ? ' · ' + groupLabel(first) : ''}{!packageId || first.session_id ? ' · ' + packageLabel(first, sessions) : ''}
												</p>
												{#if first.material}<p class="meta">Materi: {first.material}</p>{/if}
												{#if first.tp}<p class="meta">Tujuan: {first.tp}</p>{/if}
												{#if first.level}<p class="meta">Level: {tagLabel('level', first.level)}</p>{/if}
												{#if first.indicator}<p class="meta">Indikator: {first.indicator}</p>{/if}
												{#if first.difficulty}<p class="meta">Kesulitan menurut guru: {tagLabel('difficulty', first.difficulty)}</p>{/if}
												{#if first.solo}<p class="meta">Taksonomi SOLO: {tagLabel('solo', first.solo)}</p>{/if}
												{#if first.not_drawn_count != null && first.not_drawn_count > 0}
													<p class="meta">Tidak mendapat soal: {number.format(first.not_drawn_count)}</p>
												{/if}
												{#if first.choices?.length}
													<details>
														<summary>Pilihan yang tercatat</summary>
														<ul>
															{#each first.choices as choice}
																<li><span>{choice.text}</span><strong>{number.format(choice.count)}</strong></li>
															{/each}
														</ul>
													</details>
												{/if}
											{:else}
												<button class="drill" type="button" onclick={() => void switchDrill(row)}>
													{row.label}<Icon name="arrow-right" size={15} />
												</button>
												<p class="meta">
													{row.subtitle ? row.subtitle + ' · ' : ''}
													{#if tp}
														{tp.mapped_questions} soal punya kisi-kisi · {tp.observed_questions} sudah tampil · {tp.bank_complete ? 'Semua soal dihitung' : 'Soal yang belum tampil tidak dihitung'}
													{:else if coverage}
														{row.items.filter(q => q.total_attempts > 0).length} dari {row.items.length} soal tampil
													{:else}
														{number.format(row.items.length)} soal
													{/if}
												</p>
											{/if}
											{#if current === 'item' && (first.correction || first.can_correct || offered(first))}
												<div class="correct">
													{#if first.correction}<StatusBadge tone="warning">{first.correction === 'key' ? 'Kunci dikoreksi' : 'Dianggap benar'}</StatusBadge>{/if}
													{#if first.can_correct}<button type="button" class="drill" onclick={() => correcting = first}><Icon name="edit" size={15} />Koreksi nilai</button>{/if}
													{#if offered(first)}<button type="button" class="drill" disabled={!!deciding} onclick={() => void decide(first, 'change')}>Beri label {bandLabel(first.suggestion)} (perkiraan)</button>{/if}
												</div>
											{/if}
											{#if current === 'item'}
												{#each warningsFor(first) as warning}<p class="advice"><Icon name="alert" size={15} /> {warning}</p>{/each}
												{#if first.can_label && first.suggestion && first.difficulty}
													<div class="suggest">
														<p>Labelnya {bandLabel(first.difficulty)}, tetapi hasil {number.format(first.overall?.students ?? 0)} siswa menunjukkan {bandLabel(first.suggestion)}.</p>
														<div>
															<Button size="sm" variant="secondary" disabled={!!deciding} loading={deciding === first.question_id} onclick={() => void decide(first, 'change')}>Ubah menjadi {bandLabel(first.suggestion)}</Button>
															<Button size="sm" variant="ghost" disabled={!!deciding} onclick={() => void decide(first, 'keep')}>Biarkan {bandLabel(first.difficulty)}</Button>
														</div>
													</div>
												{:else if first.decision}
													<p class="meta">
														{first.decision.kept ? `Label tidak diubah menjadi ${bandLabel(first.decision.to)}` : first.decision.from ? `Label diubah dari ${bandLabel(first.decision.from)}` : 'Label diberi dari hasil ujian'} oleh {first.decision.by}, {formatDateTime(first.decision.at)}, dari {number.format(first.decision.students)} siswa.
														{#if first.can_label}<button type="button" class="drill" disabled={!!deciding} onclick={() => void decide(first, 'undo')}>Batalkan</button>{/if}
													</p>
												{/if}
											{/if}
											{#if advice}
												<p class="advice"><strong>{advice.label === 'Data belum cukup' ? '' : 'Saran: '}{advice.label}.</strong> {advice.reason}</p>
											{/if}
										</td>
										<td class="present"><span>Tampil</span>{number.format(s.total_attempts)}</td>
										{#each outcomes as outcome}
											<td><span>{outcome.label}</span>{s.total_attempts ? number.format(s[outcome.key]) : '—'}</td>
										{/each}
										<td class="rate">
											{#if current === 'item'}
												{@const reading = first.reading}
												{#if reading}
													<strong>{rate.format(reading.share)}%<span>{' '}rata-rata nilai</span></strong>
													{#if reading.band}<p class="band">{bandLabel(reading.band)}{reading.rough ? ' (perkiraan)' : ''}</p>{/if}
													{#if rate.format(reading.full) !== rate.format(reading.share)}<p class="meta">Benar penuh {rate.format(reading.full)}%</p>{/if}
												{:else}
													<span class="text-[var(--text-muted)]">{rateLabel(s)}</span>
												{/if}
												{#if noClassReason(first)}<p class="meta">{noClassReason(first)}</p>{/if}
												{#if first.overall && first.overall.students > (reading?.students ?? 0)}
													<p class="meta">Semua kelas: {rate.format(first.overall.share)}% dari {number.format(first.overall.students)} siswa{first.overall.band ? ', ' + bandLabel(first.overall.band) : ''}</p>
												{/if}
												{#if first.power}<p class="meta">Daya beda {powerLabel[first.power.label]}{first.power.label === 'unclear' ? '' : ` (${decimal.format(first.power.value)})`}</p>{/if}
											{:else}
												{@const mean = meanShare(row.items)}
												{#if mean !== null}<strong>{rate.format(mean)}%<span>{' '}rata-rata nilai</span></strong>
												{:else}<span class="text-[var(--text-muted)]">{rateLabel(s)}</span>{/if}
											{/if}
										</td>
									</tr>
								{/each}
							</tbody>
						</table>
					{/snippet}
				</PageWindow>
			{/key}
			{#if data.no_overall}<p class="legend t-sm">Jawaban semua kelas terlalu banyak untuk dihitung sekaligus. Karena itu daya beda, saran label, dan angka semua kelas tidak ditampilkan.</p>{/if}
			{#if current === 'item'}
				<p class="legend t-sm">Mudah: rata-rata nilai di atas 70%. Sedang: di atas 30% sampai 70%. Sukar: sampai 30%. Yang dihitung adalah percobaan pertama siswa. Daya beda menunjukkan apakah siswa yang nilainya tinggi juga lebih sering benar di soal itu.</p>
			{/if}
			{/if}
		</section>
	{/if}
</div>

{#if correcting}
	<CorrectScore path={correctionPath(correcting)} onclose={closeCorrection} />
{:else if choosingPackage}
	<Modal open title="Pilih soal untuk kisi-kisi" onclose={() => (choosingPackage = false)}>
		<PageWindow items={data.packages} unit="soal" placeholder="Cari soal" searchText={p => p.name} size={8}>
			{#snippet children(visible)}
				{#each visible as pkg}
					<button type="button" class="flex w-full items-center justify-between gap-3 border-b border-[var(--border-default)] p-3 text-left break-all hover:bg-[var(--bg-subtle)]"
						onclick={() => { target = pkg; choosingPackage = false; }}>
						{pkg.name}<Icon name="arrow-right" size={16} />
					</button>
				{/each}
			{/snippet}
		</PageWindow>
	</Modal>
{:else if target}
	<BlueprintDialog packageId={target.id} name={target.name} onclose={closeBlueprint} />
{/if}

<style>
	.analysis {
		display: grid;
		grid-template-columns: minmax(0,1fr);
		gap: var(--spacing-group);
		container-type: inline-size;
		--field-label-gap: var(--spacing-label);
			}
	.filters { display: grid; grid-template-columns: minmax(0, 5fr) minmax(0, 5fr) minmax(0, 3fr); gap: var(--spacing-compact); }
	.teacher .filters { padding: var(--spacing-field) var(--spacing-group); border: 1px solid var(--border-default); background: var(--bg-surface); border-radius: .75rem; }
	.teacher .views { scroll-margin-top: 4rem; }
	.panel { border: 1px solid var(--border-default); border-radius: .875rem; background: var(--bg-surface); box-shadow: var(--shadow-card); }
	.summary { padding: var(--spacing-field) var(--spacing-group); }
	.strip { display: flex; margin-block: var(--spacing-compact); height: var(--spacing-related); border-radius: .25rem; overflow: hidden; }
	dl { display: grid; grid-template-columns: repeat(5,minmax(0,1fr)); gap: var(--spacing-related); }
	dt { display: flex; align-items: center; gap: var(--spacing-related); color: var(--text-secondary); }
	dt span { width: .5rem; height: .5rem; flex: none; border-radius: 2px; }
	dd { white-space: nowrap; font: 700 1.25rem/1.45 var(--font-display); padding-inline-start: var(--spacing-field); }
	.coverage { display: flex; flex-wrap: wrap; justify-content: space-between; gap: var(--spacing-related); padding: var(--spacing-compact) var(--spacing-field); background: var(--bg-subtle); color: var(--text-secondary); }
	.correct { display: flex; flex-wrap: wrap; align-items: center; gap: var(--spacing-related) var(--spacing-compact); margin-top: var(--spacing-label); min-height: 2.25rem; }
	.advice { margin-top: var(--spacing-related); font-weight: 400; color: var(--text-secondary); }
	.advice :global(svg) { display: inline; vertical-align: -2px; color: var(--status-warning); }
	.suggest { display: grid; gap: var(--spacing-related); margin-top: var(--spacing-related); border-radius: .5rem; background: var(--bg-subtle); padding: var(--spacing-related) var(--spacing-compact); font-weight: 400; }
	.suggest div { display: flex; flex-wrap: wrap; gap: var(--spacing-related); }
	.meta .drill { min-height: 1.5rem; }
	.band { font-weight: 600; }
	.legend { border-top: 1px solid var(--border-default); padding: var(--spacing-compact) var(--spacing-field); color: var(--text-muted); }
	.advice strong { font-weight: 600; }
	.views { display: flex; flex-wrap: wrap; row-gap: 0; column-gap: var(--spacing-group); padding-inline: var(--spacing-field); border-bottom: 1px solid var(--border-default); scroll-margin-top: 5rem; }
	.views button, .drill {
		display: inline-flex; align-items: center; gap: var(--spacing-related);
		font-size: var(--text-sm); font-weight: 600; text-align: left;
	}
	.views button { color: var(--text-muted); min-height: 3rem; border-bottom: 3px solid transparent; padding-block: var(--spacing-related); }
	.views button[aria-pressed=true], .views button:hover { color: var(--accent); border-color: currentColor; }
	.drill, summary { color: var(--accent); }
	.drill { max-width: 100%; }
	.drill :global(svg) { flex-shrink: 0; }
	.drill:hover, summary:hover { text-decoration: underline; }
	summary { cursor: pointer; width: fit-content; min-height: 1.5rem; padding-top: var(--spacing-related); }
	ul { display: grid; gap: var(--spacing-related); margin-top: var(--spacing-related); font-weight: 400; }
	li { display: flex; gap: var(--spacing-related); justify-content: space-between; }
	table { border-collapse: collapse; width: 100%; text-align: right; }
	.analysis tbody td, .summary { overflow-wrap: anywhere; }
	th, td { padding-block: var(--spacing-field); vertical-align: top; }
	th { vertical-align: middle; padding-block: var(--spacing-compact); }
	th:first-child, td:first-child { text-align: left; width: 38%; }
	th:last-child, td:last-child { width: 20%; }
	tr + tr, tbody { border-top: 1px solid var(--border-default); }
	.meta { margin-top: var(--spacing-label); color: var(--text-muted); font-weight: 400; }
	.rate strong { color: var(--accent); }
	td:not(.rate) > span, .rate strong span { display: none; }
	@container (max-width: 52rem) {
		table, tbody { display: block; }
		thead { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); }
		.analysis tbody tr { display: grid; grid-template-columns: minmax(0,1fr) minmax(0,1fr); gap: var(--spacing-related) var(--spacing-group); padding: var(--spacing-field); }
		.analysis tbody td, .analysis tbody td:first-child, .analysis tbody td:last-child { display: flex; justify-content: space-between; gap: var(--spacing-label); padding: 0; width: auto; text-align: left; }
		.analysis tbody td:first-child { display: block; grid-column: 1/-1; padding-bottom: var(--spacing-related); }
		.analysis tbody td:not(:first-child) { overflow-wrap: normal; }
		.analysis tbody td.rate { grid-column: 1/-1; display: block; }
		td:not(.rate) > span, .rate strong span { display: inline; color: var(--text-muted); }
		.rate strong span { color: inherit; }
	}
	@container (max-width: 42rem) {
		.filters { grid-template-columns: repeat(2,minmax(0,1fr)); }
		.filters :global(> :first-child) { grid-column: 1/-1; }
		.summary, .teacher .filters { padding: var(--spacing-field); }
		dl { grid-template-columns: 1fr 1fr; gap: var(--spacing-related) var(--spacing-field); }
		dl div { display: flex; align-items: center; justify-content: space-between; gap: var(--spacing-label); }
		dd { font: 650 var(--text-sm)/1.45 var(--font-sans); padding-inline-start: 0; }
		.views { column-gap: var(--spacing-field); }
		.views button { min-height: 2.75rem; }
	}
	@container (max-width: 21rem) {
		.views { column-gap: var(--spacing-compact); padding-inline: var(--spacing-compact); }
		.views button { font-size: var(--text-dense); }
	}
</style>
