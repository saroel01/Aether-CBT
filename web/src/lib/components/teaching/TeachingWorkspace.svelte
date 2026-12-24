<script lang="ts">
	import { onMount, tick } from 'svelte';
	import { goto, snapshot } from '$app/navigation';
	import type { Teacher } from '#lib/types/staffing.js';
	import { apiRequest } from '#lib/api/client.js';
	import { toastState } from '#lib/stores/toast.svelte.js';
	import { getErrorMessage } from '#lib/utils/errors.js';
	import { formatDateTime } from '#lib/utils/format.js';
	import { blueprintReminder, buildGroups, classChoices, copyTargets, detachedTeachingPackages, termLabel, type Assignment, type ClassChoice, type Group, type GroupPackage, type TeacherPackage } from '#lib/utils/teaching.js';
	import BlueprintDialog from '#lib/components/admin/BlueprintDialog.svelte';
	import BlueprintDownload from '#lib/components/admin/BlueprintDownload.svelte';
	import LoadIssue from '#lib/components/admin/LoadIssue.svelte';
	import PageWindow from '#lib/components/admin/PageWindow.svelte';
	import Button from '#lib/components/ui/Button.svelte';
	import ConfirmDialog from '#lib/components/ui/ConfirmDialog.svelte';
	import EmptyState from '#lib/components/ui/EmptyState.svelte';
	import Icon from '#lib/components/ui/Icon.svelte';
	import PageHead from '#lib/components/ui/PageHead.svelte';
	import SubjectMark from '#lib/components/ui/SubjectMark.svelte';
	import LinkButton from '#lib/components/ui/LinkButton.svelte';
	import Modal from '#lib/components/ui/Modal.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';
	import AssignTeacher from './AssignTeacher.svelte';
	import UploadPackage, { type UploadResult } from './UploadPackage.svelte';
	import StatusBadge from '#lib/components/ui/StatusBadge.svelte';
	import { checkStatus } from '#lib/utils/packageCheck.js';
	import PackageInspection from './PackageInspection.svelte';
	import RowMenu, { type RowAction } from '#lib/components/ui/RowMenu.svelte';
	import HoldQuiz from '#lib/components/quiz/HoldQuiz.svelte';
	import { quizChoice, type QuizChoice } from '#lib/utils/quiz.js';
	import AddClasses from './AddClasses.svelte';
	import CopyPackage from './CopyPackage.svelte';
	import PackageHistory from './PackageHistory.svelte';
	import PackageQuestions from './PackageQuestions.svelte';
	import ReplacePackage from './ReplacePackage.svelte';

	const { admin = false }: { admin?: boolean } = $props();
	const packageBase = $derived(admin ? '/admin/teaching/packages' : '/teacher/teaching/packages');
	const assignmentBase = $derived(admin ? '/admin/teaching/assignments' : '/teacher/teaching/assignments');
	let loading = $state(true);
	let issue = $state('');
	let teachers = $state.raw<Teacher[]>([]);
	let sequence = 0;
	let assignments = $state.raw<Assignment[]>([]);
	let packages = $state.raw<TeacherPackage[]>([]);
	/** Classes a soal may cover, including those of colleagues. */
	let team = $state.raw<Assignment[]>([]);
	const groups = $derived(buildGroups(assignments, packages));
	const detached = $derived(admin ? detachedTeachingPackages(groups, packages) : []);
	let assigning = $state(false);
	let managing = $state.raw<Group>();
	let removing = $state.raw<Assignment>();
	let revoking = $state(false);
	let upload = $state.raw<Group>();
	let inspecting = $state.raw<Pick<TeacherPackage, 'id' | 'nama'>>();
	let blueprint = $state.raw<{id:number; nama:string}>();
	let reading = $state.raw<TeacherPackage>();
	let replacing = $state.raw<TeacherPackage>();
	let history = $state.raw<TeacherPackage>();
	let extending = $state.raw<{ pkg: TeacherPackage; choices: ClassChoice[] }>();
	let copying = $state.raw<{ pkg: TeacherPackage; targets: Group[] }>();
	let holding = $state.raw<QuizChoice>();
	let uploaded = $state(false);
	let workspace: HTMLDivElement;
	const pageSize = 8;
	let lastPackage = 0;
	let returning = $state(0);
	const returnIndex = $derived(returning ? groups.findIndex(g => g.packages.some(p => p.id === returning)) : -1);

	// Keep only the origin ID. Reload current assignments and permissions on Back.
	snapshot({
		id: 'teaching-package',
		capture: () => lastPackage,
		restore: id => { returning = id; }
	});

	// A refresh makes the list inert and can replace the original trigger.
	async function returnToPackage(id: number) {
		await load();
		await tick();
		if (admin || !workspace?.isConnected || loading || blueprint || upload) return;
		const button = workspace.querySelector<HTMLElement>('[data-package-id="' + id + '"]');
		(button ?? workspace.querySelector('h1'))?.focus();
	}

	function closeBlueprint(changed: boolean) {
		const id = blueprint?.id;
		blueprint = undefined;
		if (id) void returnToPackage(id);
	}

	async function load() {
		const ticket = ++sequence;
		loading = true;
		issue = '';
		try {
			const [jobs, list, accounts, colleagues] = await Promise.all([
				apiRequest<Assignment[]>(assignmentBase), apiRequest<TeacherPackage[]>(packageBase),
				admin ? apiRequest<Teacher[]>('/admin/teachers') : null,
				admin ? null : apiRequest<Assignment[]>('/teacher/teaching/team')
			]);
			if (ticket !== sequence) return;
			teachers = (accounts?.data ?? []).filter(t => t.active);
			const handles = new Map(teachers.map(t => [t.id, t.username]));
			assignments = (jobs.data ?? []).map(job => admin && handles.has(job.teacher_id)
				? { ...job, teacher_name: job.teacher_name + ' · ' + handles.get(job.teacher_id) } : job);
			packages = list.data ?? [];
			team = colleagues ? colleagues.data ?? [] : assignments;
		} catch (e) {
			if (ticket !== sequence) return;
			assignments = [];
			packages = [];
			issue = getErrorMessage(e);
		} finally { if (ticket === sequence) loading = false; }
	}

	async function revoke() {
		if (!admin || !removing || revoking) return;
		revoking = true;
		try {
			await apiRequest(assignmentBase + '/' + removing.id, { method: 'DELETE' });
			managing = undefined;
			toastState.success('Tugas mengajar dicabut.');
			await load();
		} catch (e) { toastState.error(getErrorMessage(e)); }
		finally { removing = undefined; revoking = false; }
	}

	function closeInspection() {
		const id = uploaded ? inspecting?.id : undefined;
		inspecting = undefined;
		uploaded = false;
		// The upload dialog that led here is gone, so focus goes to the new package.
		if (id) void returnToPackage(id);
	}

	function saved(pkg: UploadResult) {
		upload = undefined;
		// The result of the check also confirms that the package was stored.
		inspecting = pkg;
		uploaded = true;
		void load();
	}

	function fillBlueprint() {
		blueprint = inspecting;
		inspecting = undefined;
		uploaded = false;
	}

	function closeReplacement(current?: { id: number; suggested: number }) {
		const name = replacing?.nama ?? '';
		replacing = undefined;
		void load();
		if (!current) return;
		toastState.success('Soal sudah diganti.');
		// Go straight to what needs a teacher's eye.
		if (current.suggested) blueprint = { id: current.id, nama: name };
	}

	function moreClasses(group: Group, pkg: TeacherPackage): ClassChoice[] {
		const covered = new Set((pkg.classes ?? []).map(c => c.class_id));
		const grades = new Set((pkg.classes ?? []).map(c => c.grade));
		return classChoices(group, team).filter(c => !covered.has(c.class_id) && !!c.grade && grades.size === 1 && grades.has(c.grade));
	}

	function actions(group: Group, pkg: GroupPackage): RowAction[] {
		const list: RowAction[] = [];
		if (!pkg.viewer) {
			list.push({ label: 'Periksa soal', icon: 'inspect', onselect: () => inspecting = pkg });
			if (!pkg.started && !pkg.transferring) list.push({ label: 'Ganti soal', icon: 'swap', onselect: () => replacing = pkg });
			const choices = pkg.shared ? [] : moreClasses(group, pkg);
			if (choices.length) list.push({ label: 'Tambah kelas', icon: 'plus', onselect: () => extending = { pkg, choices } });
		}
		list.push({ label: 'Salin soal', icon: 'copy', onselect: () => copying = { pkg, targets: copyTargets(groups, group) } });
		list.push({ label: 'Riwayat', icon: 'history', onselect: () => history = pkg });
		return list;
	}

	/** Who made and who uploaded, only where it is not obvious. */
	function origin(pkg: GroupPackage): string {
		const byAdmin = pkg.uploaded_by_role && pkg.uploaded_by_role !== 'teacher';
		return [pkg.shared ? 'Soal dari ' + pkg.teacher_name : '', byAdmin ? 'Diunggah oleh admin' : ''].filter(Boolean).join('. ');
	}

	function search(g: Group) {
		return [g.scope.teacher_name, g.scope.subject_name, termLabel(g.scope),
			...g.classes.map(c => c.class_name), ...g.packages.map(p => p.nama + ' ' + p.teacher_name)].join(' ');
	}
	async function start() {
		await load();
		if (admin || !returning || returnIndex < 0) return;
		await tick();
		workspace?.querySelector<HTMLElement>('[data-analysis-id="' + returning + '"]')?.focus();
	}

	onMount(() => { void start(); });
