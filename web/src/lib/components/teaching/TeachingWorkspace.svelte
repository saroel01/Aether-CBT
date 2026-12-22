<script lang="ts">
	import { onMount, tick } from 'svelte';
	import { snapshot } from '$app/navigation';
	import type { Teacher } from '#lib/types/staffing.js';
	import { apiRequest } from '#lib/api/client.js';
	import { toastState } from '#lib/stores/toast.svelte.js';
	import { getErrorMessage } from '#lib/utils/errors.js';
	import { formatDateTime } from '#lib/utils/format.js';
	import { buildGroups, detachedTeachingPackages, termLabel, type Assignment, type Group, type TeacherPackage } from '#lib/utils/teaching.js';
	import BlueprintDialog from '#lib/components/admin/BlueprintDialog.svelte';
	import LoadIssue from '#lib/components/admin/LoadIssue.svelte';
	import PageWindow from '#lib/components/admin/PageWindow.svelte';
	import Button from '#lib/components/ui/Button.svelte';
	import ConfirmDialog from '#lib/components/ui/ConfirmDialog.svelte';
	import EmptyState from '#lib/components/ui/EmptyState.svelte';
	import Icon from '#lib/components/ui/Icon.svelte';
	import LinkButton from '#lib/components/ui/LinkButton.svelte';
	import Modal from '#lib/components/ui/Modal.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';
	import AssignTeacher from './AssignTeacher.svelte';
	import UploadPackage, { type UploadResult } from './UploadPackage.svelte';
	import StatusBadge from '#lib/components/ui/StatusBadge.svelte';
	import { checkStatus } from '#lib/utils/packageCheck.js';
	import PackageInspection from './PackageInspection.svelte';

	const { admin = false }: { admin?: boolean } = $props();
	const packageBase = $derived(admin ? '/admin/teaching/packages' : '/teacher/teaching/packages');
	const assignmentBase = $derived(admin ? '/admin/teaching/assignments' : '/teacher/teaching/assignments');
	let loading = $state(true);
	let issue = $state('');
	let teachers = $state.raw<Teacher[]>([]);
	let sequence = 0;
	let assignments = $state.raw<Assignment[]>([]);
	let packages = $state.raw<TeacherPackage[]>([]);
	const groups = $derived(buildGroups(assignments, packages));
	const detached = $derived(admin ? detachedTeachingPackages(groups, packages) : []);
	let assigning = $state(false);
	let managing = $state.raw<Group>();
	let removing = $state.raw<Assignment>();
	let revoking = $state(false);
	let upload = $state.raw<Group>();
	let inspecting = $state.raw<Pick<TeacherPackage, 'id' | 'nama'>>();
	let blueprint = $state.raw<{id:number; nama:string; file?:File}>();
	let recent = $state(0);
	let uploaded = false;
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
		if (changed) recent = 0;
		if (id) void returnToPackage(id);
	}

	async function load() {
		const ticket = ++sequence;
		loading = true;
		issue = '';
		try {
			const [jobs, list, accounts] = await Promise.all([
				apiRequest<Assignment[]>(assignmentBase), apiRequest<TeacherPackage[]>(packageBase),
				admin ? apiRequest<Teacher[]>('/admin/teachers') : null
			]);
			if (ticket !== sequence) return;
			teachers = (accounts?.data ?? []).filter(t => t.active);
			const handles = new Map(teachers.map(t => [t.id, t.username]));
			assignments = (jobs.data ?? []).map(job => admin && handles.has(job.teacher_id)
				? { ...job, teacher_name: job.teacher_name + ' · ' + handles.get(job.teacher_id) } : job);
			packages = list.data ?? [];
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

	function saved(pkg: UploadResult, file?: File) {
		upload = undefined;
		recent = pkg.id;
		if (file) blueprint = { ...pkg, file };
		// The result of the check also confirms that the package was stored.
		else { inspecting = pkg; uploaded = true; }
		void load();
	}

	function search(g: Group) {
		return [g.scope.teacher_name, g.scope.subject_name, termLabel(g.scope),
			...g.classes.map(c => c.class_name), ...g.packages.map(p => p.nama)].join(' ');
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
					{#if !admin}<div class="subject-icon"><Icon name="book" size={20} /></div>{/if}
					<div>
						{#if admin}<p class="t-sm mb-1 font-medium text-[var(--accent)]">{group.scope.teacher_name}</p>{/if}
						<h2 class="text-lg font-semibold">{group.scope.subject_name}</h2>
						<p class="muted t-sm mt-label">{admin ? termLabel(group.scope) + ' · ' + classes : 'Kelas ' + classes + ' · ' + termLabel(group.scope)}</p>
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
				<ul class="mt-4">
					{#each group.packages as pkg (pkg.id)}
						<li class="line">
							<div class="package">
								{#if !admin}<Icon name="file-text" size={18} class="shrink-0 text-[var(--text-muted)]" />{/if}
								<div>
									<p class="t-body font-medium">{pkg.nama} {@render status(pkg)}</p>
									<p class="muted t-sm mt-label">{pkg.classNames} · {formatDateTime(pkg.created_at)}</p>
								</div>
							</div>
							<div class="actions">
								<Button size="sm" variant="secondary" onclick={() => inspecting = pkg}>Periksa paket</Button>
								<Button size="sm" variant={pkg.blueprint_locked && admin ? 'ghost' : 'secondary'} data-package-id={pkg.id} onclick={() => blueprint = pkg}>
									<Icon name={admin ? 'book' : pkg.blueprint_locked ? 'lock' : 'edit'} size={16} />
									{pkg.blueprint_locked ? 'Lihat kisi-kisi' : pkg.id === recent ? 'Tambah kisi-kisi' : admin ? 'Kisi-kisi' : 'Kelola kisi-kisi'}
								</Button>
								{#if admin}
									<LinkButton href={'/admin/exams?package_id=' + pkg.id + '&mapel_id=' + pkg.subject_id} variant="ghost" size="sm">Buat ujian<Icon name="arrow-right" size={14} /></LinkButton>
								{:else}
									<LinkButton href={'/teacher?tab=analisis&package_id=' + pkg.id} variant="ghost" size="sm"
										data-analysis-id={pkg.id} onclick={() => lastPackage = pkg.id}>
										<Icon name="bar-chart" size={16} />Lihat analisis
									</LinkButton>
								{/if}
							</div>
						</li>
					{/each}
				</ul>
			{:else}
				<p class="muted t-sm mt-4">Belum ada paket soal.</p>
			{/if}
		</article>
	{/each}
{/snippet}

<div class="workspace" bind:this={workspace} class:teacher={!admin}>
	<header class="line">
		<h1 class="t-section" tabindex="-1">{admin ? 'Tugas mengajar' : 'Mata pelajaran'}</h1>
		<div class="actions">
			{#if admin}
				<LinkButton variant="secondary" href="/admin/staffing?tab=guru">Akun guru</LinkButton>
				<Button onclick={() => assigning = true} disabled={loading || !!issue}><Icon name="plus" size={16} />Tambah tugas</Button>
			{:else}
				<Button variant="secondary" size="sm" aria-label="Segarkan" onclick={load} disabled={loading}><Icon name="refresh" size={16} /><span class="hidden sm:inline">Segarkan</span></Button>
			{/if}
		</div>
	</header>
	{#if issue}
		<LoadIssue message={issue} retry={load} />
	{:else if loading && !groups.length}
		<Spinner label="Memuat tugas mengajar…" />
	{:else if !groups.length}
		<EmptyState icon="book" title="Belum ada tugas mengajar" description={admin ? '' : 'Hubungi panitia jika mata pelajaran Anda belum tercantum.'} />
	{:else}
		<section class:panel={admin} aria-label="Tugas mengajar" aria-busy={loading} inert={loading}>
			{#if !admin && groups.length <= 4}
				{@render subjects(groups)}
			{:else}
				<PageWindow items={groups} unit="tugas mengajar" size={pageSize}
					initialPage={returnIndex < 0 ? 1 : 1 + Math.floor(returnIndex / pageSize)}
					placeholder={admin ? 'Cari guru, kelas, pelajaran, atau paket' : 'Cari pelajaran, kelas, atau paket'}
					searchText={search} children={subjects} />
			{/if}
		</section>
	{/if}
	{#if detached.length}
		<section class="grid gap-field" aria-label="Paket perlu ditinjau" aria-busy={loading} inert={loading}>
			<div>
				<h2 class="t-body font-semibold">Paket perlu ditinjau</h2>
				<p class="t-sm muted mt-label">Tugas mengajar asal tidak lagi aktif. Paket tetap tersimpan.</p>
			</div>
			<div class="panel">
				<PageWindow items={detached} unit="paket" size={pageSize} placeholder="Cari paket, guru, atau kelas asal"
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
									<Button size="sm" variant="secondary" onclick={() => inspecting = pkg}>Periksa paket</Button>
									<Button size="sm" variant="secondary" onclick={() => blueprint = pkg}>{pkg.blueprint_locked ? 'Lihat kisi-kisi' : 'Kelola kisi-kisi'}</Button>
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
	<UploadPackage {admin} group={upload} {packageBase} oncancel={() => upload = undefined} onsaved={saved} />
{:else if inspecting}
	<PackageInspection path={packageBase + '/' + inspecting.id} name={inspecting.nama} onchecked={() => void load()} onclose={closeInspection} />
{:else if blueprint}
	<BlueprintDialog {packageBase} packageId={blueprint.id} name={blueprint.nama} initialFile={blueprint.file} onclose={closeBlueprint} />
{/if}

<style>
	.workspace { display: grid; grid-template-columns: minmax(0,1fr); gap: var(--spacing-group); overflow-wrap: anywhere;
		--field-label-gap: var(--spacing-label); --listing-toolbar-space: var(--spacing-compact); }
	.line, .actions { display: flex; flex-wrap: wrap; align-items: center; gap: var(--spacing-related); }
	.line { justify-content: space-between; gap: var(--spacing-compact); }
	.line > * { min-width: 0; }
	.muted { color: var(--text-secondary); }
	.panel { border-radius: .875rem; border: 1px solid var(--border-default); background: var(--bg-surface); }
	article { padding: var(--spacing-group); }
	article + article { border-top: 1px solid var(--border-default); }
	ul { background: var(--bg-subtle); border-radius: .625rem; }
	li { padding: var(--spacing-compact) var(--spacing-field); }
	li + li { border-top: 1px solid var(--border-default); }
	@container (max-width: 34rem) {
		article { padding: var(--spacing-field); }
		li { padding: var(--spacing-compact); }
	}
	.teacher section { container-type: inline-size; }
	.teacher article { border: 1px solid var(--border-default); background: var(--bg-surface); border-radius: .75rem; }
	.teacher article + article { margin-top: var(--spacing-group); }
	.teacher .intro, .teacher .package { display: flex; gap: var(--spacing-compact); align-items: center; min-width: 0; }
	.subject-icon { display: grid; place-items: center; flex-shrink: 0; width: 2.75rem; height: 2.75rem; border-radius: .75rem; background: var(--accent-soft); color: var(--accent); }
	.teacher .subject, .teacher li { display: grid; grid-template-columns: minmax(0,1fr) auto; gap: var(--spacing-field); }
	.teacher ul { background: transparent; border-radius: 0; border-top: 1px solid var(--border-default); }
	.teacher li { padding: var(--spacing-field) 0; }
	.teacher li:last-child { padding-bottom: 0; }
	.teacher .muted { color: var(--text-muted); }
	.teacher .actions :global(a) { color: var(--accent); }
	.teacher header { display: grid; grid-template-columns: minmax(0,1fr) auto; }
	.teacher :global(.toolbar) { padding: 0 0 var(--spacing-field); border: 0; }
	@container (max-width: 38rem) {
		.teacher .subject, .teacher li { grid-template-columns: minmax(0,1fr); gap: var(--spacing-compact); }
		.teacher .subject-icon { width: 2.5rem; height: 2.5rem; }
		.teacher .subject :global(button) { width: 100%; }
		.teacher .package :global(svg) { display: none; }
		.teacher .actions :global(:is(a, button)) { min-height: 2.5rem; padding-inline: var(--spacing-related); }
		.teacher .actions { gap: var(--spacing-related); }
	}
	@container (max-width: 20rem) {
		.teacher .subject-icon, .teacher li .actions :global(svg) { display: none; }
	}
</style>
