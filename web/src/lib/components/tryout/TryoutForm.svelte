<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { apiRequest } from '#lib/api/client.js';
	import { loadSchoolTimezone } from '#lib/api/school.js';
	import { toastState } from '#lib/stores/toast.svelte.js';
	import { getErrorMessage } from '#lib/utils/errors.js';
	import { localInputToRFC3339, schoolZoneLabel, toLocalDateTimeInput, type SchoolTimezone } from '#lib/utils/format.js';
	import { ENTRY_SLACK, MAX_MINUTES, MIN_MINUTES, readMinutes } from '#lib/utils/quiz.js';
	import { describeFacts, suggestMinutes, type PackageFacts } from '#lib/utils/packageFacts.js';
	import { arrange, chain, needsCopy, nextStart, overlaps, packageOptions, partWord, UTBK_SECTIONS, utbkRows, withSections, type PartRow, type TryoutBook, type TryoutOptions } from '#lib/utils/tryout.js';
	import ScreenChoice from '#lib/components/exam/ScreenChoice.svelte';
	import LoadIssue from '#lib/components/admin/LoadIssue.svelte';
	import Button from '#lib/components/ui/Button.svelte';
	import EmptyState from '#lib/components/ui/EmptyState.svelte';
	import Icon from '#lib/components/ui/Icon.svelte';
	import Input from '#lib/components/ui/Input.svelte';
	import LinkButton from '#lib/components/ui/LinkButton.svelte';
	import PageHead from '#lib/components/ui/PageHead.svelte';
	import SegmentedControl from '#lib/components/ui/SegmentedControl.svelte';
	import Select from '#lib/components/ui/Select.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';
	import SubjectMark from '#lib/components/ui/SubjectMark.svelte';

	/** 0 makes a new tryout. */
	const { id }: { id: number } = $props();
	const back = $derived(id ? `/admin/tryouts?id=${id}` : '/admin/tryouts');

	let options = $state.raw<TryoutOptions>();
	let zone = $state<SchoolTimezone>('Asia/Jakarta');
	let loadError = $state('');
	let name = $state('');
	let classes = $state<number[]>([]);
	let rows = $state<PartRow[]>([]);
	let locked = $state<number[]>([]);
	let form = $state<'subjects' | 'sequence'>('subjects');
	let start = $state('');
	let gap = $state('1');
	let saving = $state(false);
	let issue = $state('');
	let nextKey = 1;

	const sequential = $derived(form === 'sequence');
	const word = $derived(partWord(sequential));
	const begun = $derived(rows.some((row) => row.begun));
	const gapMinutes = $derived(/^\d{1,2}$/.test(gap.trim()) && Number(gap) <= 60 ? Number(gap) : null);
	const times = $derived(sequential ? chain(rows, start, gapMinutes ?? 0) : []);
	const clash = $derived(sequential ? new Map<number, PartRow>() : overlaps(rows, ENTRY_SLACK));
	const subjectName = (subject: number) => options?.subjects.find((s) => s.id === subject)?.name ?? '';
	const complete = (row: PartRow) => Boolean(row.begun || (row.subject_id && row.package_id && (sequential || row.start) && readMinutes(row.minutes) !== null));
	const ready = $derived(Boolean(name.trim() && classes.length && rows.length && rows.every(complete) && clash.size === 0 && (!sequential || (gapMinutes !== null && (begun || start)))));

	function blank(): PartRow {
		const last = rows.at(-1);
		const elective = last?.elective ?? false;
		const tomorrow = toLocalDateTimeInput(new Date(Date.now() + 86_400_000).toISOString(), zone).slice(0, 10);
		return {
			key: nextKey++, session_id: 0, subject_id: 0, package_id: 0, elective, begun: false, screen: last?.screen ?? 'cbt', animate: last?.animate ?? false,
			minutes: sequential ? '20' : last?.minutes ?? '90', start: nextStart(rows, elective, ENTRY_SLACK) ?? `${tomorrow}T07:30`
		};
	}

	/** What was filled in stays; only an untouched form gets the sections of the UTBK. */
	function shape(): void {
		const untouched = rows.every((row) => !row.package_id && !row.session_id);
		if (sequential) {
			start ||= rows[0]?.start ?? '';
			if (untouched && options) rows = utbkRows(options.subjects, () => nextKey++);
			for (const row of rows) row.elective = false;
		} else if (untouched) {
			rows = [];
			rows = [blank()];
		} else rows = arrange(rows.map((row, i) => (i ? row : { ...row, start: start || row.start })), ENTRY_SLACK);
	}

	function move(i: number, by: number): void {
		const next = [...rows];
		[next[i], next[i + by]] = [next[i + by]!, next[i]!];
		rows = next;
	}

	async function load(): Promise<void> {
		loadError = '';
		try {
			const [choices, loadedZone, book] = await Promise.all([
				apiRequest<TryoutOptions>('/admin/tryouts/options'), loadSchoolTimezone(),
				id ? apiRequest<TryoutBook>(`/admin/tryouts/${id}`) : null
			]);
			zone = loadedZone;
			if (book) {
				const { tryout } = book.data;
				name = tryout.name;
				form = tryout.sequential ? 'sequence' : 'subjects';
				gap = String(tryout.gap_minutes);
				start = tryout.parts[0] ? toLocalDateTimeInput(tryout.parts[0].start_at, zone) : '';
				classes = tryout.classes.map((c) => c.id);
				locked = tryout.parts.some((p) => p.begun) ? [...classes] : [];
				rows = tryout.parts.map((p) => ({
					key: nextKey++, session_id: p.session_id, subject_id: p.subject_id, package_id: p.package_id, elective: p.elective, begun: p.begun, screen: p.screen ?? 'cbt', animate: p.animate ?? false,
					minutes: String(p.minutes), start: toLocalDateTimeInput(p.start_at, zone), end: p.begun ? toLocalDateTimeInput(p.end_at, zone) : undefined
				}));
			} else rows = [blank()];
			options = { ...choices.data, subjects: withSections(choices.data.subjects) };
		} catch (e) { loadError = getErrorMessage(e, 'Formulir tryout belum dapat dimuat.'); }
	}

	function factsOf(id: number): PackageFacts | undefined {
		const pkg = options?.packages.find((p) => p.id === id);
		return pkg && { questions: pkg.questions ?? 0, perStudent: pkg.questions_per_student ?? 0, minutes: pkg.minutes ?? 0 };
	}

	const crafterOf = (row: PartRow) => options?.packages.find((p) => p.id === row.package_id && p.crafter);

	function pickPackage(row: PartRow): void {
		// The time of a section comes from the exam it imitates, not from iSpring.
		if (sequential && readMinutes(row.minutes) !== null) return;
		row.minutes = suggestMinutes(factsOf(row.package_id), row.minutes, MIN_MINUTES, MAX_MINUTES);
	}

	/** The only questions of a subject need no choosing. */
	function pickSubject(row: PartRow): void {
		if (!options) return;
		const usable = packageOptions(options, row.subject_id, classes, sequential).filter((p) => !p.disabled);
		const own = usable.filter((p) => options?.packages.some((o) => o.id === p.value && o.subject_id === row.subject_id));
		row.package_id = own.length === 1 ? own[0]!.value : !sequential && usable.length === 1 ? usable[0]!.value : sequential ? row.package_id : 0;
		pickPackage(row);
	}

	async function save(e: SubmitEvent): Promise<void> {
		e.preventDefault();
		if (!ready || saving) return;
		saving = true;
		issue = '';
		try {
			const { data } = await apiRequest<{ id: number }>(id ? `/admin/tryouts/${id}` : '/admin/tryouts', {
				method: id ? 'PUT' : 'POST',
				body: {
					name: name.trim(), class_ids: classes, sequential,
					...(sequential && { start_at: localInputToRFC3339(start, zone), gap_minutes: gapMinutes }),
					parts: rows.map((row) => ({
						session_id: row.session_id, package_id: row.package_id,
						...(row.subject_id > 0 ? { subject_id: row.subject_id } : { subject_name: subjectName(row.subject_id) }),
						...(!sequential && { start_at: localInputToRFC3339(row.start, zone) }), minutes: Number(row.minutes), elective: row.elective,
						...(crafterOf(row) && { screen: row.screen, animate: row.animate })
					}))
				}
			});
			toastState.success(id ? 'Perubahan disimpan.' : 'Tryout dibuat.');
			await goto(`/admin/tryouts?id=${data.id}`, { replaceState: true });
		} catch (err) { issue = getErrorMessage(err, 'Tryout belum tersimpan. Coba lagi.'); }
		finally { saving = false; }
	}

	onMount(() => void load());
