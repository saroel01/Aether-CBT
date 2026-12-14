<script lang="ts">
	import { examChecks, lanAdapters, serverLabels } from '../lib/utils/readiness';
	import Button from '../lib/components/Button.svelte';
	import ConfirmDialog from '../lib/components/ConfirmDialog.svelte';
	import Icon from '../lib/components/Icon.svelte';
	import Select, { type SelectOption } from '../lib/components/Select.svelte';
	import { desktopApi } from '../lib/bridge';
	import { toastState } from '../lib/stores/toast.svelte';
	import type {
		AdminStatus,
		ExamReadiness,
		NetworkOverview,
		NavTab,
		PortalRole,
		ServerStatus
	} from '../lib/types';
	import { copyToClipboard, formatBytes, formatUptime, getErrorMessage } from '../lib/utils/format';

	interface Props {
		status: ServerStatus;
		network: NetworkOverview | null;
		adminStatus: AdminStatus | null;
		readiness: ExamReadiness | null;
		busyAction: string;
		checks: ReturnType<typeof examChecks>;
		onStart: () => Promise<void>;
		onStop: () => Promise<void>;
		onRestart: () => Promise<void>;
		onRefreshAll: () => Promise<void>;
		onNavigate: (tab: NavTab) => void;
	}

	let {
		status,
		network,
		adminStatus,
		readiness,
		busyAction,
		checks,
		onStart,
		onStop,
		onRestart,
		onRefreshAll,
		onNavigate
	}: Props = $props();

	let selectedLanIp = $state('');
	let qrDataUrl = $state('');
	let qrLoading = $state(false);
	let copiedUrl = $state(false);
	let copiedTokenId = $state<number | null>(null);
	let visibleToken = $state<number | null>(null);
	let sessionPage = $state(0);
	const pageCount = $derived(Math.ceil((readiness?.sessions.length ?? 0) / 6));
	const page = $derived(Math.max(0, Math.min(pageCount - 1, sessionPage)));
	const sessions = $derived(readiness?.sessions.slice(page * 6, page * 6 + 6) ?? []);
	const localOnly = $derived(status.host === 'localhost' || status.host.startsWith('127.'));
	const portals: {role: PortalRole; label: string}[] = [
		{role:'admin', label:'Portal Admin'}, {role:'supervisor', label:'Portal Pengawas'},
		{role:'student', label:'Portal Peserta'}
	];
	let refreshingReadiness = $state(false);
	let confirmServerAction = $state<'none' | 'stop' | 'restart'>('none');

	async function executeConfirmedServerAction(): Promise<void> {
		const action = confirmServerAction;
		confirmServerAction = 'none';
		if (action === 'stop') {
			await onStop();
		} else if (action === 'restart') {
			await onRestart();
		}
	}

	const isRunning = $derived(status.state === 'running');
	const isTransitioning = $derived(status.state === 'starting' || status.state === 'stopping');

	const lanOptions = $derived<SelectOption<string>[]>(
		lanAdapters(status, network).map((iface) => ({
			value: iface.ipv4,
			label: `${iface.name} (${iface.ipv4})`
		}))
	);

	const currentIp = $derived(lanOptions.some(item => item.value === selectedLanIp)
		? selectedLanIp : lanOptions[0]?.value ?? '');
	const activeLanUrl = $derived(currentIp ? `http://${currentIp}:${status.port}` : '');

	$effect(() => {
		const targetUrl = activeLanUrl;
		qrDataUrl = '';
		copiedUrl = false;
		if (!targetUrl) {
			qrLoading = false;
			return;
		}
		let cancelled = false;
		qrLoading = true;
		desktopApi
			.generateQRDataURL(targetUrl)
			.then((dataUrl) => {
				if (!cancelled) {
					qrDataUrl = dataUrl;
				}
			})
			.catch(() => {
				if (!cancelled) {
					qrDataUrl = '';
				}
			})
			.finally(() => {
				if (!cancelled) {
					qrLoading = false;
				}
			});
		return () => {
			cancelled = true;
		};
	});

	async function handleCopyUrl(): Promise<void> {
		const ok = await copyToClipboard(activeLanUrl);
		if (ok) {
			copiedUrl = true;
			toastState.success('Alamat LAN berhasil disalin ke papan klip.');
			setTimeout(() => {
				copiedUrl = false;
			}, 1800);
		} else {
			toastState.error('Gagal menyalin alamat LAN.');
		}
	}

	async function handleCopyToken(sessionId: number, token: string): Promise<void> {
		const ok = await copyToClipboard(token);
		if (ok) {
			copiedTokenId = sessionId;
			toastState.success('Token sesi disalin.');
			setTimeout(() => {
				if (copiedTokenId === sessionId) copiedTokenId = null;
			}, 1800);
		} else {
			toastState.error('Gagal menyalin token.');
		}
	}

	async function openPortal(role: PortalRole): Promise<void> {
		try {
			await desktopApi.openPortal(role);
		} catch (err) {
			toastState.error(getErrorMessage(err, 'Gagal membuka browser.'));
		}
	}

	async function handleManualRefresh(): Promise<void> {
		refreshingReadiness = true;
		try {
			await onRefreshAll();
			toastState.success('Status ujian diperbarui.');
		} catch (err) {
			toastState.error(getErrorMessage(err, 'Gagal memperbarui status ujian.'));
		} finally {
			refreshingReadiness = false;
		}
	}

