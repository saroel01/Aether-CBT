<script lang="ts">
	import { onMount } from 'svelte';
	import { apiDownloadBlob, apiRequest } from '#lib/api/client.js';
	import { toastState } from '#lib/stores/toast.svelte.js';
	import { getErrorMessage } from '#lib/utils/errors.js';
	import type { ElectiveStudent, TryoutOptions } from '#lib/utils/tryout.js';
	import LoadIssue from '#lib/components/admin/LoadIssue.svelte';
	import PageWindow from '#lib/components/admin/PageWindow.svelte';
	import Button from '#lib/components/ui/Button.svelte';
	import EmptyState from '#lib/components/ui/EmptyState.svelte';
	import Icon from '#lib/components/ui/Icon.svelte';
	import LinkButton from '#lib/components/ui/LinkButton.svelte';
	import Modal from '#lib/components/ui/Modal.svelte';
	import PageHead from '#lib/components/ui/PageHead.svelte';
	import Select from '#lib/components/ui/Select.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';

	const MAX = 6; // as on the server

	let students = $state.raw<ElectiveStudent[]>([]);
	let options = $state.raw<TryoutOptions>();
	let loadError = $state('');
	let room = $state(0);
	let marked = $state<number[]>([]);
	let editing = $state.raw<ElectiveStudent[]>([]);
	let chosen = $state<number[]>([]);
	let saving = $state(false);
	let issue = $state('');
	let transfer = $state<'down' | 'up'>();
	let fileIssue = $state('');
	let picker = $state<HTMLInputElement>();

	const names = $derived(new Map(options?.subjects.map((s) => [s.id, s.name])));
	const shown = $derived(room ? students.filter((s) => s.class_id === room) : students);
	const count = $derived(shown.filter((s) => s.subject_ids.length).length);
	const list = (ids: number[]) => ids.map((id) => names.get(id)).filter(Boolean).join(', ');

	async function load(): Promise<void> {
		loadError = '';
		try {
			const [people, choices] = await Promise.all([apiRequest<ElectiveStudent[]>('/admin/electives'), apiRequest<TryoutOptions>('/admin/tryouts/options')]);
			students = people.data ?? [];
			options = choices.data;
		} catch (e) { loadError = getErrorMessage(e, 'Mapel pilihan belum dapat dimuat.'); }
	}

	function edit(who: ElectiveStudent[]): void {
		editing = who;
		const first = who[0]?.subject_ids ?? [];
		chosen = who.every((s) => String(s.subject_ids) === String(first)) ? [...first] : [];
		issue = '';
	}

	async function save(): Promise<void> {
		if (saving) return;
		saving = true;
		issue = '';
		try {
			await apiRequest('/admin/electives', { method: 'PUT', body: { changes: editing.map((s) => ({ student_id: s.id, subject_ids: chosen })) } });
			toastState.success(editing.length === 1 ? `Mapel pilihan ${editing[0]!.name} disimpan.` : `Mapel pilihan ${editing.length} siswa disimpan.`);
			editing = [];
			marked = [];
			await load();
		} catch (e) { issue = getErrorMessage(e, 'Mapel pilihan belum disimpan.'); }
		finally { saving = false; }
	}

	async function download(): Promise<void> {
		transfer = 'down';
		try { await apiDownloadBlob('/admin/electives/xlsx', 'mapel-pilihan.xlsx'); }
		catch (e) { toastState.error(getErrorMessage(e, 'Berkas belum dapat diunduh.')); }
		finally { transfer = undefined; }
	}

	async function upload(input: HTMLInputElement): Promise<void> {
		const file = input.files?.[0];
		input.value = '';
		if (!file) return;
		transfer = 'up';
		fileIssue = '';
		try {
			const body = new FormData();
			body.append('file', file);
			const { data } = await apiRequest<{ students: number }>('/admin/electives/xlsx', { method: 'POST', body });
			toastState.success(`Mapel pilihan ${data.students} siswa disimpan.`);
			await load();
		} catch (e) { fileIssue = getErrorMessage(e, 'Berkas belum dapat dibaca.'); }
		finally { transfer = undefined; }
	}

	onMount(() => void load());
</script>

