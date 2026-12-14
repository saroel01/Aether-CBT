<script lang="ts">
	import { onMount, tick } from 'svelte';
	import { apiRequest, studentCardQrUrl } from '#lib/api/client.js';
	import type { ClassRoom, ExamRoom, ExamSettings, Student } from '#lib/types/api.js';
	import { getErrorMessage } from '#lib/utils/errors.js';
	import PrintBar from '#lib/components/admin/PrintBar.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';

	let loading = $state(true);
	let errorMsg = $state('');
	let students = $state<Student[]>([]);
	let classes = $state<ClassRoom[]>([]);
	let rooms = $state<ExamRoom[]>([]);
	let settings = $state<ExamSettings | null>(null);
	let qrReady = $state(false);

	const classMap = $derived(new Map(classes.map((c) => [c.id, c.nama_kelas])));
	const roomMap = $derived(new Map(rooms.map((r) => [r.id, r.nama_ruang])));

	let qrFailed = $state(false);

	async function waitForAllImages(): Promise<void> {
		await tick();
		const images = Array.from(document.querySelectorAll<HTMLImageElement>('img.qr-img'));
		await Promise.all(images.map((img) => img.decode().catch(() => { qrFailed = true; })));
		qrReady = !qrFailed && images.length === students.length;
	}

	onMount(async () => {
		try {
			const [stRes, clRes, rmRes, setRes] = await Promise.all([
				apiRequest<Student[]>('/students'),
				apiRequest<ClassRoom[]>('/classes'),
				apiRequest<ExamRoom[]>('/rooms'),
				apiRequest<ExamSettings>('/admin/settings')
			]);
			students = Array.isArray(stRes.data) ? stRes.data : [];
			classes = Array.isArray(clRes.data) ? clRes.data : [];
			rooms = Array.isArray(rmRes.data) ? rmRes.data : [];
			settings = setRes.data;
			loading = false;
			await waitForAllImages();
		} catch (err: unknown) {
			errorMsg = getErrorMessage(err, 'Gagal memuat data kartu peserta.');
			loading = false;
		}
	});
</script>

<svelte:head>
	<title>Cetak Kartu Peserta | Aether CBT</title>
</svelte:head>

<div class="min-h-dvh print:min-h-0 bg-[var(--bg-canvas)] text-[var(--text-primary)]">
	<PrintBar back="/admin/students" title="Kartu peserta" action={`Cetak kartu (${students.length})`}
		disabled={loading || !qrReady || students.length === 0} />
	{#if !loading && !errorMsg && students.length}
		<div class="no-print mx-auto mt-4 max-w-[210mm] px-5">
			{#if qrFailed}
				<p role="alert" class="t-sm text-[var(--status-danger)]">Ada kode QR yang gagal dimuat. <button type="button" class="underline" onclick={() => window.location.reload()}>Muat ulang</button></p>
			{:else if !qrReady}
				<p role="status" class="t-sm">Menyiapkan kode QR…</p>
			{:else}
				<p class="t-sm text-[var(--text-secondary)]">Kode QR mengisi nomor peserta. Token ujian diberikan oleh pengawas.</p>
			{/if}
		</div>
	{/if}

	<div class="mx-auto max-w-[210mm] p-3 sm:p-5 print:max-w-none print:p-0">
		{#if loading}
			<Spinner label="Menyiapkan kartu peserta dan kode QR..." />
		{:else if errorMsg}
			<p class="t-body text-[var(--status-danger)]">{errorMsg}</p>
		{:else if students.length === 0}
			<p class="t-body text-[var(--text-secondary)]">Belum ada peserta untuk dicetak.</p>
		{:else}
			<div class:incomplete={!qrReady} class="grid grid-cols-1 gap-4 sm:grid-cols-2 print:grid-cols-2 print:gap-3">
				{#each students as s (s.id)}
					<article class="card-print rounded-lg border border-[var(--border-strong)] bg-white p-4 text-black">
						<div class="border-b border-gray-300 pb-2">
							<p class="text-[12px] font-bold tracking-tight text-black">
								{settings?.exam_title || 'KARTU PESERTA UJIAN'}
							</p>
							<p class="text-[11px] text-gray-600">{settings?.footer_text || 'Aether CBT'}</p>
						</div>

						<div class="mt-3 flex items-start justify-between gap-3">
							<div class="min-w-0 flex-1 space-y-1 text-[12px]">
								<div>
									<span class="text-gray-600">Nama:</span>
									<div class="font-semibold text-black">{s.nama_peserta}</div>
								</div>
								<div class="tabular">
									<span class="text-gray-600">No. peserta:</span>
									<span class="ml-1 font-semibold text-black">{s.no_id}</span>
								</div>
								<div>
									<span class="text-gray-600">Kelas:</span>
									<span class="ml-1 text-black">{classMap.get(s.kelas_id) ?? '-'}</span>
								</div>
								<div>
									<span class="text-gray-600">Ruang:</span>
									<span class="ml-1 text-black">{roomMap.get(s.ruang_id) ?? '-'}</span>
								</div>
								<div class="pt-1">
									<span class="text-gray-600">Kata sandi:</span>
									<span class="ml-1 inline-block w-24 border-b border-dashed border-gray-500"></span>
									<p class="text-[10px] text-gray-500">Diisi dengan tulisan tangan</p>
								</div>
							</div>

							<div class="shrink-0 text-center">
								<img
									src={studentCardQrUrl(s.no_id)}
									alt={`QR ${s.no_id}`}
									class="qr-img h-24 w-24 border border-gray-200 bg-white p-1"
								/>
								<p class="mt-0.5 text-[10px] text-gray-600">Token dari pengawas</p>
							</div>
						</div>
					</article>
				{/each}
			</div>
		{/if}
	</div>
</div>

<style>
	@page {
		size: A4 portrait;
		margin: 10mm;
	}

	.card-print {
		overflow-wrap: anywhere;
		break-inside: avoid;
		page-break-inside: avoid;
	}
	@media print {
		.incomplete { display: none; }
	}
</style>