</script>

<svelte:window onblur={() => (visibleToken = null)} />

<div class="grid min-w-0 gap-4">
	<header class="flex flex-wrap items-center justify-between gap-3">
		<h2 class="t-section">Ringkasan ujian</h2>
		<Button variant="secondary" size="sm" loading={refreshingReadiness} onclick={handleManualRefresh}>
			<Icon name="refresh" size={15} /> Perbarui status
		</Button>
	</header>
	{#if status.lastError}<p class="notice danger" role="alert">{status.lastError}</p>{/if}
	<section class="panel">
		<div class="flex flex-wrap items-center justify-between gap-3 px-5 py-4">
			<div class="flex items-center gap-3">
				<div class="grid h-11 w-11 place-items-center rounded-lg bg-[var(--accent-soft)] text-[var(--accent)]">
					<Icon name="server" size={23} />
				</div>
				<div>
					<h3 class="text-[18px] font-bold">{serverLabels[status.state]}</h3>
					<p class="muted tabular">Port {status.port} · {status.host || 'Semua jaringan'}</p>
				</div>
			</div>
			<div class="flex flex-wrap gap-2">
				{#if isRunning}
					<Button size="sm" variant="secondary" disabled={!!busyAction} loading={busyAction === 'restart'} onclick={() => (confirmServerAction = 'restart')}>
						<Icon name="refresh" size={15} /> Mulai ulang
					</Button>
					<Button size="sm" variant="secondary" disabled={!!busyAction} loading={busyAction === 'stop'} onclick={() => (confirmServerAction = 'stop')}>
						<Icon name="square" size={14} class="text-[var(--status-danger)]" /> Hentikan server
					</Button>
				{:else}
					<Button disabled={!!busyAction || isTransitioning} loading={busyAction === 'start'} onclick={onStart}>
						<Icon name="play" size={16} /> Mulai server ujian
					</Button>
				{/if}
			</div>
		</div>
		<dl class="metrics">
			<div><dt>Peserta aktif</dt><dd>{isRunning ? status.activeStudents : '—'}</dd></div>
			<div><dt>Perangkat LAN</dt><dd>{isRunning ? status.lanDevices : '—'}</dd></div>
			<div><dt>Durasi aktif</dt><dd>{isRunning ? formatUptime(status.uptimeSeconds) : '—'}</dd></div>
			<div><dt>Basis data</dt><dd>{status.databaseOk ? 'Terhubung' : isRunning ? 'Bermasalah' : 'Tidak aktif'}</dd>
			{#if status.databaseBytes > 0}<span class="muted">{formatBytes(status.databaseBytes)}</span>{/if}</div>
		</dl>
	</section>
	<div class="grid min-w-0 gap-4 lg:grid-cols-[minmax(0,1.15fr)_minmax(0,1fr)]">
		<section class="panel p-5">
			<div class="flex items-center justify-between gap-2">
				<h3 class="panel-title">Pemeriksaan ujian</h3>
				<strong class="t-sm text-[var(--accent)]">{checks.count} dari 5</strong>
			</div>
			<ol class="checks">
				{#each [
					{ok:checks.server, label:'Server dan basis data', value: checks.server ? 'Terhubung' : isRunning ? 'Periksa basis data' : 'Belum aktif'},
					{ok:checks.account, label:'Akun admin', value:adminStatus ? adminStatus.adminCount + ' aktif' : 'Tidak diketahui'},
					{ok:checks.lan, label:'Izin akses LAN', value: checks.lan ? 'Aturan tersedia' : localOnly ? 'Hanya lokal' : !isRunning ? 'Server belum aktif' : 'Periksa jaringan'},
					{ok:checks.data, label:'Data ujian', value: !readiness ? 'Tidak diketahui' : checks.data ? 'Lengkap' : 'Belum lengkap'},
					{ok:checks.active, label:'Sesi aktif dengan soal dan kelas', value: readiness ? String(readiness.readyActiveCount ?? 0) : 'Tidak diketahui'}
				] as step, index}
					<li>
						<span class:complete={step.ok}>
							<Icon name={step.ok ? 'check-circle' : 'alert'} size={17} />
							<span class="sr-only">{step.ok ? 'Terpenuhi' : 'Belum terkonfirmasi'}</span>
						</span>
						<span>{step.label}</span>
						{#if index === 1 && adminStatus && !step.ok}
							<button type="button" class="text-link" onclick={() => onNavigate('maintenance')}>Buat akun</button>
						{:else if index === 2 && !step.ok && isRunning}
							<button type="button" class="text-link" onclick={() => onNavigate(localOnly ? 'settings' : 'network')}>{step.value}</button>
						{:else}
							<span class="muted text-right">{step.value}</span>
						{/if}
					</li>
				{/each}
			</ol>
			{#if readiness?.databaseExists}
				<details class="mt-2 t-sm" open={!!readiness.blockingReasons?.length}>
					<summary class="text-link">Rincian data ujian</summary>
					<p class="muted mt-2">{readiness.studentCount} peserta · {readiness.classCount} kelas · {readiness.roomCount} ruang · {readiness.soalPackageCount} paket · {readiness.examCount} ujian</p>
					{#if readiness.blockingReasons?.length}
						<ul class="mt-2 max-h-28 list-disc overflow-y-auto pl-5 text-[var(--status-warning)]">
							{#each readiness.blockingReasons as reason}<li>{reason}</li>{/each}
						</ul>
					{:else if !checks.active && readiness.scheduledCount}
						<p class="muted mt-1">Aktifkan sesi di Portal Admin saat ujian dimulai.</p>
					{/if}
				</details>
			{/if}
		</section>

		<section class="panel flex flex-col gap-3 p-5">
			<h3 class="panel-title">Akses ruang ujian</h3>
			{#if activeLanUrl}
				{#if lanOptions.length > 1}
					<Select ariaLabel="Jaringan untuk kode QR" options={lanOptions} value={currentIp} onchange={(ip) => (selectedLanIp = ip)} size="sm" />
				{/if}
				<div class="flex flex-wrap items-center gap-3">
					{#if qrDataUrl}
						<img src={qrDataUrl} alt="Kode QR alamat server LAN" width="112" height="112" />
					{:else}
						<span class="muted">{qrLoading ? 'Memuat QR…' : 'QR tidak tersedia'}</span>
					{/if}
					<div class="grid min-w-[145px] flex-1 gap-2">
						<strong class="tabular text-[15px]">{activeLanUrl}</strong>
						<Button variant="secondary" size="sm" onclick={handleCopyUrl}>
							<Icon name={copiedUrl ? 'check' : 'copy'} size={14} /> {copiedUrl ? 'Tersalin' : 'Salin alamat'}
						</Button>
					</div>
				</div>
				<p class="muted">Uji alamat dari perangkat peserta di jaringan yang sama sebelum dibagikan.</p>
			{:else if !isRunning}
				<p class="muted">Mulai server untuk membuka portal dan menampilkan alamat LAN.</p>
			{:else if localOnly}
				<p class="notice">Server hanya dapat dibuka di komputer ini.</p>
				<button class="text-link self-start" onclick={() => onNavigate('settings')}>Ubah alamat server</button>
			{:else}
				<p class="notice">Tidak ada alamat LAN yang cocok dengan pengaturan server.</p>
				<button class="text-link self-start" onclick={() => onNavigate('network')}>Periksa jaringan</button>
			{/if}
			<div class="mt-auto flex flex-wrap gap-x-4 gap-y-2 border-t border-[var(--border-default)] pt-3">
				{#each portals as portal}
					<button type="button" class="text-link inline-flex items-center gap-1" disabled={!isRunning} onclick={() => openPortal(portal.role)}>
						{portal.label}<Icon name="external-link" size={13} />
					</button>
				{/each}
			</div>
		</section>
	</div>

	<section class="panel px-5">
		<header class="flex flex-wrap items-center justify-between gap-2 py-4">
			<h3 class="panel-title">Token ujian</h3>
			{#if readiness}<span class="muted">{readiness.activeCount} aktif · {readiness.scheduledCount} terjadwal</span>{/if}
		</header>
		{#each sessions as session (session.sessionId)}
			<div class="flex flex-wrap items-center justify-between gap-3 border-t border-[var(--border-default)] py-3">
				<div>
					<strong>{session.examName || session.subjectName || session.sessionName}</strong>
					<p class="muted">{session.sessionName} · {session.status === 'aktif' ? 'Aktif' : 'Terjadwal'}
						{#if session.hasPackage === false || session.classCount === 0} · Belum lengkap{/if}
					</p>
				</div>
				{#if session.token}
					<div class="flex items-center gap-2">
						<button type="button" class="text-link" aria-label={'Tampilkan token ' + session.sessionName}
							aria-pressed={visibleToken === session.sessionId}
							onclick={() => (visibleToken = visibleToken === session.sessionId ? null : session.sessionId)}>
							{visibleToken === session.sessionId ? session.token : 'Lihat token'}
						</button>
						<Button variant="secondary" size="sm" aria-label={'Salin token ' + session.sessionName} onclick={() => handleCopyToken(session.sessionId, session.token)}>
							<Icon name={copiedTokenId === session.sessionId ? 'check' : 'copy'} size={14} /> Salin
						</Button>
					</div>
				{:else}<span class="muted">Belum ada token</span>{/if}
			</div>
		{:else}
			<p class="muted pb-5">{readiness ? 'Belum ada sesi aktif atau terjadwal.' : 'Data sesi belum dapat dibaca.'}</p>
		{/each}
		{#if pageCount > 1}
			<div class="flex flex-wrap items-center justify-end gap-3 py-3">
				<Button variant="secondary" size="sm" disabled={!page} onclick={() => (sessionPage = page - 1)}>Sebelumnya</Button>
				<span class="muted">{page + 1} / {pageCount}</span>
				<Button variant="secondary" size="sm" disabled={page + 1 >= pageCount} onclick={() => (sessionPage = page + 1)}>Berikutnya</Button>
			</div>
		{/if}
	</section>
</div>

<style>
	.metrics {display:grid;grid-template-columns:repeat(4,minmax(0,1fr));padding:14px 0;border-top:1px solid var(--border-default)}
	.metrics div {padding:0 20px}
	.metrics div + div {border-left:1px solid var(--border-default)}
	dt {color:var(--text-muted);font-size:var(--text-sm)}
	dd {font-size:1.125rem;font-weight:650;font-variant-numeric:tabular-nums;display:inline;margin-right:6px}
	.checks {margin-top:10px;font-size:0.875rem}
	.checks li {display:grid;grid-template-columns:18px minmax(0,1fr) auto;align-items:center;gap:8px;padding:8px 0}
	.checks li + li {border-top:1px solid var(--border-default)}
	.checks li > span:first-child {color:var(--status-warning)}
	.checks li > span.complete {color:var(--status-success)}
	@media(max-width:720px) {
		.metrics {grid-template-columns:repeat(2,minmax(0,1fr));row-gap:12px}
		.metrics div:nth-child(3) {border:none}
		.checks li {grid-template-columns:18px minmax(0,1fr);row-gap:1px}
		.checks li > :last-child {grid-column:2;text-align:left}
	}
</style>

<ConfirmDialog
	open={confirmServerAction === 'stop'}
	title="Hentikan server ujian?"
	message={status.activeStudents > 0
		? `Saat ini ada ${status.activeStudents} peserta yang tercatat sedang aktif. Menghentikan server akan memutus seluruh komputer peserta dan pengawas di ruang ujian.`
		: 'Seluruh komputer peserta dan pengawas yang sedang tersambung ke server ini akan terputus sampai server dinyalakan kembali.'}
	confirmLabel="Ya, hentikan server"
	danger
	loading={busyAction === 'stop'}
	onconfirm={executeConfirmedServerAction}
	oncancel={() => (confirmServerAction = 'none')}
/>

<ConfirmDialog
	open={confirmServerAction === 'restart'}
	title="Mulai ulang server ujian?"
	message={status.activeStudents > 0
		? `Saat ini ada ${status.activeStudents} peserta yang tercatat sedang aktif. Koneksi peserta dan pengawas akan terputus sesaat selama server dimulai ulang.`
		: 'Koneksi seluruh komputer peserta dan pengawas yang tersambung akan terputus sesaat selama server dimulai ulang.'}
	confirmLabel="Ya, mulai ulang server"
	loading={busyAction === 'restart'}
	onconfirm={executeConfirmedServerAction}
	oncancel={() => (confirmServerAction = 'none')}
/>