<div class="grid grid-cols-1 gap-6">
	<PageHead title="Mapel pilihan siswa">
		<LinkButton variant="secondary" href="/admin/tryouts"><Icon name="arrow-left" size={16} />Tryout</LinkButton>
		<Button variant="secondary" loading={transfer === 'down'} disabled={!students.length || Boolean(transfer)} onclick={() => void download()}><Icon name="download" size={16} />Unduh Excel</Button>
		<Button variant="secondary" loading={transfer === 'up'} disabled={!students.length || Boolean(transfer)} onclick={() => picker?.click()}><Icon name="upload" size={16} />Unggah Excel</Button>
	</PageHead>
	<input bind:this={picker} type="file" accept=".xlsx" class="sr-only" tabindex="-1" aria-label="Berkas Excel mapel pilihan" onchange={(e) => void upload(e.currentTarget)} />

	<p class="t-body max-w-2xl text-[var(--text-secondary)]">Diisi sekali dan dipakai semua tryout. Untuk banyak siswa sekaligus, unduh Excel, pilih mapelnya dari daftar di kolom PILIHAN, lalu unggah kembali.</p>
	{#if fileIssue}<p role="alert" class="t-body rounded-xl bg-[var(--status-danger-soft)] p-4 font-medium text-[var(--status-danger)]">{fileIssue}</p>{/if}

	{#if loadError}
		<section class="card overflow-hidden"><LoadIssue message={loadError} retry={load} /></section>
	{:else if !options}
		<section class="card"><Spinner label="Memuat siswa…" /></section>
	{:else if !students.length}
		<section class="card px-field"><EmptyState icon="users" title="Belum ada siswa" description="Tambahkan siswa lebih dulu di menu Siswa." /></section>
	{:else}
		<section class="card overflow-hidden" aria-label="Siswa">
			<div class="bar">
				<div class="w-full sm:w-56"><Select ariaLabel="Kelas" bind:value={room} onchange={() => (marked = [])} options={[{ value: 0, label: 'Semua kelas' }, ...options.classes.map((c) => ({ value: c.id, label: c.name }))]} /></div>
				<p class="t-sm tabular text-[var(--text-muted)]">{count} dari {shown.length} siswa sudah memilih</p>
				{#if marked.length}<Button size="sm" class="sm:ml-auto" onclick={() => edit(students.filter((s) => marked.includes(s.id)))}>Atur {marked.length} siswa</Button>{/if}
			</div>
			{#key room}
				<PageWindow items={shown} unit="siswa" placeholder="Cari siswa atau mapel" size={40} searchText={(s) => [s.name, s.number, s.class, list(s.subject_ids)].join(' ')}>
					{#snippet children(rows)}
						<ul>
							{#each rows as s (s.id)}
								<li>
									<label class="mark"><input type="checkbox" value={s.id} bind:group={marked} aria-label={`Tandai ${s.name}`} /></label>
									<button type="button" class="ui-transition" onclick={() => edit([s])}>
										<span class="min-w-0"><span class="t-body block font-medium">{s.name}</span><span class="t-sm tabular block text-[var(--text-muted)]">{s.number}{s.class ? `, ${s.class}` : ''}</span></span>
										<span class="t-sm {s.subject_ids.length ? '' : 'text-[var(--text-muted)]'}">{list(s.subject_ids) || 'Belum memilih'}</span>
										<Icon name="edit" size={16} class="shrink-0 text-[var(--text-muted)]" />
									</button>
								</li>
							{/each}
						</ul>
					{/snippet}
				</PageWindow>
			{/key}
		</section>
	{/if}
</div>

<Modal open={editing.length > 0} title={editing.length === 1 ? editing[0]!.name : `Atur ${editing.length} siswa`} closeOnBackdrop={!saving} onclose={() => (editing = [])}>
	<p class="t-body mb-3 text-[var(--text-secondary)]">{editing.length > 1 ? 'Pilihan ini menggantikan pilihan sebelumnya untuk semua siswa yang ditandai.' : 'Tandai mapel pilihan siswa ini.'}</p>
	<div class="subjects">
		{#each options?.subjects ?? [] as s (s.id)}
			<label class:chosen={chosen.includes(s.id)}><input type="checkbox" value={s.id} bind:group={chosen} disabled={saving || (chosen.length >= MAX && !chosen.includes(s.id))} />{s.name}</label>
		{/each}
	</div>
	{#if issue}<p role="alert" class="t-sm mt-3 font-medium text-[var(--status-danger)]">{issue}</p>{/if}
	{#snippet footer()}
		<Button variant="secondary" disabled={saving} onclick={() => (editing = [])}>Batal</Button>
		<Button loading={saving} onclick={() => void save()}>Simpan</Button>
	{/snippet}
</Modal>

<style>
	.bar { display: flex; flex-wrap: wrap; align-items: center; gap: .75rem 1rem; padding: 1rem 1.25rem; border-bottom: 1px solid var(--border-default); }
	li { display: flex; align-items: stretch; border-top: 1px solid var(--border-default); }
	.mark { display: grid; place-items: center; padding-left: 1.25rem; padding-right: .5rem; cursor: pointer; }
	input[type='checkbox'] { width: 1rem; height: 1rem; flex-shrink: 0; accent-color: var(--accent); }
	li button { display: grid; flex: 1; grid-template-columns: minmax(0, 1fr) auto; align-items: center; gap: .125rem 1rem; min-width: 0; min-height: 3.5rem; padding: .625rem 1.25rem .625rem .5rem; text-align: left; }
	li button > :nth-child(2) { grid-column: 1; }
	li button > :global(svg) { grid-column: 2; grid-row: 1 / span 2; }
	li button:hover { background: var(--bg-subtle); }
	li button:focus-visible { outline-offset: -2px; }
	.subjects { display: grid; gap: .5rem; max-height: 24rem; overflow-y: auto; }
	.subjects label { display: flex; align-items: center; gap: .75rem; min-height: 2.75rem; padding: .375rem .875rem; border: 1px solid var(--border-control); border-radius: .625rem; cursor: pointer; font-weight: 500; }
	.subjects .chosen { border-color: var(--accent); background: var(--accent-soft); color: var(--accent); }
	@media (min-width: 40rem) { .subjects { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
	@media (min-width: 48rem) {
		li button { grid-template-columns: minmax(0, 1fr) minmax(0, 1.2fr) auto; }
		li button > :nth-child(2), li button > :global(svg) { grid-column: auto; grid-row: auto; }
	}
</style>
