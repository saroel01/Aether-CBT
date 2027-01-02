<script module lang="ts">
	import type { Solution } from '#lib/components/exam/QuestionSheet.svelte';
	import type { Question } from '#lib/exam/sheet.js';

	export interface PackageQuestion extends Question {
		question_id: string;
		bank_position?: number;
		group_name: string;
		needs_points?: boolean;
		own_points?: boolean;
		solution?: Solution;
		explanation?: Passage;
		rubric?: string;
	}
</script>

<script lang="ts">
	import { onMount, tick } from 'svelte';
	import { apiPicture, apiRequest } from '#lib/api/client.js';
	import { QuestionFiles } from '#lib/exam/files.svelte.js';
	import { countQuestions, filesOf, numbering, plain, typeName, type Passage } from '#lib/exam/sheet.js';
	import ExamFrame from '#lib/components/exam/ExamFrame.svelte';
	import Glyph from '#lib/components/exam/Glyph.svelte';
	import QuestionSheet from '#lib/components/exam/QuestionSheet.svelte';
	import SheetDialog from '#lib/components/exam/SheetDialog.svelte';
	import TextSize from '#lib/components/exam/TextSize.svelte';
	import { tagLabel, type BankQuestion } from '#lib/utils/blueprint.js';
	import { getErrorMessage } from '#lib/utils/errors.js';
	import { lockBodyScroll } from '#lib/utils/platform.js';

	const { path, name, classes = '', onclose }: { path: string; name: string; classes?: string; onclose: (changed: boolean) => void } = $props();
	let busy = $state(true);
	let issue = $state('');
	let questions = $state.raw<PackageQuestion[]>([]);
	let passages = $state.raw<Passage[]>([]);
	let labels = $state.raw(new Map<string, BankQuestion>());
	let mayShowKey = $state(false);
	let canEdit = $state(false);
	let showKey = $state(true);
	let index = $state(0);
	let search = $state('');
	let desktop = $state(false);
	let scale = $state(1);
	let listOpen = $state(false);
	let points = $state('');
	let saving = $state(false);
	let saveIssue = $state('');
	let changed = false;
	let box = $state<HTMLDialogElement>();
	const files = new QuestionFiles((file, signal) => apiPicture(path + '/files/' + file, signal));
	const q = $derived(questions[index]);
	const reveal = $derived(mayShowKey && showKey);
	const label = $derived(q && labels.get(q.question_id));
	const number = new Intl.NumberFormat('id-ID', { maximumFractionDigits: 2 });
	const names = $derived(numbering(questions));
	const groups = $derived.by(() => {
		const word = search.trim().toLowerCase();
		const out: { name: string; items: { i: number; text: string; needs: boolean }[] }[] = [];
		questions.forEach((x, i) => {
			const text = plain(x.html) || typeName(x.type);
			if (word && !`${names[i]!.mark} ${text} ${typeName(x.type)} ${x.group_name}`.toLowerCase().includes(word)) return;
			if (out.at(-1)?.name !== x.group_name) out.push({ name: x.group_name, items: [] });
			out.at(-1)!.items.push({ i, text, needs: !!x.needs_points });
		});
		return out;
	});

	async function load(): Promise<void> {
		busy = true;
		issue = '';
		try {
			const [{ data }, plan] = await Promise.all([
				apiRequest<{ show_key: boolean; can_edit: boolean; questions: PackageQuestion[]; passages?: Passage[] }>(path + '/questions'),
				// The question view works without a blueprint.
				apiRequest<{ questions: BankQuestion[] }>(path + '/blueprint').catch(() => null)
			]);
			passages = data.passages ?? [];
			questions = data.questions ?? [];
			mayShowKey = data.show_key;
			canEdit = data.can_edit;
			labels = new Map((plan?.data.questions ?? []).map(b => [b.question_id, b]));
			index = Math.min(index, Math.max(0, questions.length - 1));
		} catch (e) { issue = getErrorMessage(e); }
		finally { busy = false; }
	}

	function go(i: number): void {
		listOpen = false;
		if (i < 0 || i >= questions.length) return;
		index = i;
		points = saveIssue = '';
		void tick().then(() => {
			box?.querySelector('main')?.scrollTo({ top: 0 });
			box?.querySelector('.side [aria-current]')?.scrollIntoView({ block: 'nearest' });
		});
	}

	async function savePoints(e: SubmitEvent): Promise<void> {
		e.preventDefault();
		if (!q || saving) return;
		const value = Number(points.replace(',', '.'));
		if (!(value > 0)) { saveIssue = 'Isi angka lebih dari 0.'; return; }
		saving = true;
		saveIssue = '';
		try {
			await apiRequest(path + '/essay-points', { method: 'PUT', body: { points: { [q.question_id]: value } } });
			changed = true;
			points = '';
			await load();
		} catch (err) { saveIssue = getErrorMessage(err); }
		finally { saving = false; }
	}

	// Only what the open question and its neighbours need.
	$effect(() => {
		for (const x of [q, questions[index + 1], questions[index - 1]]) {
			if (!x) continue;
			for (const file of filesOf(x, x.passage === undefined ? undefined : passages[x.passage])) void files.load(file);
		}
	});

	function keys(e: KeyboardEvent): void {
		if (e.defaultPrevented || listOpen || e.target instanceof HTMLInputElement || (e.target instanceof HTMLElement && e.target.closest('audio,video'))
			|| box?.querySelector('.soal [role=dialog]')) return;
		if (e.key === 'ArrowRight') go(index + 1);
		if (e.key === 'ArrowLeft') go(index - 1);
	}
	onMount(() => {
		const unlock = lockBodyScroll();
		box?.showModal();
		void load();
		return () => { unlock(); files.close(); };
	});
