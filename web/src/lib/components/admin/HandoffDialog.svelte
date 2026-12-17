<script lang="ts">
	import { onMount, tick } from 'svelte';
	import { apiRequest, apiDownloadBlob, saveBlob } from '#lib/api/client.js';
	import type { ExamSession } from '#lib/types/api.js';
	import { isPendingEssayCount } from '#lib/utils/essay-grading.js';
	import { getErrorMessage } from '#lib/utils/errors.js';
	import { formatDateTime, toLocalDateTimeInput, schoolZoneLabel, type SchoolTimezone } from '#lib/utils/format.js';
	import {
		canPair, displayFingerprint, handoffStep, incomingWave, readCard, readDirectory, writeCard,
		handoffDocuments, handoffDocumentLabel, readArchivedDocuments, latestAttendanceVersions, staleReportAttendanceVersion,
		type PublicCard, type Directory, type ArchivedHandoffDocument
	} from '#lib/utils/handoff.js';
	import PageWindow from '#lib/components/admin/PageWindow.svelte';
	import Button from '#lib/components/ui/Button.svelte';
	import ConfirmDialog from '#lib/components/ui/ConfirmDialog.svelte';
	import Icon from '#lib/components/ui/Icon.svelte';
	import Input from '#lib/components/ui/Input.svelte';
	import Modal from '#lib/components/ui/Modal.svelte';
	import Select from '#lib/components/ui/Select.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';

	const { sessions, initial, onclose, zone = 'Asia/Jakarta' }: {
		sessions: ExamSession[]; initial: number; zone?: SchoolTimezone; onclose: (changed: boolean) => void;
	} = $props();

	const path = '/admin/handoff';
	const downloads = {
		prepare: 'Siapkan ujian', receipt: 'Unduh bukti penerimaan',
		activate: 'Unduh izin pelaksanaan', return: 'Kembalikan hasil'
	};
	const imports = {
		imported: 'Terima ujian', assigned: 'Terima bukti', active: 'Terima izin', returned: 'Terima hasil'
	};
	const kinds = { imported: 'exam', assigned: 'acknowledgement', active: 'activation', returned: 'results' };
	let waves = $state.raw<ExamSession[]>([]);
	let busy = $state(true);
	let changed = false;
	let directory = $state.raw<Directory>();
	let pairing = $state(false);
	let card = $state<PublicCard>();
	let name = $state('');
	let checked = $state(false);
	let selection = $state(0);
	let peerId = $state('');
	let file = $state.raw<File>();
	let docFile = $state(false);
	let confirm = $state<'send' | 'receive' | 'abandon' | 'docs-send' | 'docs-receive' | null>(null);
	let importedResult = $state<number>();
	let pendingEssayCount = $state(0);
	let documents = $state<ArchivedHandoffDocument[]>([]);
	let docsLoading = $state(false);
	let docsError = $state('');
	let docsRequest = 0;
	let error = $state('');
	let notice = $state('');
	let region = $state<HTMLDivElement>();
	let cardPicker = $state<HTMLInputElement>();
	let filePicker = $state<HTMLInputElement>();
	let docsPicker = $state<HTMLInputElement>();

	const incoming = $derived(selection === -1);
	const wave = $derived(waves.find(s => s.id === selection));
	const transfer = $derived(directory?.sessions.find(t => t.session_id === selection));
	const peer = $derived(directory?.peers.find(p => p.id === (transfer?.peer_id ?? peerId)));
	const step = $derived(incoming ? incomingWave : wave ? handoffStep(transfer, wave.status) : null);
	const attendanceVersions = $derived(latestAttendanceVersions(documents));
	const docsFlow = $derived(peer && wave && transfer?.documents_available === true ?
		handoffDocuments(directory?.documents_ready, transfer.state, wave.status) : null);
	const documentPath = $derived(wave && peer ? path + '/sessions/' + wave.id + '/documents' : '');
	const docsConfirm = $derived(confirm === 'docs-send' || confirm === 'docs-receive');
	const examTip = $derived(directory?.essay_return_ready === true ?
		(directory?.local_corrections_ready === true ? 'Koreksi esai akan ikut bersama hasil.' : 'Esai yang perlu dikoreksi diselesaikan di server asal setelah hasil dikirim.') :
		'Gunakan satu server bila perlu koreksi manual.');
	const docTip = $derived(directory?.documents_ready === true ? 'Untuk mengirim dokumen bertanda tangan, siapkan penugasan pengawas yang cocok di kedua server.' : 'Dokumen bertanda tangan tidak ikut bersama hasil.');
	const pairValid = $derived(card && directory && canPair(directory.identity.id, directory.peers, card.id, name));
	const sendLabel = $derived(step?.action ?
		(transfer?.state === 'prepared' || transfer?.state === 'sealed' ? 'Unduh ulang' : downloads[step.action]) : '');
	const receiveLabel = $derived(step?.importState ? imports[step.importState] : '');
	const preflight = $derived(!wave || transfer ? '' :
		!step ? 'Hanya gelombang draf atau terjadwal yang dapat dipindahkan.' :
		!wave.kelas_names?.length || !wave.ruang_names?.length ? 'Tautkan kelas dan ruang terlebih dahulu.' :
		wave.answer_key_status !== 'full' && wave.answer_key_status !== 'partial' ? 'Paket memerlukan kunci jawaban yang dapat diperiksa.' :
		wave.blocking_reason || '');

	function waveName(s: ExamSession) {
		const names = new Set([s.exam_nama?.trim(), s.nama?.trim()].filter(Boolean));
		return [...names, formatDateTime(s.waktu_mulai, zone)].join(' · ');
	}
	function waveWindow(s: ExamSession) {
		const from = toLocalDateTimeInput(s.waktu_mulai, zone);
		const to = toLocalDateTimeInput(s.waktu_selesai, zone);
		const start = formatDateTime(s.waktu_mulai, zone);
		return from && to && from.slice(0, 10) === to.slice(0, 10) ?
			start + '–' + to.slice(11).replace(':', '.') : start + ' sampai ' + formatDateTime(s.waktu_selesai, zone);
	}
	function reset() {
		file = undefined;
		docFile = false;
		importedResult = undefined;
		pendingEssayCount = 0;
		card = undefined;
		name = '';
		checked = false;
		error = '';
		notice = '';
		confirm = null;
	}
	async function focusRegion() {
		await tick();
		region?.focus({ preventScroll: true });
		region?.scrollIntoView({ block: 'nearest' });
	}
	async function load() {
		const { data } = await apiRequest<unknown>(path + '/identity');
		directory = readDirectory(data);
		pairing = directory.peers.length === 0;
	}
	async function run(work: () => Promise<void>, write = false) {
		busy = true;
		error = notice = '';
		importedResult = undefined;
		pendingEssayCount = 0;
		if (write) changed = true;
		try {
			await work();
		} catch (err) {
			error = getErrorMessage(err);
			if (write) {
				// The server may have committed even when its response was lost.
				directory = undefined;
				file = undefined;
				checked = false;
				try { await load(); } catch { error += ' Muat ulang untuk memastikan status terakhir.'; }
			}
		} finally {
			busy = false;
			void focusRegion();
		}
	}
	onMount(() => {
		waves = sessions;
		selection = initial || (sessions.length ? 0 : -1);
		void run(load);
	});

	function downloadCard() {
		if (!directory || busy) return;
		const current = directory.identity;
		saveBlob(new Blob([writeCard(current)], { type: 'application/json' }), 'Identitas-' + current.id.slice(0, 8) + '.json');
	}

	function chooseCard(el: HTMLInputElement) {
		const input = el.files?.[0];
		el.value = '';
		if (!input || busy || !directory) return;
		const here = directory;
		reset();
		void run(async () => {
			if (input.size > 4096) throw new Error('Pilih berkas identitas server (.json).');
			const candidate = readCard(await input.text());
			if (candidate.id === here.identity.id) throw new Error('Ini identitas server ini. Pilih identitas server lain.');
			if (here.peers.some(p => p.id === candidate.id)) throw new Error('Server ini sudah dipasangkan.');
			card = candidate;
		});
	}

	function pair() {
		if (busy || !pairValid || !checked || !card) return;
		const body = { ...card, name: name.trim() };
		void run(async () => {
			await apiRequest(path + '/peers', { method: 'POST', body });
			await load();
			if (!directory?.peers.some(p => p.id === body.id && p.name === body.name)) {
				throw new Error('Pemasangan server belum terkonfirmasi.');
			}
			reset();
			peerId = body.id;
			notice = body.name + ' tersimpan. Pastikan kedua server saling mengenali.';
		}, true);
	}

	function chooseFile(el: HTMLInputElement, forDocs = false) {
		const incoming = el.files?.[0];
		el.value = '';
		if (!incoming || busy) return;
		reset();
		if (!incoming.size || incoming.size > 128 * 1024 * 1024 + 231) {
			error = 'Berkas kosong atau melebihi batas 128 MB.';
			return;
		}
		file = incoming;
		docFile = forDocs;
	}

	async function loadDocuments(url: string, peerId: string) {
		const seq = ++docsRequest;
		docsLoading = true;
		docsError = '';
		try {
			const { data } = await apiRequest<unknown>(url + '?peer_id=' + encodeURIComponent(peerId));
			const fresh = readArchivedDocuments(data);
			if (seq === docsRequest) documents = fresh;
		} catch (err) {
			if (seq === docsRequest) {
				documents = [];
				docsError = getErrorMessage(err, 'Gagal memuat dokumen yang diterima.');
			}
		} finally {
			if (seq === docsRequest) docsLoading = false;
		}
	}
	$effect(() => {
		if (docsFlow === 'import' && peer && !pairing) {
			void loadDocuments(documentPath, peer.id);
		} else {
			docsRequest++;
			documents = [];
			docsError = '';
			docsLoading = false;
		}
	});

	function downloadArchived(doc: ArchivedHandoffDocument) {
		if (!documentPath || docsFlow !== 'import') return;
		const url = documentPath + '/' + doc.id;
		void run(() => apiDownloadBlob(url, handoffDocumentLabel(doc.kind) + '.pdf', { contentType: 'application/pdf' }));
	}

	function submit() {
		const action = confirm;
		confirm = null;
		if (busy || !(wave || incoming) || !peer || !step || preflight || !action) return;
		const id = wave?.id ?? 0;
		const peer_id = peer.id;
		const target = peer.name;
		if (action === 'docs-send' && id && docsFlow === 'export') {
			void run(async () => {
				await apiDownloadBlob(documentPath, 'Dokumen-' + id + '.aether',
					{ body: { peer_id }, contentType: 'application/octet-stream' });
				file = undefined;
				notice = 'Unduhan dokumen dimulai. Impor berkas ini di ' + target + '.';
			});
		} else if (action === 'docs-receive' && id && docsFlow === 'import' && docFile && file) {
			const targetPath = documentPath;
			const body = new FormData();
			body.set('peer_id', peer_id);
			body.set('kind', 'documents');
			body.set('session_id', String(id));
			body.set('file', file);
			void run(async () => {
				const { data } = await apiRequest<{ status: string; session_id: number; documents_count: number; deduplicated?: boolean }>(
					path + '/import', { method: 'POST', body, timeoutMs: 120000 });
				file = undefined;
				if (data?.status !== 'documents_imported' || data.session_id !== id ||
					!Number.isSafeInteger(data.documents_count) || data.documents_count <= 0) {
					throw new Error('Penerimaan dokumen belum terkonfirmasi. Segarkan arsip sebelum mengulang.');
				}
				await loadDocuments(targetPath, peer_id);
				notice = data.deduplicated ? 'Berkas dokumen sudah pernah diterima.' :
					`${data.documents_count} dokumen dari ${target} diterima.`;
			}, true);
		} else if (action === 'send' && step.action) {
			const kind = step.action;
			void run(async () => {
				await apiDownloadBlob(path + '/sessions/' + id + '/' + kind, kind + '-' + id + '.aether',
					{ body: { peer_id }, contentType: 'application/octet-stream' });
				file = undefined;
				await load();
				notice = 'Unduhan dimulai. Bawa berkas terenkripsi ini ke ' + target + '.';
			}, true);
		} else if (action === 'abandon' && transfer?.state === 'prepared') {
			const transfer_id = transfer.transfer_id;
			void run(async () => {
				const { data } = await apiRequest<{status: string; session_id: number}>(
					path + '/sessions/' + id + '/abandon', { method: 'POST', body: { transfer_id, peer_id } });
				reset();
				await load();
				if (data?.status !== 'abandoned' || data.session_id !== id || directory?.sessions.some(t => t.session_id === id)) {
					throw new Error('Pembatalan belum terkonfirmasi. Periksa status terakhir.');
				}
				notice = 'Persiapan dibatalkan. Berkas lama tidak bisa digunakan untuk membuka ujian.';
			}, true);
		} else if (action === 'receive' && file && !docFile && step.importState) {
			const body = new FormData();
			const expected = step.importState;
			body.set('peer_id', peer_id);
			body.set('kind', kinds[expected]);
			if (id) body.set('session_id', String(id));
			body.set('file', file);
			void run(async () => {
				const { data } = await apiRequest<{ status: string; session_id: number; deduplicated?: boolean; pending_essay_count?: number }>(path + '/import',
					{ method: 'POST', body, timeoutMs: 120000 });
				file = undefined;
				await load();
				const row = directory?.sessions.find(t => t.session_id === data?.session_id);
				if (data?.status !== expected || (id && data.session_id !== id) ||
					row?.state !== expected || row?.peer_id !== peer_id) {
					throw new Error('Status penerimaan berbeda. Periksa gelombang sebelum melanjutkan.');
				}
				if (!id) {
					const updated = await apiRequest<ExamSession[]>('/admin/exam-sessions');
					if (!Array.isArray(updated.data) || !updated.data.some(s => s.id === data.session_id)) {
						throw new Error('Penerimaan tercatat. Muat ulang daftar gelombang.');
					}
					waves = updated.data;
					selection = data.session_id;
				}
				notice = data.deduplicated ? 'Berkas sudah pernah diterima. Tidak ada data yang digandakan.' :
					'Berkas dari ' + target + ' diterima.';
				if (expected === 'returned' && isPendingEssayCount(data.pending_essay_count)) {
					importedResult = data.session_id;
					pendingEssayCount = data.pending_essay_count;
				}
			}, true);
		}
	}
