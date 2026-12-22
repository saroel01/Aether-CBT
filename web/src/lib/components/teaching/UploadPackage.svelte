<script module lang="ts">
	import type { TeacherPackage as StoredPackage } from '#lib/utils/teaching.js';
	export type UploadResult = Pick<StoredPackage, 'id' | 'nama' | 'check_warnings'>;
</script>

<script lang="ts">
	import { onMount } from 'svelte';
	import { authState } from '#lib/stores/auth.svelte.js';
	import { apiRequest, apiUploadWithProgress } from '#lib/api/client.js';
	import Button from '#lib/components/ui/Button.svelte';
	import Input from '#lib/components/ui/Input.svelte';
	import Modal from '#lib/components/ui/Modal.svelte';
	import { isPackageCheck, zipIssue, type PackageCheck } from '#lib/utils/packageCheck.js';
	import CheckReport from './CheckReport.svelte';
	import UploadSteps from './UploadSteps.svelte';
	import { ApiError, getErrorMessage } from '#lib/utils/errors.js';
	import { reconcileTeachingUpload, termLabel, type Group } from '#lib/utils/teaching.js';

	const { admin, group, packageBase, oncancel, onsaved }: {
		admin: boolean;
		group: Group;
		packageBase: string;
		oncancel: () => void;
		onsaved: (pkg: UploadResult, file?: File) => void;
	} = $props();
	let selected = $state<number[]>([]);
	let name = $state('');
	let zip = $state<File>();
	let excel = $state<File>();
	let source = $state<HTMLInputElement>();
	let busy = $state(false);
	let percent = $state(0);
	let issue = $state('');
	let checking = $state(false);
	let controller: AbortController | undefined;
	let mounted = false;
	let rejected = $state.raw<{ report: PackageCheck; name: string }>();
	interface Pending { key: string; signature: string }
	let pending: Pending | undefined;
	let pendingFile: File | undefined;
	const storageKey = $derived('aether-teaching-upload:' + JSON.stringify([authState.user?.tenant_id, authState.role, authState.user?.id, group.key]));

	function remember(p: Pending | undefined) {
		pending = p;
		if (!p) pendingFile = undefined;
		try {
			if (p) sessionStorage.setItem(storageKey, JSON.stringify(p));
			else sessionStorage.removeItem(storageKey);
		} catch { /* no storage; keep the pending attempt for this dialog */ }
	}

	const invalid = $derived(zip && (!/\.zip$/i.test(zip.name) || !zip.size) ? 'Pilih berkas ZIP iSpring yang tidak kosong.'
		: excel && (!/\.xlsx$/i.test(excel.name) || !excel.size || excel.size > 5 * 1024 * 1024)
			? 'Kisi-kisi harus berupa berkas Excel (.xlsx) berukuran maksimal 5 MB.' : '');
	const ids = $derived(group.classes.filter(c => selected.includes(c.id)).map(c => c.id));

	async function upload(e: SubmitEvent) {
		e.preventDefault();
		if (!zip || busy || !ids.length || invalid) return;
		busy = true;
		issue = '';
		percent = 0;
		const signature = JSON.stringify([zip.name, zip.size, zip.lastModified, name.trim(), [...ids].sort((a,b) => a-b)]);
		const attempt = pending?.signature === signature ? pending : undefined;
		const key = attempt?.key ?? Array.from(crypto.getRandomValues(new Uint8Array(16)), b => b.toString(16).padStart(2, '0')).join('');
		if (!attempt) pendingFile = zip;
		const sameFile = pendingFile === zip;
		remember({ key, signature });
		const abort = new AbortController();
		controller = abort;
		const body = new FormData();
		body.set('assignment_ids', JSON.stringify(ids));
		body.set('file', zip);
		body.set('attempt', key);
		if (name.trim()) body.set('nama', name.trim());
		try {
			const data = await reconcileTeachingUpload(Boolean(attempt), async () => {
				checking = true;
				try {
					const { data } = await apiRequest<{ stored: false } | ({ stored: true } & UploadResult)>(packageBase + '/_attempt/' + key);
					if (data?.stored === false) return null;
					if (data?.stored !== true || !data.id || !data.nama) throw new Error('Status unggahan tidak dapat dipastikan.');
					return data;
				} finally { checking = false; }
			}, async () => {
				if (abort.signal.aborted) throw new ApiError('Unggahan dibatalkan.', 0);
				const { data } = await apiUploadWithProgress<UploadResult>(packageBase, body, p => percent = p, {
					signal: abort.signal, idleMs: 60_000,
				});
				return data;
			}, sameFile);
			if (!data?.id) throw new Error('Status unggahan tidak dapat dipastikan.');
			if (!mounted) return;
			remember(undefined);
			onsaved({ id: data.id, nama: data.nama || name.trim() || zip.name, check_warnings: data.check_warnings }, excel);
		} catch (e) {
			if (!mounted) return;
			if (abort.signal.aborted || !(e instanceof ApiError) || e.status === 0 || e.status === 408 || e.status >= 500) {
				issue = 'Belum bisa dipastikan apakah paket tersimpan. Gunakan berkas dan isian yang sama untuk memeriksa sebelum mengunggah ulang.';
			} else {
				if ((!attempt && [400,403,413,422].includes(e.status)) || (!sameFile && e.status === 409)) remember(undefined);
				if (e.status === 422 && isPackageCheck(e.data)) {
					rejected = { report: e.data, name: name.trim() || zip.name };
					zip = undefined;
				} else issue = zipIssue(e.status, e.message) ?? getErrorMessage(e);
			}
		} finally { busy = false; controller = undefined; }
	}

	onMount(() => {
		mounted = true;
		if (group.classes.length === 1) selected = [group.classes[0]!.id];
		try {
			const old = JSON.parse(sessionStorage.getItem(storageKey) ?? 'null');
			if (old && /^[a-f0-9]{32}$/.test(old.key) && typeof old.signature === 'string') pending = old;
		} catch { /* UI works without persistent browser storage */ }
		return () => { mounted = false; controller?.abort(); };
	});
