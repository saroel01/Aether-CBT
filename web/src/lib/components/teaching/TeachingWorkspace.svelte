<script lang="ts">
	import { onMount } from 'svelte';
	import type { Teacher } from '#lib/types/staffing.js';
	import { apiRequest } from '#lib/api/client.js';
	import { toastState } from '#lib/stores/toast.svelte.js';
	import { getErrorMessage } from '#lib/utils/errors.js';
	import { formatDateTime } from '#lib/utils/format.js';
	import { buildGroups, termLabel, type Assignment, type Group, type TeacherPackage } from '#lib/utils/teaching.js';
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
	import UploadPackage from './UploadPackage.svelte';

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
	let assigning = $state(false);
	let managing = $state.raw<Group>();
	let removing = $state.raw<Assignment>();
	let revoking = $state(false);
	let upload = $state.raw<Group>();
	let blueprint = $state.raw<{id:number; nama:string; file?:File}>();
	let recent = $state(0);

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

	function saved(pkg: Pick<TeacherPackage, 'id' | 'nama'>, file?: File) {
		upload = undefined;
		recent = pkg.id;
		if (file) blueprint = { ...pkg, file };
		else toastState.success('Paket ' + pkg.nama + ' tersimpan.');
		void load();
	}

	function search(g: Group) {
		return [g.scope.teacher_name, g.scope.subject_name, termLabel(g.scope),
			...g.classes.map(c => c.class_name), ...g.packages.map(p => p.nama)].join(' ');
	}
	onMount(() => { void load(); });
</script>

<div class="workspace">
	<header class="line">
		<h1 class="t-section">{admin ? 'Tugas mengajar' : 'Mata pelajaran saya'}</h1>
		<div class="actions">
			{#if admin}
				<LinkButton variant="secondary" href="/admin/staffing?tab=guru">Akun guru</LinkButton>
				<Button onclick={() => assigning = true} disabled={loading || !!issue}><Icon name="plus" size={16} />Tambah tugas</Button>
			{:else}
				<Button variant="secondary" size="sm" onclick={load} disabled={loading}><Icon name="refresh" size={16} />Segarkan</Button>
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
		<section class="panel" aria-label="Tugas mengajar" aria-busy={loading} inert={loading}>
			<PageWindow items={groups} unit="tugas mengajar" size={8}
				placeholder={admin ? 'Cari guru, kelas, pelajaran, atau paket' : 'Cari pelajaran, kelas, atau paket'}
				searchText={admin || groups.length > 4 ? search : undefined}>
				{#snippet children(visible)}
					{#each visible as group (group.key)}
						<article>
							<div class="line">
								<div>
									{#if admin}<p class="t-sm mb-1 font-medium text-[var(--accent)]">{group.scope.teacher_name}</p>{/if}
									<h2 class="text-lg font-semibold">{group.scope.subject_name}</h2>
									<p class="muted t-sm mt-1">{termLabel(group.scope)} · {group.classes.map(c => c.class_name).join(', ')}</p>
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
											<div>
												<p class="t-body font-medium">{pkg.nama}</p>
												<p class="muted t-sm mt-1">{pkg.classNames} · {formatDateTime(pkg.created_at)}</p>
											</div>
											<div class="actions">
												<Button size="sm" variant={pkg.blueprint_locked ? 'ghost' : 'secondary'} onclick={() => blueprint = pkg}>
													<Icon name="book" size={16} />{pkg.blueprint_locked ? 'Lihat kisi-kisi' : pkg.id === recent ? 'Tambah kisi-kisi' : 'Kisi-kisi'}
												</Button>
												{#if admin}
													<LinkButton href={'/admin/exams?package_id=' + pkg.id + '&mapel_id=' + pkg.subject_id} variant="ghost" size="sm">Buat ujian<Icon name="arrow-right" size={14} /></LinkButton>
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
			</PageWindow>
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
{:else if blueprint}
	<BlueprintDialog {packageBase} packageId={blueprint.id} name={blueprint.nama} initialFile={blueprint.file} onclose={changed => {
		blueprint = undefined;
		if (changed) recent = 0;
		void load();
	}} />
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
</style>
