<script lang="ts">
	import { apiDownloadBlob, apiRequest } from '#lib/api/client.js';
	import { toastState } from '#lib/stores/toast.svelte.js';
	import { getErrorMessage } from '#lib/utils/errors.js';
	import { formatDateTime, type SchoolTimezone } from '#lib/utils/format.js';
	import type { TryoutBook } from '#lib/utils/tryout.js';
	import Button from '#lib/components/ui/Button.svelte';
	import ConfirmDialog from '#lib/components/ui/ConfirmDialog.svelte';
	import Icon from '#lib/components/ui/Icon.svelte';
	import Modal from '#lib/components/ui/Modal.svelte';
	import Select from '#lib/components/ui/Select.svelte';
	import StatusBadge from '#lib/components/ui/StatusBadge.svelte';
	import Switch from '#lib/components/ui/Switch.svelte';

	/** What happens after a tryout: the practice IRT score, and what students get to see. */
	const { book, base, zone, teacher = false, onchange }: { book: TryoutBook; base: string; zone: SchoolTimezone; teacher?: boolean; onchange: () => Promise<void> } = $props();

	let busy = $state<'' | 'calculate' | 'show' | 'print'>('');
	let asking = $state(false);
	let hiding = $state(false);
	let printing = $state(false);
	let review = $state(true);
	let room = $state(0);

	const results = $derived(book.results);
	const calculated = $derived(results.calculations.length > 0);
	const stale = $derived(calculated && (results.calculations.length < book.tryout.parts.length || results.calculations.some((c) => c.stale)));
	const ready = $derived(results.calculations.filter((c) => c.state === 'ready').length);
	const essays = $derived(book.students.filter((s) => s.scores.some((x) => x.state === 'essay')).length);
	const subject = (session: number): string => book.tryout.parts.find((p) => p.session_id === session)?.subject ?? '';
	const skipped = $derived(results.calculations.filter((c) => c.state !== 'ready').map((c) =>
		`${subject(c.session_id)} tidak dihitung karena ${c.state === 'few_participants' ? `pesertanya ${c.participants}, sedangkan perlu paling sedikit 30` : 'soalnya terlalu sedikit'}.`));
	const latest = $derived(results.calculations.map((c) => c.calculated_at).sort().at(-1));

	async function act(kind: 'calculate' | 'show', run: () => Promise<unknown>, message: string): Promise<void> {
		if (busy) return;
		busy = kind;
		try {
			await run();
			asking = hiding = false;
			await onchange();
			toastState.success(message);
		} catch (e) { toastState.error(getErrorMessage(e, 'Belum berhasil. Coba lagi.')); }
		finally { busy = ''; }
	}
	const calculate = () => act('calculate', () => apiRequest(`${base}/calculation`, { method: 'POST', timeoutMs: 120_000 }), 'Skor IRT selesai dihitung.');
	const show = (shown: boolean) => act('show', () => apiRequest(`${base}/results`, { method: 'PUT', body: { shown, review }, timeoutMs: 120_000 }),
		shown ? 'Siswa sudah bisa melihat hasilnya.' : 'Hasil disembunyikan dari siswa.');

	async function print(): Promise<void> {
		busy = 'print';
		try {
			await apiDownloadBlob(`${base}/results/pdf${room ? `?class_id=${room}` : ''}`, 'hasil-tryout.pdf');
			printing = false;
		} catch (e) { toastState.error(getErrorMessage(e, 'Lembar hasil belum dapat dibuat.')); }
		finally { busy = ''; }
	}
	function ask(): void {
		review = results.review;
		asking = true;
	}
</script>

