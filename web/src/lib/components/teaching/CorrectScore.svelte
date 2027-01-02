<script module lang="ts">
	interface Version { version: number; mode: 'key' | 'all' | 'none'; correct: string[]; reason: string; actor_name: string; at: string }
	interface Correction {
		question_text: string; question_type: string; choices: string[]; correct: string[]; multiple: boolean;
		students: number; blocked: '' | 'running' | 'transfer'; history: Version[];
	}
	interface Effect { students: number; raised: number; lowered: number; ability?: boolean; changed?: number }
</script>

<script lang="ts">
	import { onMount } from 'svelte';
	import { apiRequest } from '#lib/api/client.js';
	import LoadIssue from '#lib/components/admin/LoadIssue.svelte';
	import Button from '#lib/components/ui/Button.svelte';
	import Modal from '#lib/components/ui/Modal.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';
	import { getErrorMessage } from '#lib/utils/errors.js';
	import { formatDateTime } from '#lib/utils/format.js';

	const { path, onclose }: { path: string; onclose: (saved: boolean) => void } = $props();
	let data = $state.raw<Correction>();
	let loadIssue = $state('');
	let mode = $state<'key' | 'all' | 'none'>('all');
	let picked = $state<string[]>([]);
	let reason = $state('');
	let impact = $state.raw<Effect>();
	let issue = $state('');
	let saving = $state(false);
	let ticket = 0;

	const latest = $derived(data?.history[0]);
	const active = $derived(latest && latest.mode !== 'none' ? latest : undefined);
	const currentKey = $derived(active?.mode === 'key' ? active.correct : data?.correct ?? []);
	const same = $derived(mode === (active?.mode ?? 'none') && (mode !== 'key' || sameList(picked, active?.correct ?? [])));
	const unchangedKey = $derived(mode === 'key' && !active && sameList(picked, data?.correct ?? []));
	const ready = $derived(!same && !unchangedKey && (mode !== 'key' || picked.length > 0));
	const words = { key: 'Kunci diganti', all: 'Benar untuk semua siswa', none: 'Koreksi dibatalkan' };

	function sameList(a: string[], b: string[]) { return a.length === b.length && a.every(v => b.includes(v)); }
	function request() { return { version: latest?.version ?? 0, mode, correct: mode === 'key' ? picked : [] }; }

	async function load() {
		loadIssue = '';
		data = undefined;
		try {
			const res = await apiRequest<Correction>(path);
			data = res.data;
			mode = active?.mode === 'key' || (!active && data.choices.length) ? 'key' : 'all';
			picked = [...currentKey];
		} catch (e) { loadIssue = getErrorMessage(e); }
	}

	// The impact is worked out by the server and shown before anything is saved.
	$effect(() => {
		if (!data || data.blocked || !data.students || !ready) { impact = undefined; return; }
		const body = request();
		const mine = ++ticket;
		issue = '';
		const timer = setTimeout(async () => {
			try {
				const res = await apiRequest<Effect>(path + '/preview', { method: 'POST', body, timeoutMs: 60_000 });
				if (mine === ticket) impact = res.data;
			} catch (e) {
				if (mine === ticket) { impact = undefined; issue = getErrorMessage(e); }
			}
		}, 250);
		return () => { clearTimeout(timer); ticket++; impact = undefined; };
	});

	async function save() {
		if (!ready || !reason.trim() || saving) return;
		saving = true;
		issue = '';
		try {
			await apiRequest<Effect>(path, { method: 'POST', body: { ...request(), reason: reason.trim() }, timeoutMs: 60_000 });
			onclose(true);
		} catch (e) { issue = getErrorMessage(e); }
		finally { saving = false; }
	}

	onMount(() => { void load(); });
</script>