</script>

<div class="grid grid-cols-1 gap-6">
	<PageHead title={id ? 'Ubah tryout' : 'Buat tryout'}>
		<LinkButton variant="secondary" href={back}><Icon name="arrow-left" size={16} />Kembali</LinkButton>
	</PageHead>

	{#if loadError}
		<section class="card overflow-hidden"><LoadIssue message={loadError} retry={load} /></section>
	{:else if !options}
		<section class="card"><Spinner label="Menyiapkan formulir…" /></section>
	{:else if !options.classes.length || !options.packages.length}
		<section class="card px-field">
			<EmptyState icon="question" title={options.classes.length ? 'Belum ada soal' : 'Belum ada kelas'}
				description={options.classes.length ? 'Unggah soal lebih dulu, atau minta guru mengunggahnya di menu Mengajar.' : 'Tambahkan kelas dan siswanya lebih dulu.'}>
				{#snippet action()}<LinkButton href={options?.classes.length ? '/admin/soal-packages' : '/admin/classes'}>{options?.classes.length ? 'Buka menu Soal' : 'Buka menu Kelas'}</LinkButton>{/snippet}
			</EmptyState>
		</section>
	{:else}
		<form class="grid grid-cols-1 gap-6" onsubmit={save}>
			<section class="card p-5 sm:p-6">
				<div class="max-w-md"><Input label="Nama tryout" hint="Nama ini terlihat oleh siswa." placeholder="Contoh: Tryout 1 Kelas XII" bind:value={name} maxlength={80} required disabled={saving} /></div>
				<div class="mt-5">
					<p class="t-sm mb-1.5 font-medium text-[var(--text-secondary)]">Bentuk tryout</p>
					{#if begun}<p class="t-body">{sequential ? 'Bagian berurutan, seperti UTBK' : 'Per mapel, seperti TKA'}</p>
					{:else}<SegmentedControl ariaLabel="Bentuk tryout" options={[{ value: 'subjects', label: 'Per mapel' }, { value: 'sequence', label: 'Berurutan (UTBK)' }]} bind:value={form} onchange={shape} />{/if}
					<p class="t-sm mt-1.5 text-[var(--text-muted)]">{sequential ? 'Siswa memulai sekali. Bagian berikutnya terbuka sendiri begitu waktu bagian sebelumnya habis.' : 'Setiap mapel punya jam mulainya sendiri, boleh di hari yang berbeda.'}</p>
				</div>
				<fieldset class="mt-5 min-w-0" disabled={saving}>
					<legend class="t-sm mb-1.5 font-medium text-[var(--text-secondary)]">Kelas peserta</legend>
					<div class="picks">
						{#each options.classes as c (c.id)}
							<label class="choice" class:chosen={classes.includes(c.id)}>
								<input type="checkbox" value={c.id} bind:group={classes} disabled={locked.includes(c.id)} />{c.name}
							</label>
						{/each}
					</div>
				</fieldset>
			</section>

			<section class="card" aria-labelledby="parts-title">
				<div class="title">
					<div class="min-w-0">
						<h2 id="parts-title" class="card-title">{sequential ? 'Bagian dan waktu' : 'Mapel dan jadwal'}</h2>
						<p class="t-sm mt-0.5 text-[var(--text-muted)]">{#if sequential}Susunan awalnya mengikuti {UTBK_SECTIONS.length} subtes UTBK 2027. Urutan, waktu, dan bagiannya boleh diubah.{:else}Semua mapel memakai satu token. Setiap mapel dibuka {ENTRY_SLACK} menit lebih lama untuk siswa yang terlambat masuk.{/if}</p>
					</div>
					{#if !sequential && rows.filter((row) => !row.begun).length > 1}
						<Button size="sm" variant="secondary" disabled={saving} onclick={() => (rows = arrange(rows, ENTRY_SLACK))}><Icon name="clock" size={16} />Urutkan jam otomatis</Button>
					{/if}
				</div>
				{#if sequential}
					<div class="clock">
						{#if !begun}<Input label={`Tryout dimulai (${schoolZoneLabel(zone)})`} type="datetime-local" bind:value={start} required disabled={saving} />{/if}
						<Input label="Jeda antarbagian (menit)" type="text" inputmode="numeric" maxlength={2} bind:value={gap} required disabled={saving} aria-invalid={gapMinutes === null ? 'true' : undefined} />
						{#if times.at(-1)}<p class="t-body"><span class="t-sm block text-[var(--text-muted)]">Selesai</span><strong class="tabular font-semibold">{times.at(-1)?.end.slice(11).replace(':', '.')} {schoolZoneLabel(zone)}</strong></p>{/if}
					</div>
				{/if}
				<ol>
					{#each rows as row, i (row.key)}
						{@const other = clash.get(row.key)}
						{@const facts = row.begun ? '' : describeFacts(factsOf(row.package_id))}
						{@const crafter = row.begun ? undefined : crafterOf(row)}
						{@const label = subjectName(row.subject_id) || `${sequential ? 'Bagian' : 'Mapel'} ${i + 1}`}
						<li class="part">
							{#if row.begun}
								<div class="fixed">
									<SubjectMark name={label} />
									<div class="min-w-0">
										<p class="t-body font-semibold">{label}</p>
										<p class="t-sm text-[var(--text-muted)]">Sudah dimulai, jadi jadwal dan soalnya tidak bisa diubah.</p>
									</div>
								</div>
							{:else}
								<div class="fields" class:in-line={sequential}>
									<div class="subject"><Select label={sequential ? `Bagian ${i + 1}` : 'Mapel'} placeholder={`Pilih ${word}`} bind:value={row.subject_id} disabled={saving} onchange={() => pickSubject(row)}
										options={options.subjects.filter((s) => s.id === row.subject_id || !rows.some((o) => o.subject_id === s.id)).map((s) => ({ value: s.id, label: s.name }))} /></div>
									<div class="questions"><Select label="Soal" placeholder={row.subject_id ? 'Pilih soal' : `Pilih ${word} dulu`} bind:value={row.package_id} disabled={saving || !row.subject_id} onchange={() => pickPackage(row)}
										options={packageOptions(options, row.subject_id, classes, sequential, row.package_id)} /></div>
									{#if !sequential}<div class="start"><Input label={`Mulai (${schoolZoneLabel(zone)})`} type="datetime-local" bind:value={row.start} required disabled={saving} /></div>{/if}
									<div class="minutes"><Input label="Lama (menit)" type="text" inputmode="numeric" maxlength={3} bind:value={row.minutes} required disabled={saving}
										aria-invalid={row.minutes && readMinutes(row.minutes) === null ? 'true' : undefined} /></div>
									<div class="foot">
										{#if sequential}
											<span class="t-sm tabular text-[var(--text-secondary)]">{times[i] ? `${times[i].start.slice(11).replace(':', '.')} – ${times[i].end.slice(11).replace(':', '.')}` : ''}</span>
											<span class="ml-auto flex">
												<Button size="sm" variant="ghost" aria-label={`Naikkan ${label}`} disabled={saving || i === 0 || rows[i - 1]?.begun} onclick={() => move(i, -1)}><Icon name="chevron-up" size={16} /></Button>
												<Button size="sm" variant="ghost" aria-label={`Turunkan ${label}`} disabled={saving || i === rows.length - 1} onclick={() => move(i, 1)}><Icon name="chevron-down" size={16} /></Button>
											</span>
										{:else}<label class="elective"><input type="checkbox" bind:checked={row.elective} disabled={saving} /><span>Mapel pilihan</span></label>{/if}
										<Button size="sm" variant="ghost" aria-label={`Hapus ${label}`} disabled={saving || rows.length === 1} onclick={() => (rows = rows.filter((r) => r.key !== row.key))}><Icon name="trash" size={16} />Hapus</Button>
									</div>
								</div>
								{#if facts}<p class="facts">{facts}</p>{/if}
								{#if crafter}<div class="screen"><ScreenChoice bind:screen={row.screen} bind:animate={row.animate} path={`/admin/teaching/packages/${crafter.id}`} name={crafter.name} title={`Tampilan soal ${label}`} disabled={saving} /></div>{/if}
								{#if sequential && needsCopy(options.packages.find((p) => p.id === row.package_id), row.subject_id, classes)}
									<p class="facts">Aplikasi membuat salinan soal ini untuk {label}. Soal gurunya tidak berubah.</p>
								{/if}
								{#if other}
									<p class="issue" role="alert">Waktunya berimpit dengan {subjectName(other.subject_id) || 'mapel lain'}. Undurkan jam mulainya.</p>
								{:else if row.minutes && readMinutes(row.minutes) === null}
									<p class="issue" role="alert">Lama mengerjakan diisi antara {MIN_MINUTES} dan {MAX_MINUTES} menit.</p>
								{/if}
							{/if}
						</li>
					{/each}
				</ol>
				<div class="add"><Button variant="secondary" disabled={saving || rows.length >= options.subjects.length} onclick={() => (rows = [...rows, blank()])}><Icon name="plus" size={16} />Tambah {word}</Button></div>
			</section>

			{#if rows.some((row) => row.elective)}
				<p class="note">Mapel pilihan hanya muncul untuk siswa yang memilihnya. Atur pilihan setiap siswa di <a class="font-semibold underline underline-offset-2" href="/admin/tryouts/electives">Mapel pilihan siswa</a>, boleh sebelum atau sesudah tryout dibuat. Dua mapel pilihan boleh berjalan di jam yang sama.</p>
			{/if}
			{#if issue}<p role="alert" class="t-body font-medium text-[var(--status-danger)]">{issue}</p>{/if}
			<div class="flex flex-wrap justify-end gap-2">
				<LinkButton variant="secondary" href={back}>Batal</LinkButton>
				<Button type="submit" disabled={!ready} loading={saving}>{id ? 'Simpan perubahan' : 'Buat tryout'}</Button>
			</div>
		</form>
	{/if}
</div>

<style>
	.picks { display: flex; flex-wrap: wrap; gap: .5rem; }
	.choice { display: inline-flex; align-items: center; gap: .5rem; min-height: 2.5rem; padding: .375rem .75rem; border: 1px solid var(--border-control); border-radius: .625rem; cursor: pointer; font-size: var(--text-sm); font-weight: 500; color: var(--text-secondary); }
	.choice input, .elective input { width: 1rem; height: 1rem; flex-shrink: 0; accent-color: var(--accent); }
	.chosen { border-color: var(--accent); background: var(--accent-soft); color: var(--accent); }
	.title { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: .75rem 1.5rem; padding: 1.125rem 1.25rem; }
	.part { padding: 1rem 1.25rem; border-top: 1px solid var(--border-default); }
	.fixed { display: flex; align-items: center; gap: .875rem; }
	.fields { display: grid; grid-template-columns: minmax(0, 1fr) 7rem; gap: .875rem; align-items: end; }
	.subject, .questions, .foot { grid-column: 1 / -1; }
	.foot { display: flex; align-items: center; justify-content: space-between; gap: .5rem; min-height: 2.75rem; }
	.elective { display: inline-flex; align-items: center; gap: .5rem; min-height: 2.75rem; cursor: pointer; font-size: var(--text-sm); font-weight: 500; }
	.clock { display: flex; flex-wrap: wrap; align-items: end; gap: .875rem 1.25rem; padding: 0 1.25rem 1.125rem; }
	.clock > :global(*) { flex: 0 1 13.5rem; }
	.facts { margin-top: .625rem; font-size: var(--text-sm); color: var(--text-secondary); }
	.screen { margin-top: .875rem; }
	.issue { margin-top: .625rem; font-size: var(--text-sm); font-weight: 500; color: var(--status-danger); }
	.add { padding: 1rem 1.25rem; border-top: 1px solid var(--border-default); }
	.note { padding: .875rem 1.125rem; border-radius: .75rem; font-size: var(--text-sm); background: var(--accent-soft); }
	.note a { color: var(--accent); }
	@media (pointer: coarse) { .choice { min-height: 2.75rem; } }
	@media (min-width: 40rem) {
		.fields { grid-template-columns: minmax(0, 1fr) minmax(0, 1fr) minmax(0, 1fr) 7rem; }
		.subject { grid-column: span 2; }
		.questions { grid-column: span 2; }
		.start { grid-column: span 2; }
		.foot { grid-column: auto; }
		.minutes { grid-column: 3; }
	}
	@media (min-width: 80rem) {
		.fields { grid-template-columns: minmax(0, 1fr) minmax(0, 1.3fr) 13.5rem 6.5rem 14.5rem; }
		.subject, .questions, .start, .minutes, .foot { grid-column: auto; }
		.in-line { grid-template-columns: minmax(0, 1fr) minmax(0, 1.3fr) 6.5rem 17.5rem; }
	}
</style>