</script>

{#if rejected}
<Modal open title="Hasil pemeriksaan" size="lg" onclose={oncancel}>
	<CheckReport report={rejected.report} name={rejected.name} refused />
	{#snippet footer()}
		<Button variant="secondary" onclick={oncancel}>Tutup</Button>
		<Button onclick={() => rejected = undefined}>Unggah hasil perbaikan</Button>
	{/snippet}
</Modal>
{:else}
<Modal open title="Unggah paket soal" onclose={oncancel} closeOnBackdrop={!busy}>
	<form onsubmit={upload} class:teacher={!admin} class="grid min-w-0 grid-cols-1 gap-field">
		<div class="rounded-lg bg-[var(--bg-subtle)] px-4 py-3 [overflow-wrap:anywhere]">
			{#if admin}<p class="t-sm mb-1">Atas nama <strong>{group.scope.teacher_name}</strong></p>{/if}
			<p class="font-semibold">{group.scope.subject_name} <span class="t-sm font-normal text-[var(--text-secondary)]">· {termLabel(group.scope)}</span></p>
		</div>
		<fieldset disabled={busy} class="min-w-0">
			<legend class="t-sm mb-1 font-medium text-[var(--text-secondary)]">Kelas tujuan</legend>
			<div class="flex max-h-36 flex-wrap gap-related overflow-auto py-1">
				{#each group.classes as c (c.id)}
					<label class="choice" class:chosen={selected.includes(c.id)}>
						<input type="checkbox" value={c.id} bind:group={selected} />{c.class_name}
					</label>
				{/each}
			</div>
		</fieldset>
		<Input label="Nama paket (opsional)" bind:value={name} placeholder="Contoh: Ujian akhir semester" disabled={busy} />
		<label class="file">Soal iSpring (.zip)
			<span class="pick"><span>Pilih ZIP</span><span class:truncate={admin}>{zip?.name || 'Belum dipilih'}</span></span>
			<input class="sr-only" aria-label="Soal iSpring (.zip)" type="file" accept=".zip" required disabled={busy} onchange={e => { zip = e.currentTarget.files?.[0]; issue = ''; }} />
		</label>
		<div class:optional={!admin} class="grid grid-cols-1 gap-field">
			<label class="file">Kisi-kisi Excel (.xlsx, opsional)
				<span class="pick"><span>Pilih Excel</span><span class:truncate={admin}>{excel?.name || 'Belum dipilih'}</span></span>
				<input class="sr-only" bind:this={source} aria-label="Kisi-kisi Excel (.xlsx, opsional)" type="file" accept=".xlsx" disabled={busy} onchange={e => { excel = e.currentTarget.files?.[0]; issue = ''; }} />
			</label>
			{#if excel}<button type="button" class="t-sm w-fit font-medium text-[var(--accent)]" disabled={busy} onclick={() => { excel = undefined; if (source) source.value = ''; issue = ''; }}>Lepas berkas Excel</button>{/if}
			<p class="t-sm text-[var(--text-secondary)]">{excel ? 'Paket disimpan lebih dulu. Periksa kecocokan kisi-kisi sebelum menyimpannya.' : 'Template Excel tersedia setelah paket diunggah.'}</p>
		</div>
		{#if invalid || issue}
			<p class="t-sm text-[var(--status-danger)]" role="alert">{invalid || issue}</p>
		{/if}
		{#if busy && checking}
			<div role="status" class="t-sm">Memeriksa status unggahan…</div>
		{:else if busy}
			<UploadSteps {percent} />
		{/if}
		<div class="submit flex flex-wrap justify-end gap-related">
			{#if busy && !checking}
				<Button variant="secondary" onclick={() => controller?.abort()}>Batalkan unggahan</Button>
			{:else}
				<Button variant="secondary" disabled={busy} onclick={oncancel}>Batal</Button>
			{/if}
			<Button type="submit" disabled={!ids.length || !zip || !!invalid} loading={busy}>{excel ? 'Unggah dan periksa' : 'Unggah soal'}</Button>
		</div>
	</form>
</Modal>
{/if}

<style>
	.choice, .file { font-size: var(--text-sm); font-weight: 500; color: var(--text-secondary); }
	.choice, .pick { border-radius: .625rem; border: 1px solid var(--border-control); cursor: pointer; }
	.choice { display: inline-flex; align-items: center; gap: var(--spacing-related); padding: var(--spacing-related) var(--spacing-compact); overflow-wrap: anywhere; }
	.choice input { width: 1rem; height: 1rem; accent-color: var(--accent); }
	.chosen { border-color: var(--accent); background: var(--accent-soft); color: var(--accent); }
	.file { display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--spacing-label); }
	.pick { display: grid; grid-template-columns: auto minmax(0,1fr); align-items: center; overflow: hidden; font-weight: 400; padding-right: var(--spacing-related); }
	.file:has(:focus-visible) .pick { outline: 2px solid var(--accent); }
	.pick span:first-child { padding: var(--spacing-compact); margin-right: var(--spacing-compact); cursor: pointer; background: var(--bg-subtle); color: var(--text-primary); font-weight: 500; }
	.teacher { --field-label-gap: var(--spacing-label); }
	.teacher .choice { min-height: 2.5rem; }
	.teacher .choice input { flex-shrink: 0; }
	.teacher .pick { border-radius: .75rem; padding-right: var(--spacing-compact); }
	.teacher .pick span:first-child { align-self: stretch; display: flex; align-items: center; color: var(--accent); font-weight: 600; }
	.teacher .pick span:last-child { padding-block: var(--spacing-related); overflow-wrap: anywhere; }
	.optional { gap: var(--spacing-related); }
	.optional button { min-height: 2rem; }
	.teacher .submit { margin-top: var(--spacing-related); }
	@media (max-width: 22rem) {
		.teacher .submit :global(button) { padding-inline: var(--spacing-related); }
	}
</style>