<section class="card overflow-hidden" aria-label="Hasil untuk siswa">
	<div class="step">
		<div class="min-w-0">
			<h3 class="t-body font-semibold">Skor IRT latihan</h3>
			{#if stale}<p class="t-body mt-1 font-medium text-[var(--status-warning)]">Jawaban atau kunci berubah setelah skor dihitung.{#if !teacher}{' '}Hitung ulang supaya skornya sesuai.{/if}</p>
			{:else if calculated}<p class="t-sm mt-1 text-[var(--text-secondary)]">{ready ? `Dihitung ${latest ? formatDateTime(latest, zone) : ''}. Lihat di tabel nilai di bawah.` : 'Belum ada mapel yang bisa dihitung.'}</p>
			{:else}<p class="t-sm mt-1 text-[var(--text-secondary)]">Mengenalkan siswa pada cara penilaian IRT. Peringkat tetap memakai nilai biasa.</p>{/if}
			{#each skipped as note (note)}<p class="t-sm mt-1 text-[var(--text-secondary)]">{note}</p>{/each}
		</div>
		{#if !teacher && (!calculated || stale)}
			<Button variant="secondary" loading={busy === 'calculate'} disabled={!!busy || results.waiting > 0} onclick={() => void calculate()}><Icon name="calculate" size={16} />{calculated ? 'Hitung ulang' : 'Hitung skor IRT'}</Button>
		{/if}
	</div>
	<div class="step">
		<div class="min-w-0">
			<h3 class="t-body flex flex-wrap items-center gap-2.5 font-semibold">Tampilan untuk siswa <StatusBadge tone={results.visible ? 'success' : 'neutral'}>{results.visible ? 'Ditampilkan' : 'Belum ditampilkan'}</StatusBadge></h3>
			<p class="t-sm mt-1 text-[var(--text-secondary)]">
				{#if results.waiting}Jawaban {results.waiting} siswa masih diproses.
				{:else if results.visible}{results.review ? 'Siswa melihat nilai dan pembahasan' : 'Siswa melihat nilai tanpa pembahasan'} lewat tautan Lihat hasil tryout di halaman masuk, tanpa token.
				{:else}Setelah ditampilkan, siswa membuka hasilnya lewat tautan Lihat hasil tryout di halaman masuk, tanpa token.{/if}
			</p>
		</div>
		<div class="flex flex-wrap gap-2">
			<Button variant="secondary" disabled={!!busy} onclick={() => (printing = true)}><Icon name="printer" size={16} />Lembar hasil</Button>
			{#if !teacher}
				{#if results.visible}
					<Button variant="secondary" disabled={!!busy} onclick={ask}>Atur</Button>
					<Button variant="secondary" disabled={!!busy} onclick={() => (hiding = true)}>Sembunyikan</Button>
				{:else}<Button disabled={!!busy || results.waiting > 0} onclick={ask}>Tampilkan ke siswa</Button>{/if}
			{/if}
		</div>
	</div>
</section>

<Modal open={asking} title={results.visible ? 'Atur tampilan hasil' : 'Tampilkan hasil ke siswa?'} size="sm" closeOnBackdrop={!busy} onclose={() => (asking = false)}>
	<p class="t-body text-[var(--text-secondary)]">Setiap siswa hanya melihat hasilnya sendiri. Peringkat tidak ditampilkan.</p>
	{#if essays}<p class="t-body mt-3 rounded-xl bg-[var(--status-warning-soft)] p-4 text-[var(--status-warning)]">Esai {essays} siswa belum dikoreksi. Nilai mereka akan tampil sebagai nilai sementara.</p>{/if}
	<div class="mt-5"><Switch bind:checked={review} label="Sertakan pembahasan" description="Siswa melihat soal, jawabannya sendiri, dan kunci. Selama soal yang sama masih dipakai ujian lain, pembahasannya tertutup otomatis." disabled={!!busy} /></div>
	<div class="mt-6 flex justify-end gap-2">
		<Button variant="secondary" disabled={!!busy} onclick={() => (asking = false)}>Batal</Button>
		<Button loading={busy === 'show'} onclick={() => void show(true)}>{results.visible ? 'Simpan' : 'Tampilkan'}</Button>
	</div>
</Modal>
<ConfirmDialog open={hiding} title="Sembunyikan hasil dari siswa?" confirmLabel="Sembunyikan" loading={busy === 'show'}
	message="Siswa tidak bisa membuka nilai dan pembahasannya sampai ditampilkan lagi." onconfirm={() => void show(false)} oncancel={() => (hiding = false)} />
<Modal open={printing} title="Unduh lembar hasil" size="sm" closeOnBackdrop={!busy} onclose={() => (printing = false)}>
	<p class="t-body mb-4 text-[var(--text-secondary)]">Satu halaman untuk setiap siswa, siap dicetak dan dibagikan.</p>
	{#if book.tryout.classes.length > 1}
		<Select label="Kelas" bind:value={room} options={[{ value: 0, label: 'Semua kelas' }, ...book.tryout.classes.map((c) => ({ value: c.id, label: c.name }))]} />
	{/if}
	<div class="mt-6 flex justify-end gap-2">
		<Button variant="secondary" disabled={!!busy} onclick={() => (printing = false)}>Batal</Button>
		<Button loading={busy === 'print'} onclick={() => void print()}><Icon name="download" size={16} />Unduh PDF</Button>
	</div>
</Modal>

<style>
	.step { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: .875rem 1.5rem; padding: 1.125rem 1.25rem; }
	.step > :first-child { flex: 1 1 20rem; }
	.step + .step { border-top: 1px solid var(--border-default); }
</style>