</script>

{#snippet list()}
	<div class="find"><Glyph name="find" /><input type="search" aria-label="Cari soal" placeholder="Cari soal" bind:value={search} /></div>
	<div class="qs">
		{#each groups as group, g (g)}
			{#if group.name}<h3>{group.name.replace(/^Question Group (?=\d+$)/, "Bagian ")}</h3>{/if}
			{#each group.items as item (item.i)}
				<button type="button" class="ql" aria-current={item.i === index ? 'true' : undefined} onclick={() => go(item.i)}>
					<b class="num">{names[item.i]!.mark}</b><span>{#if item.needs}<i class="perlu">Isi nilai.{' '}</i>{/if}{item.text}</span>
				</button>
			{/each}
		{:else}<p class="kosong">Tidak ada soal yang cocok.</p>{/each}
	</div>
{/snippet}

{#snippet head()}
	<button type="button" class="btn ic kembali" aria-label="Tutup" onclick={() => box?.close()}><Glyph name="x" /></button>
	<div class="pos num"><b>{names[index]?.name ?? 'Soal'}</b>{#if questions.length}<small>dari {countQuestions(questions)} soal</small>{/if}</div>
	<h1 class="ttl"><b>{name}</b><small>{[classes, questions.length ? countQuestions(questions) + ' soal' : ''].filter(Boolean).join(', ')}</small></h1>
	<span class="gap"></span>
	{#if mayShowKey}
		<button type="button" class="tog" role="switch" aria-checked={showKey} onclick={() => showKey = !showKey}>
			<span><i class="tk">Tampilkan{' '}</i>kunci</span><i></i>
		</button>
	{/if}
	<button type="button" class="dfs" aria-label="Daftar soal" disabled={!questions.length} onclick={() => listOpen = true}><Glyph name="grid" /><span>Daftar<i>{' soal'}</i></span></button>
{/snippet}

{#snippet side()}{#if questions.length}{@render list()}<TextSize bind:value={scale} class="g" />{/if}{/snippet}

{#snippet foot()}
	<button type="button" class="btn ic" aria-label="Soal sebelumnya" disabled={index === 0} onclick={() => go(index - 1)}><Glyph name="left" /></button>
	<button type="button" class="btn pri" disabled={index >= questions.length - 1} onclick={() => go(index + 1)}>Berikutnya<Glyph name="right" /></button>
{/snippet}

{#snippet info()}
	{#if q}
		<dl class="info">
			<dt>Jenis soal</dt><dd>{typeName(q.type)}</dd>
			{#if q.type !== 'info'}
				<dt>Nilai</dt>
				<dd>
					{#if q.points}<p>{number.format(q.points)} poin</p>{:else if !q.needs_points}<p>Tidak dinilai</p>{/if}
					{#if q.type === 'essay' && canEdit && (q.needs_points || q.own_points)}
						{#if q.needs_points}<p>Belum ada nilai maksimal. Isi dulu supaya jawaban siswa bisa dikoreksi.</p>{/if}
						<form class="nilai" onsubmit={savePoints}>
							<input inputmode="decimal" aria-label="Nilai maksimal" placeholder={q.points ? number.format(q.points) : '10'} bind:value={points} autocomplete="off" />
							<button type="submit" class="btn" disabled={saving || !points.trim()}>{q.needs_points ? 'Simpan nilai' : 'Ubah nilai'}</button>
						</form>
						{#if saveIssue}<p class="salah" role="alert">{saveIssue}</p>{/if}
					{:else if q.needs_points}<p>Belum ada nilai maksimal, jadi jawabannya tidak ikut dinilai.</p>{/if}
				</dd>
			{/if}
			{#if reveal && (q.solution?.partial || q.solution?.penalty)}
				<dt>Penilaian</dt>
				<dd>
					{#if q.solution.partial}<p>Jawaban yang benar sebagian mendapat sebagian nilai.</p>{/if}
					{#if q.solution.penalty}<p>Jawaban salah mengurangi {number.format(q.solution.penalty)} poin.</p>{/if}
				</dd>
			{/if}
			{#if reveal && q.rubric}<dt>Pedoman penilaian</dt><dd class="whitespace-pre-wrap">{q.rubric}</dd>{/if}
			{#if label?.indicator}<dt>Indikator soal</dt><dd>{label.indicator}</dd>{/if}
			{#if label?.level}<dt>Level kognitif</dt><dd>{tagLabel('level', label.level)}</dd>{/if}
		</dl>
	{/if}
{/snippet}

{#snippet overlay()}
	{#if listOpen}
		<SheetDialog title="Daftar soal" onclose={() => listOpen = false}>{@render list()}<TextSize bind:value={scale} /></SheetDialog>
	{/if}
{/snippet}

<svelte:window onkeydown={keys} />

<dialog bind:this={box} class="layar-soal" aria-label="Soal {name}" onclose={() => onclose(changed)}
	oncancel={e => { if (box?.querySelector('.soal [role=dialog]')) e.preventDefault(); }}>
	<ExamFrame {head} {side} {foot} {overlay} bind:desktop {scale} mode={reveal ? 'guru kunci' : 'guru'} label="Isi soal">
		{#if q}
			{#key q.question_id}
				<QuestionSheet question={q} passage={q.passage === undefined ? undefined : passages[q.passage]} number={q.type === 'info' ? '' : names[index]!.mark} explanation={reveal ? q.explanation : undefined} {files} {desktop} solution={reveal ? q.solution : undefined} {info} />
			{/key}
		{:else if busy}<p class="memuat" role="status">Memuat soal…</p>
		{:else}
			<div class="memuat" role="alert"><div><p>{issue || 'Paket ini tidak berisi soal.'}</p>{#if issue}<button type="button" class="btn" onclick={load}>Coba lagi</button>{/if}</div></div>
		{/if}
	</ExamFrame>
</dialog>

<style>
	.layar-soal { width: 100vw; height: 100dvh; max-width: none; max-height: none; margin: 0; padding: 0; border: 0; overflow: hidden; background: var(--bg-exam-stage); color: var(--text-primary); }
	.layar-soal::backdrop { background: var(--bg-exam-stage); }
</style>