</script>

<Modal open title="Pindah server" size="lg" closeOnBackdrop={!busy} onclose={() => onclose(changed)}>
	<div class="stack t-sm" tabindex="-1" bind:this={region}>
		{#if error}<p class="alert" role="alert">{error}</p>{/if}
		{#if notice}<p class="success" role="status">{notice}</p>{/if}
		{#if importedResult}
			<div class="line">
				<p class="font-semibold text-[var(--status-warning)]">{pendingEssayCount} esai perlu dikoreksi</p>
				<a href={'/admin/results?session_id=' + importedResult} class="font-medium text-[var(--accent)] underline underline-offset-4">Lihat hasil ujian</a>
			</div>
		{/if}
		{#if busy}
			<Spinner label="Memeriksa serah terima..." />
		{:else if !directory}
			<div><Button size="sm" variant="secondary" onclick={() => void run(load)}>Muat ulang</Button></div>
		{:else}
			<div class="line">
				<div class="flex items-center gap-related">
					<span class="symbol"><Icon name="monitor" size={20} /></span>
					<div>
						<p class="text-[var(--text-muted)]">Server ini</p>
						<h3 class="t-body font-semibold">{directory.identity.name || location.host}</h3>
					</div>
				</div>
				{#if directory.peers.length}
					<Button size="sm" variant="secondary" onclick={() => { reset(); pairing = !pairing; }}>
						{pairing ? 'Kembali ke gelombang' : 'Pasangkan server'}
					</Button>
				{/if}
			</div>

			{#if pairing}
				<div class="box">
					<h3>Identitas server ini</h3>
					<p class="tabular">{displayFingerprint(directory.identity.id)}</p>
					<div><Button size="sm" variant="secondary" onclick={downloadCard}>
						<Icon name="download" size={16}/>Unduh identitas
					</Button></div>
				</div>
				<div class="stack">
					<div>
						<h3>Pasangkan server lain</h3>
						<p>Tukarkan berkas identitas di kedua server. Hanya lakukan sekali untuk setiap pasangan.</p>
					</div>
					<input type="file" hidden accept=".json" bind:this={cardPicker} onchange={e => chooseCard(e.currentTarget)} />
					<div><Button variant="secondary" size="sm" onclick={() => cardPicker?.click()}>
						<Icon name="upload" size={16}/>Pilih identitas server lain
					</Button></div>
					{#if card}
						<Input label="Nama server lain" placeholder="Misalnya, Laboratorium 1" maxlength={64}
							bind:value={name} error={name.trim() && !pairValid ? 'Nama server sudah dipakai.' : ''} />
						<div class="box">
							<h3>Kode server lain</h3>
							<p class="tabular">{displayFingerprint(card.id)}</p>
							<label class="flex items-start gap-related">
								<input type="checkbox" class="mt-1 shrink-0" bind:checked />
								Saya sudah mencocokkan seluruh kode dengan yang tampil di server lain.
							</label>
						</div>
						<div><Button size="sm" disabled={!checked || !pairValid} onclick={pair}>Pasangkan</Button></div>
					{/if}
				</div>
			{:else}
				<Select label="Gelombang" placeholder="Pilih gelombang" options={[
					{ value: -1, label: 'Terima gelombang baru' },
					...waves.map(s => ({ value: s.id, label: waveName(s) }))
				]}
					bind:value={selection} onchange={() => { reset(); peerId = ''; }} />
				{#if wave || incoming}
					<div class="box">
						{#if wave}
							<h3>{waveWindow(wave)}</h3>
							<p>{[wave.kelas_names?.join(', '), wave.ruang_names?.join(', ')].filter(Boolean).join(' · ')}</p>
						{/if}
						{#if preflight}
							<p class="text-[var(--status-warning)]">{preflight}</p>
						{:else if step}
							<div>
								<strong class="text-[var(--accent)]">{step.label}{transfer && peer ? ' · ' + peer.name : ''}</strong>
								<p>{step.hint}</p>
							</div>
						{/if}
					</div>
					{#if step && !preflight}
						{#if !transfer}
							<Select label="Server pasangan" placeholder="Pilih server" bind:value={peerId} onchange={reset}
								options={directory.peers.map(p => ({ value: p.id, label: p.name + ' · ' + p.id.slice(0, 8) }))} />
						{/if}
						{#if peer}
							<div class="line">
								{#if sendLabel}
									<Button variant={transfer?.state === 'prepared' ? 'secondary' : 'primary'} size="sm" onclick={() => confirm = 'send'}>
										<Icon name="download" size={16}/>{sendLabel}
									</Button>
								{/if}
								{#if receiveLabel}
									<input hidden type="file" bind:this={filePicker} onchange={e => chooseFile(e.currentTarget)} />
									<Button size="sm" variant={sendLabel && transfer?.state !== 'prepared' ? 'secondary' : 'primary'} onclick={() => filePicker?.click()}>
										<Icon name="upload" size={16}/>{receiveLabel}
									</Button>
								{/if}
							</div>
							{#if transfer?.state === 'prepared'}
								<div><Button size="sm" variant="ghost" onclick={() => confirm = 'abandon'}>Batalkan persiapan</Button></div>
							{/if}
							{#if file && !docFile && receiveLabel}
								<div class="box">
									<p>{file.name} · {Math.ceil(file.size / 1024).toLocaleString('id-ID')} KB</p>
									<div class="line">
										<Button size="sm" onclick={() => confirm = 'receive'}>Periksa dan impor</Button>
										<Button size="sm" variant="ghost" onclick={() => file = undefined}>Batal</Button>
									</div>
								</div>
							{/if}
						{/if}
					{/if}
					{#if docsFlow && peer}
						<section aria-label="Dokumen bertanda tangan" class="stack border-t border-[var(--border-default)] pt-field">
							<h3>Dokumen bertanda tangan</h3>
							{#if docsFlow === 'wait'}
								<p>Tersedia setelah gelombang selesai.</p>
							{:else if docsFlow === 'export'}
								<div><Button size="sm" variant="secondary" onclick={() => confirm = 'docs-send'}>
									<Icon name="download" size={16} />Unduh berkas dokumen
								</Button></div>
							{:else}
								<div class="line">
									<input type="file" hidden bind:this={docsPicker} onchange={e => chooseFile(e.currentTarget, true)} />
									<Button size="sm" variant="secondary" onclick={() => docsPicker?.click()}>
										<Icon name="upload" size={16} />Terima dokumen
									</Button>
									{#if docsError}
										<Button size="sm" variant="ghost" onclick={() => { if (peer) void loadDocuments(documentPath, peer.id); }}>Segarkan arsip</Button>
									{/if}
								</div>
								{#if file && docFile}
									<div class="box">
										<p>{file.name} · {Math.ceil(file.size / 1024).toLocaleString('id-ID')} KB</p>
										<div class="line">
											<Button size="sm" onclick={() => confirm = 'docs-receive'}>Periksa dan impor dokumen</Button>
											<Button size="sm" variant="ghost" onclick={() => file = undefined}>Batal</Button>
										</div>
									</div>
								{/if}
								{#if docsError}<p role="alert">{docsError}</p>{/if}
								{#if docsLoading}<Spinner label="Memuat dokumen..." />{/if}
								{#snippet rows(docs: ArchivedHandoffDocument[])}
									<ul class="divide-y divide-[var(--border-default)]">
										{#each docs as doc (doc.id)}
											{@const recentAttendance = staleReportAttendanceVersion(doc, attendanceVersions)}
											<li class="line py-related">
												<div>
													<p class="font-semibold text-[var(--text-primary)]">{handoffDocumentLabel(doc.kind)} · {doc.room}</p>
													<p>{doc.signer || 'Pengawas'}{doc.signed_at ? ' · ' + formatDateTime(doc.signed_at, zone) + ' ' + schoolZoneLabel(zone) : ''}{doc.version > 1 ? ' · Versi ' + doc.version : ''}</p>
													{#if doc.submitted_by && !doc.signer.includes(doc.submitted_by)}
														<p>Dikirim oleh {doc.submitted_by}</p>
													{/if}
													{#if recentAttendance}
														<p class="text-[var(--status-warning)]">Merujuk daftar hadir versi {doc.attendance_version}. Versi terbaru: {recentAttendance}.</p>
													{/if}
												</div>
												<Button size="sm" variant="ghost" aria-label={`Unduh PDF ${handoffDocumentLabel(doc.kind)} ${doc.room}${doc.version > 1 ? ' versi ' + doc.version : ''}`} onclick={() => downloadArchived(doc)}>
													<Icon name="download" size={16} />PDF
												</Button>
											</li>
										{/each}
									</ul>
								{/snippet}
								{#if documents.length > 6}
									<PageWindow items={documents} size={6} unit="dokumen" placeholder="Cari ruang atau dokumen"
										searchText={doc => doc.room + ' ' + handoffDocumentLabel(doc.kind)}>
										{#snippet children(visible)}{@render rows(visible)}{/snippet}
									</PageWindow>
								{:else if documents.length}
									{@render rows(documents)}
								{/if}
							{/if}
						</section>
					{/if}
				{/if}
			{/if}
		{/if}
	</div>
</Modal>

{#if confirm === 'abandon' && wave && transfer?.state === 'prepared' && peer}
	<ConfirmDialog open title="Batalkan persiapan?"
		message={waveName(wave) + ' tetap di server ini. Berkas lama untuk ' + peer.name + ' tidak dapat digunakan untuk mengaktifkan ujian.'}
		confirmLabel="Batalkan persiapan" cancelLabel="Kembali" oncancel={() => confirm = null} onconfirm={submit} />
{:else if docsConfirm && wave && peer}
	<ConfirmDialog open title={confirm === 'docs-send' ? 'Unduh berkas dokumen' : 'Terima dokumen'}
		message={waveName(wave) + ' · ' + (confirm === 'docs-send' ? 'Ke ' : 'Dari ') + peer.name + '. Berkas ini tidak mengubah hasil ujian.'}
		variant="primary" confirmLabel={confirm === 'docs-send' ? 'Unduh berkas' : 'Impor dokumen'}
		oncancel={() => confirm = null} onconfirm={submit} />
{:else if confirm && (wave || incoming) && peer}
	<ConfirmDialog open title={confirm === 'send' ? sendLabel : receiveLabel}
		message={(wave ? waveName(wave) : 'Gelombang baru') + ' · ' + (confirm === 'send' ? 'Ke ' : 'Dari ') + peer.name + '. ' +
			(confirm === 'receive' && transfer?.state === 'prepared' ? 'Setelah bukti cocok, gelombang ini dikunci di server asal. Hanya server tujuan yang boleh menjalankan ujian.' :
			confirm === 'receive' ? 'Server akan memeriksa berkas sebelum mengimpor data.' :
			transfer?.state === 'active' ? 'Hasil akan dikunci dan ujian tidak bisa dibuka kembali.' :
			!transfer ? 'Izin ujian beralih saat Anda menerima bukti dari server tujuan. ' + examTip + ' ' + docTip :
			'Gunakan berkas ini hanya pada server pasangan tersebut.')}
		variant="primary" confirmLabel={confirm === 'send' ? 'Unduh berkas' : 'Impor berkas'}
		oncancel={() => confirm = null} onconfirm={submit} />
{/if}

<style>
	.stack, .box { display: grid; grid-template-columns: minmax(0,1fr); gap: var(--spacing-field); color: var(--text-secondary); overflow-wrap: anywhere; outline: none; }
	.box { border: 1px solid var(--border-default); padding: var(--spacing-field); gap: var(--spacing-related); border-radius: .75rem; background: var(--bg-subtle); }
	h3 { color: var(--text-primary); font-weight: 600; }
	.line { display: flex; align-items: center; justify-content: space-between; gap: var(--spacing-compact); flex-wrap: wrap; }
	.symbol { display: grid; place-items: center; color: var(--accent); background: var(--accent-soft); width: 2.5rem; height: 2.5rem; border-radius: .75rem; flex-shrink: 0; }
	.alert, .success { padding: var(--spacing-compact); border-radius: .75rem; color: var(--status-danger); background: var(--status-danger-soft); }
	.success { color: var(--status-success); background: var(--status-success-soft); }
</style>
