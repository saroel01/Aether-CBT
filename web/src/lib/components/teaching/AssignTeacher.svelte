<script lang="ts">
	import { onMount } from 'svelte';
	import { apiRequest } from '#lib/api/client.js';
	import Button from '#lib/components/ui/Button.svelte';
	import Input from '#lib/components/ui/Input.svelte';
	import LinkButton from '#lib/components/ui/LinkButton.svelte';
	import Modal from '#lib/components/ui/Modal.svelte';
	import Select from '#lib/components/ui/Select.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';
	import LoadIssue from '#lib/components/admin/LoadIssue.svelte';
	import { getErrorMessage } from '#lib/utils/errors.js';
	import { currentTerm, validYear, type Assignment, type TeachingOption } from '#lib/utils/teaching.js';
	import type { Teacher } from '#lib/types/staffing.js';

	const { teachers, assignments, onclose }: { teachers: Teacher[]; assignments: Assignment[]; onclose: (saved: boolean) => void } = $props();
	let pairs = $state.raw<TeachingOption[]>([]);
	let loading = $state(true);
	let error = $state('');
	let issue = $state('');
	let busy = $state(false);
	let teacherId = $state(0);
	let subjectId = $state(0);
	let classId = $state(0);
	let term = $state(currentTerm());
	const subjects = $derived([...new Map(pairs.map(p => [p.subject_id, p.subject_name]))].map(([value,label]) => ({value,label})));
	const classes = $derived(pairs.filter(p => p.subject_id === subjectId).map(p => ({value:p.class_id,label:p.class_name})));
	const duplicate = $derived(assignments.some(a => a.teacher_id === teacherId && a.subject_id === subjectId &&
		a.class_id === classId && a.academic_year === term.academic_year && a.semester === term.semester));
	const ready = $derived(!!teacherId && !!subjectId && !!classId && validYear(term.academic_year) && !duplicate && !busy);

	async function load() {
		error = '';
		loading = true;
		try {
			const options = await apiRequest<TeachingOption[]>('/admin/teaching/options');
			pairs = options.data ?? [];
		} catch (e) { error = getErrorMessage(e); }
		finally { loading = false; }
	}

	async function save(e: SubmitEvent) {
		e.preventDefault();
		if (!ready) return;
		busy = true;
		issue = '';
		try {
			await apiRequest('/admin/teaching/assignments', {
				method: 'POST', body: {teacher_id: teacherId, subject_id: subjectId, class_id: classId, ...term}
			});
			onclose(true);
		} catch (e) { issue = getErrorMessage(e); }
		finally { busy = false; }
	}
	onMount(() => { void load(); });
</script>

<Modal open title="Tambah tugas mengajar" closeOnBackdrop={!busy} onclose={() => onclose(false)}>
	{#if loading}
		<Spinner label="Memuat guru dan kelas…" />
	{:else if error}
		<LoadIssue message={error} retry={load} />
	{:else if !teachers.length}
		<p class="mb-3">Belum ada akun guru aktif.</p>
		<LinkButton href="/admin/staffing?tab=guru">Kelola akun guru</LinkButton>
	{:else if !pairs.length}
		<p class="mb-3">Belum ada kelas dengan mata pelajaran aktif.</p>
		<LinkButton href="/admin/classes">Atur kurikulum kelas</LinkButton>
	{:else}
		<form class="grid grid-cols-1 gap-field sm:grid-cols-2" onsubmit={save}>
			<Select class="min-w-0 sm:col-span-2" label="Guru" bind:value={teacherId} placeholder="Pilih guru" disabled={busy}
				options={teachers.map(t => ({value:t.id, label:t.name + ' · ' + t.username}))} />
			<Input label="Tahun ajaran" bind:value={term.academic_year} placeholder="2026/2027" maxlength={9} required disabled={busy}
				error={validYear(term.academic_year) ? '' : 'Gunakan dua tahun berurutan, misalnya 2026/2027.'} />
			<Select label="Semester" bind:value={term.semester} disabled={busy}
				options={[{value:1, label:'Ganjil'}, {value:2, label:'Genap'}]} />
			<Select class="min-w-0" label="Mata pelajaran" options={subjects} bind:value={subjectId} placeholder="Pilih pelajaran"
				onchange={() => classId = 0} disabled={busy} />
			<Select class="min-w-0" label="Kelas" bind:value={classId} options={classes} placeholder="Pilih kelas" disabled={busy || !subjectId} />
			{#if duplicate || issue}
				<p class="t-sm text-[var(--status-danger)] sm:col-span-2" role="alert">{duplicate ? 'Tugas mengajar ini sudah ada.' : issue}</p>
			{/if}
			<div class="mt-2 flex justify-end gap-related sm:col-span-2">
				<Button variant="secondary" disabled={busy} onclick={() => onclose(false)}>Batal</Button>
				<Button type="submit" disabled={!ready} loading={busy}>Simpan tugas</Button>
			</div>
		</form>
	{/if}
</Modal>