</script>

{#snippet status(pkg: TeacherPackage)}
	{@const result = checkStatus(pkg)}
	<StatusBadge tone={result.tone}>{result.label}</StatusBadge>
{/snippet}

{#snippet subjects(visible: Group[])}
	{#each visible as group (group.key)}
		{@const classes = group.classes.map(c => c.class_name).join(', ')}
		<article>
			<div class="line subject">
				<div class="intro">
					<SubjectMark name={group.scope.subject_name} />
					<div>
						<h2 class="card-title">{group.scope.subject_name}</h2>
						<p class="muted t-sm">{admin ? group.scope.teacher_name + ', kelas ' : 'Kelas '}{classes}, {termLabel(group.scope)}</p>
					</div>
				</div>
				<div class="actions">
					{#if admin}
						<Button size="sm" variant="secondary" onclick={() => managing = group}>Lihat kelas</Button>
					{/if}
					<Button size="sm" onclick={() => upload = group}><Icon name="upload" size={16} />{admin ? 'Bantu unggah' : 'Unggah soal'}</Button>
				</div>
			</div>
			{#if group.packages.length}
				<ul>
					{#each group.packages as pkg (pkg.id)}
						{@const source = origin(pkg)}
						{@const quiz = admin ? null : quizChoice(group, pkg)}
						{@const reminder = blueprintReminder(pkg.blueprint_count, pkg.question_count)}
						<li class="line">
							<div class="package">
								<div>
									<p class="t-body flex flex-wrap items-center gap-x-2.5 gap-y-1 font-medium">{pkg.nama} {@render status(pkg)}</p>
									<p class="muted t-sm mt-0.5">{pkg.classNames}, {formatDateTime(pkg.created_at)}</p>
									{#if source}<p class="t-sm mt-0.5 text-[var(--text-secondary)]">{source}</p>{/if}
									{#if reminder && !pkg.viewer}<p class="t-sm mt-0.5 text-[var(--status-warning)]">{reminder}</p>{/if}
								</div>
							</div>
							<div class="actions">
								{#if quiz}<Button size="sm" variant="secondary" onclick={() => holding = quiz}><Icon name="quiz" size={16} />Adakan ulangan</Button>{/if}
								<Button size="sm" variant="secondary" onclick={() => reading = pkg}><Icon name="eye" size={16} />Lihat soal</Button>
								<Button size="sm" variant="secondary" data-package-id={pkg.id} onclick={() => blueprint = pkg}>
									<Icon name={!pkg.viewer && pkg.blueprint_locked ? 'lock' : 'blueprint'} size={16} />
									{pkg.viewer || pkg.blueprint_locked ? 'Lihat kisi-kisi' : 'Isi kisi-kisi'}
								</Button>
								{#if pkg.blueprint_count}
									<BlueprintDownload path={packageBase + '/' + pkg.id + '/blueprint'} name={pkg.nama} secondary
										onfix={pkg.viewer || pkg.blueprint_locked ? undefined : () => (blueprint = pkg)} />
								{/if}
								{#if admin}
									<LinkButton href={'/admin/exams?package_id=' + pkg.id + '&mapel_id=' + pkg.subject_id} variant="ghost" size="sm">Buat ujian<Icon name="arrow-right" size={14} /></LinkButton>
								{:else}
									<LinkButton href={'/teacher?tab=analisis&package_id=' + pkg.id} variant="ghost" size="sm"
										data-analysis-id={pkg.id} onclick={() => lastPackage = pkg.id}>
										<Icon name="analysis" size={16} />Lihat analisis
									</LinkButton>
								{/if}
								<RowMenu label={pkg.nama} actions={actions(group, pkg)} />
							</div>
						</li>
					{/each}
				</ul>
			{:else}
				<p class="muted t-sm none">Belum ada soal.</p>
			{/if}
		</article>
	{/each}
{/snippet}

<div class="workspace" bind:this={workspace} class:teacher={!admin}>
	<PageHead title={admin ? 'Tugas mengajar' : 'Mata pelajaran'}>
		{#if admin}
			<LinkButton variant="secondary" href="/admin/staffing?tab=guru">Akun guru</LinkButton>
			<Button onclick={() => assigning = true} disabled={loading || !!issue}><Icon name="plus" size={16} />Tambah tugas</Button>
		{:else}
			<Button variant="secondary" aria-label="Segarkan" onclick={load} disabled={loading}><Icon name="refresh" size={16} /></Button>
		{/if}
	</PageHead>
	{#if issue}
		<LoadIssue message={issue} retry={load} />
	{:else if loading && !groups.length}
		<Spinner label="Memuat tugas mengajar…" />
	{:else if !groups.length}
		<EmptyState icon="teacher" title="Belum ada tugas mengajar" description={admin ? '' : 'Hubungi panitia jika mata pelajaran Anda belum tercantum.'} />
	{:else}
		<section class:card={admin} aria-label="Tugas mengajar" aria-busy={loading} inert={loading}>
			{#if !admin && groups.length <= 4}
				{@render subjects(groups)}
			{:else}
				<PageWindow items={groups} unit="tugas mengajar" size={pageSize}
					initialPage={returnIndex < 0 ? 1 : 1 + Math.floor(returnIndex / pageSize)}
					placeholder={admin ? 'Cari guru, kelas, pelajaran, atau soal' : 'Cari pelajaran, kelas, atau soal'}
					searchText={search} children={subjects} />
			{/if}
		</section>
	{/if}
	{#if detached.length}
		<section class="grid gap-field" aria-label="Soal perlu ditinjau" aria-busy={loading} inert={loading}>
			<div>
				<h2 class="t-body font-semibold">Soal perlu ditinjau</h2>
				<p class="t-sm muted mt-label">Tugas mengajar asal tidak lagi aktif. Soal tetap tersimpan.</p>
			</div>
			<div class="card">
				<PageWindow items={detached} unit="soal" size={pageSize} placeholder="Cari soal, guru, atau kelas asal"
					searchText={pkg => [pkg.nama, pkg.teacher_name, ...(pkg.original_class_names ?? [])].join(' ')}>
					{#snippet children(visible)}
						{#each visible as pkg (pkg.id)}
							<article class="line">
								<div>
									<h3 class="t-body font-medium">{pkg.nama} {@render status(pkg)}</h3>
									<p class="t-sm muted mt-label">{pkg.teacher_name} · {pkg.subject_name} · {termLabel(pkg)}</p>
									{#if pkg.original_class_names?.length}<p class="t-sm muted mt-label">Kelas asal: {pkg.original_class_names.join(', ')}</p>{/if}
								</div>
								<div class="actions">
									<Button size="sm" variant="secondary" onclick={() => inspecting = pkg}>Periksa soal</Button>
									<Button size="sm" variant="secondary" onclick={() => blueprint = pkg}>{pkg.blueprint_locked ? 'Lihat kisi-kisi' : 'Isi kisi-kisi'}</Button>
								</div>
							</article>
						{/each}
					{/snippet}
				</PageWindow>
			</div>
		</section>
	{/if}
</div>

{#if admin && assigning}
	<AssignTeacher {teachers} {assignments} onclose={created => {
		assigning = false;
		if (created) { toastState.success('Tugas mengajar tersimpan.'); void load(); }
	}} />
{:else if admin && managing}
	<Modal open title="Kelas yang diajar" onclose={() => managing = undefined}>
		<p class="font-semibold">{managing.scope.teacher_name}</p>
		<p class="t-sm mb-4 text-[var(--text-secondary)]">{managing.scope.subject_name} · {termLabel(managing.scope)}</p>
		{#each managing.classes as c (c.id)}
			<div class="line border-t border-[var(--border-default)] py-2">
				<span>{c.class_name}</span>
				<Button variant="ghost" size="sm" onclick={() => removing = c}><span class="text-[var(--status-danger)]">Cabut tugas</span></Button>
			</div>
		{/each}
	</Modal>
	{#if removing}
		<ConfirmDialog open title="Cabut tugas mengajar?" loading={revoking} confirmLabel="Cabut tugas"
			message={removing.teacher_name + ' akan kehilangan akses mengajar ' + removing.subject_name + ' di kelas ' + removing.class_name + ' (' + termLabel(removing) + ').'}
			onconfirm={revoke} oncancel={() => removing = undefined} />
	{/if}
{:else if upload}
	<UploadPackage {admin} group={upload} choices={classChoices(upload, team)} {packages} {packageBase} oncancel={() => upload = undefined} onsaved={saved} />
{:else if holding}
	<HoldQuiz choices={[holding]} onclose={() => holding = undefined} oncreated={id => {
		toastState.success('Ulangan dibuat.');
		void goto('/teacher?tab=ulangan&id=' + id);
	}} />
{:else if inspecting}
	<PackageInspection path={packageBase + '/' + inspecting.id} name={inspecting.nama} onchecked={() => void load()} onclose={closeInspection}
		onblueprint={uploaded ? fillBlueprint : undefined} />
{:else if reading}
	<PackageQuestions path={packageBase + '/' + reading.id} name={reading.nama} classes={(reading.classes ?? []).map(c => c.class_name).join(', ')}
		onclose={changed => { reading = undefined; if (changed) void load(); }} />
{:else if replacing}
	<ReplacePackage path={packageBase + '/' + replacing.id} name={replacing.nama} onclose={closeReplacement} />
{:else if history}
	<PackageHistory path={packageBase + '/' + history.id} name={history.nama} onclose={() => history = undefined} />
{:else if extending}
	<AddClasses path={packageBase + '/' + extending.pkg.id} name={extending.pkg.nama} choices={extending.choices} onclose={added => {
		extending = undefined;
		if (added) { toastState.success('Kelas ditambahkan.'); void load(); }
	}} />
{:else if copying}
	<CopyPackage path={packageBase + '/' + copying.pkg.id} name={copying.pkg.nama} targets={copying.targets} onclose={saved => {
		copying = undefined;
		if (saved) { toastState.success('Soal disalin.'); void load(); }
	}} />
{:else if blueprint}
	<BlueprintDialog {packageBase} packageId={blueprint.id} name={blueprint.nama} onclose={closeBlueprint} />
{/if}

<style>
	.workspace { display: grid; grid-template-columns: minmax(0,1fr); gap: 1.5rem; overflow-wrap: anywhere; --field-label-gap: var(--spacing-label); }
	.line, .actions { display: flex; flex-wrap: wrap; align-items: center; gap: .5rem; }
	.line { justify-content: space-between; gap: .75rem 1rem; }
	.line > * { min-width: 0; }
	.intro, .package { display: flex; gap: .75rem; align-items: center; min-width: 0; }
	.muted { color: var(--text-muted); }
	section { container-type: inline-size; }
	article { padding: 1.125rem 1.25rem; }
	article + article { border-top: 1px solid var(--border-default); }
	ul { margin-top: .875rem; border-top: 1px solid var(--border-default); }
	li { padding: .75rem 0 .75rem 3.125rem; }
	li + li { border-top: 1px solid var(--border-default); }
	li:last-child { padding-bottom: 0; }
	.none { padding: .5rem 0 0 3.125rem; }
	.teacher article { border: 1px solid var(--border-default); background: var(--bg-surface); border-radius: .875rem; box-shadow: var(--shadow-card); }
	.teacher article + article { margin-top: 1rem; }
	.teacher :global(.toolbar) { padding: 0 0 1rem; border: 0; }
	@container (max-width: 44rem) {
		article { padding: 1rem; }
		li, .none { padding-left: 0; }
		.subject :global(button) { flex: 1; }
		.subject .actions { width: 100%; }
	}
</style>
