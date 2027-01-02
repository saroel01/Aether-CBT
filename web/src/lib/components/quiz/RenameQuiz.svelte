<script lang="ts">
	import { untrack } from 'svelte';
	import { apiRequest } from '#lib/api/client.js';
	import { getErrorMessage } from '#lib/utils/errors.js';
	import { readKkm, type Quiz } from '#lib/utils/quiz.js';
	import ScreenChoice from '#lib/components/exam/ScreenChoice.svelte';
	import Button from '#lib/components/ui/Button.svelte';
	import Input from '#lib/components/ui/Input.svelte';
	import Modal from '#lib/components/ui/Modal.svelte';

	const { root, fixedKkm, onclose, onsaved }: {
		root: Quiz;
		/** A remedial was already made for this KKM. */
		fixedKkm: boolean;
		onclose: () => void;
		onsaved: () => void;
	} = $props();
	let name = $state(untrack(() => root.name));
	let kkm = $state(untrack(() => String(root.kkm).replace('.', ',')));
	let screen = $state(untrack(() => root.screen ?? 'cbt'));
	let animate = $state(untrack(() => root.animate ?? false));
	let counted = $state(untrack(() => root.counted ?? false));
	let busy = $state(false);
	let issue = $state('');
	const ready = $derived(Boolean(name.trim()) && readKkm(kkm) !== null);

	async function save(e: SubmitEvent): Promise<void> {
		e.preventDefault();
		if (!ready || busy) return;
		busy = true;
		issue = '';
		try {
			await apiRequest(`/teacher/quizzes/${root.id}`, { method: 'PUT', body: { name: name.trim(), kkm: readKkm(kkm), ...(root.crafter && !root.screen_locked && { screen, animate }), ...(root.practice && { counted }) } });
			onsaved();
		} catch (err) { issue = getErrorMessage(err, 'Perubahan belum tersimpan.'); }
		finally { busy = false; }
	}
</script>

<Modal open title={root.crafter ? 'Ubah ulangan' : 'Ubah nama dan KKM'} size="sm" {onclose} closeOnBackdrop={!busy}>
	<form id="rename-quiz" class="grid gap-field" onsubmit={save}>
		<Input label="Nama ulangan" hint="Nama ini terlihat oleh siswa." bind:value={name} maxlength={120} required disabled={busy} />
		{#if !root.ability}<Input label="KKM" type="text" inputmode="decimal" maxlength={5} bind:value={kkm} required disabled={busy || fixedKkm}
			hint={fixedKkm ? 'Remedialnya sudah dibuat, jadi KKM tidak bisa diubah lagi.' : 'Nilai siswa tetap. Yang berubah hanya siapa yang tuntas.'}
			error={kkm && readKkm(kkm) === null ? 'Isi antara 0 dan 100.' : ''} />{/if}
		{#if root.crafter}<ScreenChoice bind:screen bind:animate bind:counted practice={root.practice} path={`/teacher/teaching/packages/${root.package_id}`} name={root.package_name} locked={root.screen_locked} disabled={busy} />{/if}
		{#if issue}<p role="alert" class="t-sm text-[var(--status-danger)]">{issue}</p>{/if}
	</form>
	{#snippet footer()}
		<Button variant="secondary" disabled={busy} onclick={onclose}>Batal</Button>
		<Button type="submit" form="rename-quiz" disabled={!ready} loading={busy}>Simpan</Button>
	{/snippet}
</Modal>
