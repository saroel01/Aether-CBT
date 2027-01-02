<script lang="ts">
	import { onMount, tick } from 'svelte';
	import { apiDownloadBlob, apiRequest } from '#lib/api/client.js';
	import {
		choicesFor, editsFor, fields, fieldsFor, hasTags, preparePreview, suggestedChanges, tagLabel, type BankQuestion, type Change, type Blueprint, type Preview, type Tags
	} from '#lib/utils/blueprint.js';
	import { ApiError, getErrorMessage } from '#lib/utils/errors.js';
	import { typeLabel } from '#lib/utils/responseAnalysis.js';
	import Button from '#lib/components/ui/Button.svelte';
	import ConfirmDialog from '#lib/components/ui/ConfirmDialog.svelte';
	import Icon from '#lib/components/ui/Icon.svelte';
	import Modal from '#lib/components/ui/Modal.svelte';
	import Select from '#lib/components/ui/Select.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';
	import BlueprintDownload from './BlueprintDownload.svelte';
	import PageWindow from './PageWindow.svelte';

	const { packageId, name, onclose, packageBase = '/admin/soal-packages' }: {
		packageBase?: '/admin/soal-packages' | '/teacher/teaching/packages' | '/admin/teaching/packages';
		packageId: number; name: string; onclose: (changed: boolean) => void;
	} = $props();

	const statuses = { matched: 'Cocok', review: 'Perlu diperiksa', unmatched: 'Tidak cocok' };
	type Filter = keyof typeof statuses | 'all';
	const filters: Filter[] = ['all', 'matched', 'review', 'unmatched'];
	const path = $derived(packageBase + '/' + packageId + '/blueprint');
	let bank = $state.raw<Blueprint>();
	let changed = false;
	let saved = $state(0);
	let busy = $state<'loading' | 'template' | 'reading' | 'saving' | ''>('loading');
	let message = $state('');
	let stale = $state(false);
	let source = $state<HTMLInputElement>();
	let panel = $state<HTMLDivElement>();
	let selected = $state<string[]>([]);
	let editing = $state.raw<BankQuestion[]>([]);
	let input = $state<Record<keyof Tags, string>>({ material: '', tp: '', level: '', indicator: '', difficulty: '', solo: '' });
	let confirming = $state(false);
	let preview = $state<ReturnType<typeof preparePreview> | null>(null);
	let filter = $state<Filter>('all');
	let unlinked = $state(false);
	const questions = $derived(bank?.questions ?? []);
	const locked = $derived(!!bank?.blueprint_locked || !!bank?.viewer);
	const suggestions = $derived(locked || bank?.viewer ? [] : suggestedChanges(questions));
	const linked = $derived(questions.filter(hasTags).length);
	const listing = $derived(unlinked ? questions.filter(q => !hasTags(q)) : questions);
	const visibleRows = $derived((preview ?? []).filter(r => filter === 'all' || r.status === filter));
	const changes = $derived(preview
		? preview.filter(r => r.editable && r.selected).map(r => r.change)
		: editsFor(editing, input));
	const removed = $derived(editing.length === 1 && fields.some(({ key }) => editing[0]?.[key] && !input[key].trim()));
	const invalid = $derived(fields.some(({ key, limit }) => [...input[key].trim()].length > limit));
	const title = $derived(preview ? 'Pratinjau kisi-kisi' : editing.length ? 'Ubah kisi-kisi' : 'Kisi-kisi soal');

	async function focusPanel() {
		await tick();
		panel?.focus({ preventScroll: true });
		panel?.scrollIntoView({ block: 'nearest' });
	}

	function fail(err: unknown) {
		if (err instanceof ApiError && err.status === 409) {
			stale = true;
			message = 'Soal atau kisi-kisi baru saja berubah. Muat ulang sebelum mengubah lagi.';
		} else message = getErrorMessage(err);
	}

	function back() {
		editing = [];
		preview = null;
		if (!stale) message = '';
		void focusPanel();
	}

	async function load() {
		busy = 'loading';
		saved = 0;
		message = '';
		try {
			const { data } = await apiRequest<Blueprint>(path);
			if (!data?.questions?.length) throw new Error('Daftar soal ini tidak bisa dibaca.');
			bank = data;
			if (stale) changed = true;
			stale = false;
			selected = [];
			unlinked = false;
			back();
		} catch (err) {
			fail(err);
		} finally {
			busy = '';
		}
	}

	async function download() {
		busy = 'template';
		message = '';
		try {
			await apiDownloadBlob(path + '/template', `RAHASIA - Lembar isian guru - ${name}.xlsx`);
		} catch (err) {
			fail(err);
		} finally {
			busy = '';
		}
	}

	async function readFile(e: Event) {
		const el = e.currentTarget as HTMLInputElement;
		const file = el.files?.[0];
		el.value = '';
		await previewFile(file);
	}

	async function previewFile(file?: File) {
		if (!file || !bank || busy || stale || locked) return;
		saved = 0;
		message = '';
		if (!/\.xlsx$/i.test(file.name) || file.size > 5 * 1024 * 1024) {
			message = 'Pilih berkas Excel (.xlsx) berukuran maksimal 5 MB.';
			return;
		}
		busy = 'reading';
		try {
			const body = new FormData();
			body.set('file', file);
			const { data } = await apiRequest<Preview>(path + '/preview', { method: 'POST', body, timeoutMs: 45000 });
			if (data.revision !== bank.revision || data.version !== bank.version) throw new ApiError('', 409);
			if (!data.rows?.length) throw new Error('Lembar isian ini masih kosong.');
			preview = preparePreview(questions, data.rows);
			filter = 'all';
			void focusPanel();
		} catch (err) {
			fail(err);
		} finally {
			busy = '';
		}
	}

	function edit(list: BankQuestion[]) {
		if (!list.length || busy || stale || locked) return;
		const q = list.length === 1 ? list[0] : undefined;
		input = { material: q?.material ?? '', tp: q?.tp ?? '', level: q?.level ?? '', indicator: q?.indicator ?? '', difficulty: q?.difficulty ?? '', solo: q?.solo ?? '' };
		editing = list;
		saved = 0;
		message = '';
		void focusPanel();
	}

	async function save(list: Change[] = changes) {
		if (!bank || busy || stale || locked || !list.length || (!preview && invalid)) return;
		confirming = false;
		busy = 'saving';
		message = '';
		try {
			const { revision, version } = bank;
			const count = list.length;
			const { data } = await apiRequest<Blueprint>(path, { method: 'PUT', body: { revision, version, changes: list } });
			if (!data?.questions?.length) throw new Error('Hasil penyimpanan tidak terbaca. Muat ulang kisi-kisi.');
			bank = data;
			changed = true;
			selected = [];
			unlinked = false;
			back();
			saved = count;
		} catch (err) {
			fail(err);
		} finally {
			busy = '';
		}
	}

	function search(q: BankQuestion) {
		return [q.bank_position, q.question_text, q.group_name, q.material, q.tp, tagLabel('level', q.level), q.indicator, tagLabel('difficulty', q.difficulty)].join(' ');
	}

	onMount(() => { void load(); });