<Modal open title="Koreksi nilai" onclose={() => onclose(false)} closeOnBackdrop={!saving}>
	{#if loadIssue}
		<LoadIssue message={loadIssue} retry={load} />
	{:else if !data}
		<Spinner label="Memuat soal…" />
	{:else}
		<div class="grid min-w-0 gap-field [overflow-wrap:anywhere]">
			<p class="t-body max-h-40 overflow-auto whitespace-pre-wrap font-medium">{data.question_text || 'Soal tanpa teks'}</p>
			{#if data.blocked}
				<p role="status" class="t-sm rounded-lg bg-[var(--status-warning-soft)] p-3 text-[var(--status-warning)]">{data.blocked === 'running'
					? 'Ujian dengan soal ini sedang berlangsung. Koreksi nilai setelah ujian selesai.'
					: 'Hasil ujian ini masih di server lain. Kembalikan hasilnya dulu, lalu koreksi di sini.'}</p>
			{:else if !data.students}
				<p role="status" class="t-sm text-[var(--text-secondary)]">Belum ada siswa yang mengerjakan soal ini.</p>
			{:else}
				<fieldset class="grid gap-related" disabled={saving}>
					<legend class="t-sm mb-1 font-medium text-[var(--text-secondary)]">Cara mengoreksi</legend>
					{#if data.choices.length}
						<label class="mode"><input type="radio" value="key" bind:group={mode} />Ganti kunci jawaban</label>
						{#if mode === 'key'}
							<div class="choices" role="group" aria-label="Jawaban yang benar">
								{#each data.choices as choice, i (i)}
									<label class="choice" class:chosen={picked.includes(choice)}>
										{#if data.multiple}
											<input type="checkbox" value={choice} bind:group={picked} />
										{:else}
											<input type="radio" name="kunci" checked={picked.includes(choice)} onchange={() => picked = [choice]} />
										{/if}
										<span class="min-w-0 flex-1">{choice}</span>
										{#if data.correct.includes(choice)}<span class="t-dense shrink-0 text-[var(--text-muted)]">Kunci di soal</span>{/if}
									</label>
								{/each}
							</div>
						{/if}
					{/if}
					<label class="mode"><input type="radio" value="all" bind:group={mode} />Benar untuk semua siswa yang mendapat soal ini</label>
					{#if active}<label class="mode"><input type="radio" value="none" bind:group={mode} />Batalkan koreksi, kembali ke nilai semula</label>{/if}
				</fieldset>
				{#if ready}
					<p role="status" class="t-sm rounded-lg bg-[var(--bg-subtle)] p-3">
						{#if impact}
							{#if impact.ability}Dari {impact.students} siswa yang mendapat soal ini, <strong>{impact.changed ?? 0} siswa</strong> berubah tingkatnya.{:else}Dari {impact.students} siswa yang mendapat soal ini, <strong>{impact.raised} nilai naik</strong> dan <strong>{impact.lowered} nilai turun</strong>.{/if}
						{:else if !issue}Menghitung pengaruhnya…{:else}Pengaruhnya belum bisa dihitung.{/if}
					</p>
					<label class="grid gap-1">
						<span class="t-sm font-medium text-[var(--text-secondary)]">Alasan</span>
						<textarea rows="2" maxlength="500" bind:value={reason} disabled={saving} placeholder="Contoh: kunci tertukar dengan pilihan C"></textarea>
					</label>
				{/if}
			{/if}
			{#if issue}<p role="alert" class="t-sm text-[var(--status-danger)]">{issue}</p>{/if}
			{#if data.history.length}
				<section class="border-t border-[var(--border-default)] pt-field">
					<h3 class="t-sm mb-related font-semibold">Riwayat koreksi</h3>
					<ol class="grid gap-compact">
						{#each data.history as h (h.version)}
							<li class="t-sm">
								<p class="font-medium">{words[h.mode]}{h.mode === 'key' ? ' menjadi ' + h.correct.join('; ') : ''}</p>
								<p class="text-[var(--text-secondary)]">{h.reason}</p>
								<p class="text-[var(--text-muted)]">{h.actor_name}, {formatDateTime(h.at)}</p>
							</li>
						{/each}
					</ol>
				</section>
			{/if}
		</div>
	{/if}
	{#snippet footer()}
		<Button variant="secondary" size="sm" disabled={saving} onclick={() => onclose(false)}>Tutup</Button>
		{#if data && !data.blocked && data.students}
			<Button size="sm" loading={saving} disabled={!ready || !impact || !reason.trim()} onclick={save}>{mode === 'none' ? 'Batalkan koreksi' : 'Simpan koreksi'}</Button>
		{/if}
	{/snippet}
</Modal>

<style>
	.mode, .choice { display: flex; align-items: center; gap: var(--spacing-related); min-height: 2.5rem; cursor: pointer; font-size: var(--text-body, .9375rem); }
	.choices { display: grid; gap: var(--spacing-label); padding-left: 1.625rem; }
	.choice { border: 1px solid var(--border-control); border-radius: .625rem; padding: .375rem .75rem; }
	.chosen { border-color: var(--accent); background: var(--accent-soft); }
	input { flex-shrink: 0; width: 1.125rem; height: 1.125rem; accent-color: var(--accent); }
	textarea { width: 100%; border: 1px solid var(--border-control); border-radius: .5rem; background: var(--bg-surface); padding: var(--spacing-compact); }
	@media (pointer: coarse) { .mode, .choice { min-height: 2.75rem; } }
</style>
