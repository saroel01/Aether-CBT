<script module lang="ts">
	import type { TeacherPackage as StoredPackage } from '#lib/utils/teaching.js';
	export type UploadResult = Pick<StoredPackage, 'id' | 'nama' | 'check_warnings'>;
</script>

<script lang="ts">
	import { onMount, untrack } from 'svelte';
	import { authState } from '#lib/stores/auth.svelte.js';
	import { apiRequest, apiUploadWithProgress } from '#lib/api/client.js';
	import Button from '#lib/components/ui/Button.svelte';
	import Input from '#lib/components/ui/Input.svelte';
	import Modal from '#lib/components/ui/Modal.svelte';
	import { isPackageCheck, zipIssue, type PackageCheck } from '#lib/utils/packageCheck.js';
	import CheckReport from './CheckReport.svelte';
	import ClassPicker from './ClassPicker.svelte';
	import UploadSteps from './UploadSteps.svelte';
	import { ApiError, getErrorMessage } from '#lib/utils/errors.js';
	import { coveringPackages, initialClasses, mixesGrades, reconcileTeachingUpload, termLabel, type ClassChoice, type Group, type TeacherPackage } from '#lib/utils/teaching.js';

	const { admin, group, choices, packages, packageBase, oncancel, onsaved }: {
		admin: boolean;
		group: Group;
		choices: ClassChoice[];
		packages: TeacherPackage[];
		packageBase: string;
		oncancel: () => void;
		onsaved: (pkg: UploadResult) => void;
	} = $props();
	let selected = $state<number[]>(untrack(() => initialClasses(choices)));
	let name = $state('');
	let zip = $state<File>();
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

	const chosen = $derived(choices.filter(c => selected.includes(c.id)));
	const defaultName = $derived([group.scope.subject_name, chosen[0]?.grade].filter(Boolean).join(' '));
	const ids = $derived(chosen.map(c => c.id));
	const covering = $derived(coveringPackages(packages, group.scope, chosen));
	const invalid = $derived(zip && (!/\.zip$/i.test(zip.name) || !zip.size) ? 'Pilih berkas ZIP yang tidak kosong.'
		: mixesGrades(chosen) ? 'Soal bersama guru lain hanya untuk kelas di tingkat yang sama.' : '');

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
		if (admin) body.set('teacher_id', String(group.scope.teacher_id));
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
			onsaved({ id: data.id, nama: data.nama || name.trim() || zip.name, check_warnings: data.check_warnings });
		} catch (e) {
			if (!mounted) return;
			if (abort.signal.aborted || !(e instanceof ApiError) || e.status === 0 || e.status === 408 || e.status >= 500) {
				issue = 'Belum bisa dipastikan apakah soal tersimpan. Gunakan berkas dan isian yang sama untuk memeriksa sebelum mengunggah ulang.';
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
<Modal open title="Unggah soal" onclose={oncancel} closeOnBackdrop={!busy}>
	<form onsubmit={upload} class:teacher={!admin} class="grid min-w-0 grid-cols-1 gap-field">
		<div class="rounded-lg bg-[var(--bg-subtle)] px-4 py-3 [overflow-wrap:anywhere]">
			{#if admin}<p class="t-sm mb-1">Atas nama <strong>{group.scope.teacher_name}</strong></p>{/if}
			<p class="font-semibold">{group.scope.subject_name} <span class="t-sm font-normal text-[var(--text-secondary)]">· {termLabel(group.scope)}</span></p>
		</div>
		<ClassPicker {choices} bind:selected disabled={busy} />
		{#if covering.length}
			<div role="status" class="t-sm rounded-lg bg-[var(--status-warning-soft)] px-4 py-3 text-[var(--status-warning)]">
				{#each covering as c (c.pkg.id)}<p>{c.classNames} sudah punya soal <strong>{c.pkg.nama}</strong> dari {c.pkg.teacher_name}.</p>{/each}
			</div>
		{/if}
		<Input label="Nama soal (opsional)" bind:value={name} placeholder={defaultName ? 'Kosongkan untuk memakai: ' + defaultName : 'Contoh: Ujian akhir semester'} disabled={busy} />
		<label class="file">Berkas soal (.zip) dari Quiz Crafter atau iSpring
			<span class="pick"><span>Pilih ZIP</span><span class:truncate={admin}>{zip?.name || 'Belum dipilih'}</span></span>
			<input class="sr-only" aria-label="Berkas soal (.zip) dari Quiz Crafter atau iSpring" type="file" accept=".zip" required disabled={busy} onchange={e => { zip = e.currentTarget.files?.[0]; issue = ''; }} />
		</label>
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
			<Button type="submit" disabled={!ids.length || !zip || !!invalid} loading={busy}>Unggah soal</Button>
		</div>
	</form>
</Modal>
{/if}

<style>
	.file { font-size: var(--text-sm); font-weight: 500; color: var(--text-secondary); }
	.pick { border-radius: .625rem; border: 1px solid var(--border-control); cursor: pointer; }
	.file { display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--spacing-label); }
	.pick { display: grid; grid-template-columns: auto minmax(0,1fr); align-items: center; overflow: hidden; font-weight: 400; padding-right: var(--spacing-related); }
	.file:has(:focus-visible) .pick { outline: 2px solid var(--accent); }
	.pick span:first-child { padding: var(--spacing-compact); margin-right: var(--spacing-compact); cursor: pointer; background: var(--bg-subtle); color: var(--text-primary); font-weight: 500; }
	.teacher { --field-label-gap: var(--spacing-label); }
	.teacher .pick { border-radius: .75rem; padding-right: var(--spacing-compact); }
	.teacher .pick span:first-child { align-self: stretch; display: flex; align-items: center; color: var(--accent); font-weight: 600; }
	.teacher .pick span:last-child { padding-block: var(--spacing-related); overflow-wrap: anywhere; }
	.teacher .submit { margin-top: var(--spacing-related); }
	@media (max-width: 22rem) {
		.teacher .submit :global(button) { padding-inline: var(--spacing-related); }
	}
</style>