</script>

{#snippet tags(data: Tags)}
	<dl>
		{#each fields as field}
			{#if data[field.key]}
				<div><dt>{field.label}</dt><dd>{tagLabel(field.key, data[field.key])}</dd></div>
			{/if}
		{/each}
	</dl>
{/snippet}

{#snippet question(q: BankQuestion)}
	<p class="muted">Soal {q.bank_position} · {typeLabel(q.question_type)}{q.group_name ? ' · ' + q.group_name : ''}</p>
	{#if q.question_text?.length > 160}
		{@const words = [...q.question_text]}
		<details class="mt-1">
			<summary>
				<span>{words.slice(0, 74).join('').replace(/\s+\S*$/, '')} … {words.slice(-54).join('').replace(/^\S*\s+/, '')}</span>
				<span class="expand">Lihat soal lengkap</span><span class="collapse-label">Ringkas soal</span>
			</summary>
			<p class="mt-1 whitespace-pre-wrap">{q.question_text}</p>
		</details>
	{:else}
		<p class="mt-1 font-medium">{q.question_text || 'Soal tanpa teks'}</p>
	{/if}
{/snippet}

<Modal open {title} size="xl" closeOnBackdrop={!busy && !preview && !editing.length} onclose={() => onclose(changed)}>
	<div class="editor t-sm" bind:this={panel} tabindex="-1">
		<div class="line">
			<div>
				<h3 class="t-body font-semibold">{name}</h3>
				{#if locked && !bank?.viewer}<p class="muted">Kisi-kisi bisa diubah lagi setelah ujian selesai.</p>{/if}
				{#if bank && !preview && !editing.length}
					<p class="muted">{linked} dari {questions.length} soal terisi</p>
				{/if}
			</div>
			{#if bank && !preview && !editing.length}
				<BlueprintDownload {path} {name} {questions} disabled={!!busy || stale} onfix={locked ? undefined : () => {}} />
			{/if}
		</div>
		{#if busy === 'loading'}
			<Spinner label="Memuat kisi-kisi…" />
		{:else if bank}
			{#if preview}
				<div class="actions" aria-label="Kecocokan soal" role="group">
					{#each filters as key}
						<button type="button" aria-pressed={filter === key} class="filter" onclick={() => (filter = key)}>
							{key === 'all' ? 'Semua' : statuses[key]} · {key === 'all' ? preview.length : preview.filter(r => r.status === key).length}
						</button>
					{/each}
				</div>
				<div class="list">
					{#if visibleRows.length}
						{#key filter}
							<PageWindow items={visibleRows} unit="baris" size={8}>
								{#snippet children(visible)}
									{#each visible as r}
										<div class="entry">
											<label class="check">
												<input type="checkbox" disabled={!!busy || stale || !r.editable} aria-label={'Baris ' + r.row.row + ', soal ' + r.row.bank_position} bind:checked={r.selected} />
											</label>
											<div>
												<p class:attention={r.status !== 'matched'} class="font-semibold">{statuses[r.status]} · Baris {r.row.row}</p>
												{#if r.question}
													{@render question(r.question)}
												{:else if r.row.bank_position > 0}
													<p>Soal {r.row.bank_position}</p>
												{/if}
												{#if !r.question && r.row.question_text}<p>{r.row.question_text}</p>{/if}
												{#if r.reason}<p class="muted mt-1">{r.reason}</p>{/if}
											</div>
											<div class="proposal">
												{#if r.question && r.editable && hasTags(r.question)}
													<p class="muted">Saat ini</p>{@render tags(r.question)}
													<p class="mt-2 font-semibold">Usulan</p>
												{/if}
												{@render tags(r.change)}
											</div>
										</div>
									{/each}
								{/snippet}
							</PageWindow>
						{/key}
					{:else}
						<p class="muted p-4">Tidak ada baris dalam kelompok ini.</p>
					{/if}
				</div>
			{:else if editing.length}
				{#if editing.length === 1}
					{@render question(editing[0]!)}
				{:else}
					<div>
						<p class="font-medium">{editing.length} soal dipilih</p>
						<p class="muted">Kosongkan kolom yang ingin dipertahankan.</p>
					</div>
				{/if}
				{#each fieldsFor(questions) as field (field.key)}
					{@const choices = choicesFor[field.key]}
					{#if choices}
						<Select label={field.label} hint={field.hint} bind:value={input[field.key]} disabled={!!busy || stale}
							options={[{ value: '', label: editing.length > 1 ? 'Tidak diubah' : 'Belum dipilih' }, ...choices]} />
					{:else}
					<label class="grid gap-1">
						<span class="font-medium">{field.label}</span>
						{#if field.hint}<span class="muted">{field.hint}</span>{/if}
						<textarea rows={field.key === 'material' ? 1 : 2} bind:value={input[field.key]} disabled={!!busy || stale}></textarea>
						{#if [...input[field.key].trim()].length > field.limit}
							<span role="alert" class="attention">Maksimal {field.limit} huruf.</span>
						{/if}
					</label>
					{/if}
				{/each}
			{:else}
				{#if !locked}
					<div class="line sheet">
						<div>
							<p class="font-semibold">Isi lewat Excel</p>
							<p class="attention">Lembar isian memuat bagian soal ujian. Jangan dibagikan ke siswa.</p>
						</div>
						<div class="actions">
							<Button variant="secondary" size="sm" onclick={download} disabled={!!busy || stale} loading={busy === 'template'}>
								<Icon name="download" size={16} /> Unduh lembar isian guru
							</Button>
							<input type="file" class="hidden" aria-label="Lembar isian guru" accept=".xlsx" bind:this={source} onchange={readFile} />
							<Button variant="secondary" size="sm" onclick={() => source?.click()} disabled={!!busy || stale} loading={busy === 'reading'}>
								<Icon name="upload" size={16} /> Unggah lembar isian
							</Button>
						</div>
					</div>
				{/if}
				<div class="line">
					{#if suggestions.length}
						<p>{suggestions.length} soal berubah saat diganti. Tinjau kisi-kisi lamanya.</p>
						<Button size="sm" variant="secondary" disabled={!!busy || stale} onclick={() => save(suggestions)}>Pakai semua kisi-kisi lama</Button>
					{/if}
					{#if linked && linked < questions.length}
						<label class="inline-flex items-center gap-2"><input type="checkbox" bind:checked={unlinked} onchange={() => (selected = [])} /> Belum terisi</label>
					{/if}
				</div>
				<div class="list">
					<PageWindow items={listing} unit="soal" placeholder="Cari soal, materi, atau tujuan" searchText={search} size={10}>
						{#snippet children(visible)}
							{#each visible as q (q.question_id)}
								<div class="entry" class:locked>
									{#if !locked}
									<label class="check">
										<input type="checkbox" aria-label={'Pilih soal ' + q.bank_position} disabled={!!busy || stale} checked={selected.includes(q.question_id)}
											onchange={e => (selected = e.currentTarget.checked ? [...selected, q.question_id] : selected.filter(id => id !== q.question_id))} />
									</label>
									{/if}
									<div>{@render question(q)}</div>
									<div class="proposal">
										{#if hasTags(q)}{@render tags(q)}{:else if !q.suggestion}<p class="muted">Belum terisi</p>{/if}
										{#if q.suggestion && suggestions.some(s => s.question_id === q.question_id)}
											<div class="old">
												<p class="attention mb-1 font-medium">Dari soal lama</p>
												{@render tags(q.suggestion)}
												<button type="button" class="mt-1 min-h-9 font-medium text-[var(--accent)] hover:underline" disabled={!!busy || stale}
													onclick={() => save(suggestions.filter(s => s.question_id === q.question_id))}>Pakai</button>
											</div>
										{/if}
									</div>
									{#if !locked}<Button variant="secondary" size="sm" disabled={!!busy || stale} aria-label={'Ubah soal ' + q.bank_position} onclick={() => edit([q])}>Ubah</Button>{/if}
								</div>
							{/each}
						{/snippet}
					</PageWindow>
				</div>
			{/if}
		{/if}
	</div>
	{#snippet footer()}
		{#if message}
			<p role="alert" class="t-sm w-full text-[var(--status-danger)] break-words">{message}</p>
		{/if}
		{#if stale || !bank}
			<Button variant="secondary" size="sm" onclick={() => onclose(changed)} disabled={!!busy}>Tutup</Button>
			<Button size="sm" onclick={load} disabled={!!busy}>Muat ulang</Button>
		{:else if preview || editing.length}
			{#if preview}
				<div class="mr-auto flex flex-wrap items-center gap-related">
					<span class="t-sm" role="status">Total: {changes.length} soal</span>
					{#if changes.length > 1}
						<button type="button" class="t-sm text-[var(--accent)]" disabled={!!busy}
							onclick={() => preview?.forEach(r => (r.selected = false))}>Batal pilih semua</button>
					{/if}
				</div>
			{/if}
			<Button variant="secondary" size="sm" disabled={!!busy} onclick={back}>Batal</Button>
			<Button size="sm" loading={busy === 'saving'} disabled={!changes.length || !!busy || (!preview && invalid)}
				onclick={() => { if (!preview && (removed || editing.length > 1)) confirming = true; else void save(); }}>
				Simpan{preview || editing.length > 1 ? ' ' + changes.length + ' soal' : ''}
			</Button>
		{:else}
			{#if saved && !selected.length && !message}
				<p role="status" class="t-sm mr-auto text-[var(--status-success)]">{saved} soal tersimpan.</p>
			{/if}
			{#if selected.length}
				<Button size="sm" variant="ghost" disabled={!!busy} onclick={() => (selected = [])}>Batal pilih</Button>
				<Button size="sm" disabled={!!busy} onclick={() => edit(questions.filter(q => selected.includes(q.question_id)))}>Ubah {selected.length} soal</Button>
			{/if}
			<Button size="sm" variant="secondary" disabled={!!busy} onclick={() => onclose(changed)}>Tutup</Button>
		{/if}
	{/snippet}
</Modal>
<ConfirmDialog bind:open={confirming} title={removed ? 'Hapus isian yang dikosongkan?' : 'Terapkan perubahan ke ' + changes.length + ' soal?'}
	message={removed ? 'Isian yang dikosongkan akan dihapus dari kisi-kisi soal ini.' : 'Isian baru akan menggantikan isian lama pada soal yang dipilih. Kolom kosong tidak berubah.'}
	confirmLabel="Simpan perubahan" variant="primary" onconfirm={() => save()} />

<style>
	.editor { display: grid; grid-template-columns: minmax(0,1fr); gap: var(--spacing-field); outline: none; overflow-wrap: anywhere; container-type: inline-size; }
	.line, .actions, .check { display: flex; flex-wrap: wrap; align-items: center; gap: var(--spacing-related); }
	.line { justify-content: space-between; gap: var(--spacing-compact); }
	.line > * { min-width: 0; }
	.sheet { border: 1px solid var(--border-default); border-radius: .75rem; background: var(--bg-canvas); padding: var(--spacing-compact) var(--spacing-field); }
	.muted, dt { color: var(--text-muted); }
	.attention { color: var(--status-warning); }
	.list { max-height: min(52dvh, 32rem); overflow: auto; overscroll-behavior: contain; border: 1px solid var(--border-default); border-radius: .75rem; }
	.entry { display: grid; grid-template-columns: auto minmax(0,1.2fr) minmax(0,1fr) auto; align-items: start; gap: var(--spacing-compact); padding: var(--spacing-field); }
	.entry.locked { grid-template-columns: minmax(0,1.2fr) minmax(0,1fr); }
	.entry + .entry { border-top: 1px solid var(--border-default); }
	.check { min-height: 2.25rem; cursor: pointer; }
	input[type=checkbox] { accent-color: var(--accent); width: 1.125rem; height: 1.125rem; }
	dl { display: grid; gap: var(--spacing-label); }
	dt { font-size: var(--text-dense); }
	summary { cursor: pointer; font-weight: 500; list-style: none; }
	summary .expand, summary .collapse-label { display: block; color: var(--accent); padding-block: var(--spacing-label); }
	details:not([open]) .collapse-label, details[open] .expand, details[open] summary span:first-child { display: none; }
	.filter { min-height: 2.25rem; border-bottom: 2px solid transparent; padding-inline: var(--spacing-label); color: var(--text-secondary); }
	.filter[aria-pressed=true] { border-color: var(--accent); color: var(--accent); font-weight: 600; }
	.old { border-radius: .5rem; background: var(--status-warning-soft); padding: var(--spacing-related) var(--spacing-compact); }
	textarea { border: 1px solid var(--border-control); border-radius: .5rem; background: var(--bg-surface); padding: var(--spacing-compact); width: 100%; }
	@container (max-width: 36rem) {
		.entry { grid-template-columns: auto minmax(0,1fr) auto; padding: var(--spacing-compact); gap: var(--spacing-related); }
		.entry.locked { grid-template-columns: minmax(0,1fr); }
		.locked .proposal { grid-column: 1; }
		.proposal { grid-column: 2/-1; grid-row: 2; }
		.list { max-height: 43dvh; }
		.actions { gap: var(--spacing-label); }
	}
</style>
