<script lang="ts">
	import { connectionName, isLocalOnly, lanAdapters, readinessSteps, serverLabels } from '../lib/utils/readiness';
	import Button from '../lib/components/Button.svelte';
	import ConfirmDialog from '../lib/components/ConfirmDialog.svelte';
	import PageHead from '../lib/components/PageHead.svelte';
	import Icon from '../lib/components/Icon.svelte';
	import Select, { type SelectOption } from '../lib/components/Select.svelte';
	import { desktopApi } from '../lib/bridge';
	import { toastState } from '../lib/stores/toast.svelte';
	import type {
		AdminStatus,
		NetworkOverview,
		NavTab,
		PortalRole,
		SafetyStatus,
		ServerStatus
	} from '../lib/types';
	import { copyToClipboard, formatBytes, formatUptime, getErrorMessage } from '../lib/utils/format';

	interface Props {
		status: ServerStatus;
		network: NetworkOverview | null;
		adminStatus: AdminStatus | null;
		safety: SafetyStatus | null;
		busyAction: string;
		/** The address students use, and what became of it when this computer got another one. */
		address: string;
		moved: { from: string; to: string } | null;
		onAddress: (ip: string) => void;
		/** Another port that works, or 0. */
		freePort: number;
		onFreePort: () => Promise<void>;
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
		safety,
		busyAction,
		address,
		moved,
		onAddress,
		freePort,
		onFreePort,
		onStart,
		onStop,
		onRestart,
		onRefreshAll,
		onNavigate
	}: Props = $props();

	let qrDataUrl = $state('');
	let qrLoading = $state(false);
	let copiedUrl = $state(false);
	const localOnly = $derived(isLocalOnly(status));
	const portals: {role: PortalRole; label: string}[] = [
		{role:'admin', label:'Halaman admin'}, {role:'teacher', label:'Halaman guru'},
		{role:'student', label:'Halaman siswa'}
	];
	const isRunning = $derived(status.state === 'running');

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

	const isTransitioning = $derived(status.state === 'starting' || status.state === 'stopping');

	const lanOptions = $derived<SelectOption<string>[]>(
		lanAdapters(status, network).map((iface) => ({
			value: iface.ipv4,
			label: `${connectionName(iface)} (${iface.ipv4})`
		}))
	);

	const currentIp = $derived(lanOptions.some(item => item.value === address)
		? address : lanOptions[0]?.value ?? '');
	const steps = $derived(readinessSteps(status, network, adminStatus, safety, currentIp));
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
			toastState.success('Alamat disalin.');
			setTimeout(() => {
				copiedUrl = false;
			}, 1800);
		} else {
			toastState.error('Alamat belum tersalin. Ketik alamatnya secara manual.');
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
			toastState.success('Status diperbarui.');
		} catch (err) {
			toastState.error(getErrorMessage(err, 'Status belum diperbarui.'));
		} finally {
			refreshingReadiness = false;
		}
	}

</script>

<div class="flex min-w-0 flex-col gap-5">
	<PageHead title="Beranda">
		<Button variant="secondary" loading={refreshingReadiness} onclick={handleManualRefresh}>
			<Icon name="refresh" size={16} /> Muat ulang
		</Button>
	</PageHead>

	{#if safety?.diskLow}
		<p class="notice {safety.diskFreeBytes < 200 * 1024 * 1024 ? 'danger' : ''}" role="alert">
			Ruang disk hampir penuh, tersisa {formatBytes(safety.diskFreeBytes)}. Hapus berkas yang tidak dipakai supaya jawaban siswa tetap tersimpan.
		</p>
	{/if}
	{#if status.lastError}
		<div class="notice danger flex flex-wrap items-center justify-between gap-3" role="alert">
			<p>{status.lastError}</p>
			{#if freePort}<Button variant="secondary" size="sm" disabled={!!busyAction} onclick={onFreePort}>Pakai port {freePort}</Button>{/if}
		</div>
	{/if}
	{#if moved}
		<div class="notice danger flex flex-wrap items-center justify-between gap-3" role="alert">
			{#if moved.to}
				<p class="min-w-0 flex-1">Alamat ujian berubah dari {moved.from} menjadi {moved.to}. Bagikan alamat atau kode QR yang baru, karena alamat lama tidak bisa dibuka lagi.</p>
				<Button variant="secondary" size="sm" onclick={() => onAddress(moved.to)}>Sudah dibagikan</Button>
			{:else}
				<p>Alamat {moved.from} tidak ada lagi di komputer ini, jadi siswa terputus. Periksa Wi-Fi atau kabel LAN.</p>
			{/if}
		</div>
	{/if}

	<section class="hero">
		{#if isRunning}
			<div class="min-w-0 flex-1">
				<p class="state"><span class="dot"></span>{serverLabels[status.state]}</p>
				{#if activeLanUrl}
					<p class="mt-4 t-sm text-[var(--night-muted)]">Alamat untuk siswa dan pengawas</p>
					<p class="address tabular">{activeLanUrl}</p>
					{#if lanOptions.length > 1}
						<div class="mt-3 w-64"><Select ariaLabel="Jaringan yang dipakai siswa" options={lanOptions} value={currentIp} onchange={onAddress} size="sm" /></div>
					{/if}
				{:else}
					<p class="address">{localOnly ? 'Hanya bisa dibuka di komputer ini' : 'Komputer belum terhubung ke jaringan'}</p>
					<button type="button" class="link mt-2" onclick={() => onNavigate(localOnly ? 'settings' : 'network')}>{localOnly ? 'Ubah di Pengaturan' : 'Periksa jaringan'}</button>
				{/if}
				<div class="mt-5 flex flex-wrap gap-2">
					{#if activeLanUrl}
						<button type="button" class="light pressable ui-transition" onclick={handleCopyUrl}><Icon name={copiedUrl ? 'check' : 'copy'} size={16} />{copiedUrl ? 'Tersalin' : 'Salin alamat'}</button>
					{/if}
					<button type="button" class="ghost pressable ui-transition" disabled={!!busyAction} onclick={() => (confirmServerAction = 'restart')}><Icon name="restart" size={16} />Nyalakan ulang</button>
					<button type="button" class="ghost pressable ui-transition" disabled={!!busyAction} onclick={() => (confirmServerAction = 'stop')}><Icon name="stop" size={15} />Matikan</button>
				</div>
			</div>
			{#if activeLanUrl}
				<div class="grid shrink-0 justify-items-center gap-2">
					<div class="qr">
						{#if qrDataUrl}<img src={qrDataUrl} alt="Kode QR alamat ujian" width="160" height="160" />{:else}<span class="t-sm">{qrLoading ? 'Memuat…' : 'Kode QR tidak tersedia'}</span>{/if}
					</div>
					<p class="t-sm text-center text-[var(--night-muted)]">Pindai dengan kamera HP</p>
				</div>
			{/if}
		{:else}
			<div class="min-w-0 flex-1">
				<p class="state"><span class="dot off"></span>{serverLabels[status.state]}</p>
				<p class="address">{isTransitioning ? 'Tunggu sebentar' : 'Siswa belum bisa membuka ujian'}</p>
			</div>
			<button type="button" class="light big pressable ui-transition" disabled={!!busyAction || isTransitioning} onclick={onStart}><Icon name="play" size={18} />{busyAction === 'start' ? 'Menyalakan…' : 'Nyalakan server'}</button>
		{/if}
	</section>

	{#if isRunning}
		<dl class="stats">
			<div class="card"><dt><Icon name="users" size={16} />Siswa terhubung</dt><dd>{status.activeStudents}</dd></div>
			<div class="card"><dt><Icon name="laptop" size={16} />Perangkat terhubung</dt><dd>{status.lanDevices}</dd></div>
			<div class="card"><dt><Icon name="clock" size={16} />Lama menyala</dt><dd>{formatUptime(status.uptimeSeconds)}</dd></div>
		</dl>
	{/if}

	<div class="columns">
		<section class="card p-5">
			<div class="flex items-baseline justify-between gap-2">
				<h2 class="card-title">Kesiapan</h2>
				<span class="muted tabular">{steps.filter((step) => step.ok).length} dari {steps.length}</span>
			</div>
			<div class="bar" aria-hidden="true">{#each steps as step (step.id)}<i class:ok={step.ok}></i>{/each}</div>
			<ul class="checks">
				{#each steps as step (step.id)}
					<li>
						<span class="icon" class:ok={step.ok}><Icon name={step.ok ? 'check' : 'alert'} size={14} /></span>
						<span class="min-w-0 flex-1" class:font-medium={!step.ok}>{step.label}</span>
						{#if !step.ok && step.go}<button type="button" class="text-link" onclick={() => step.go && onNavigate(step.go)}>Perbaiki</button>{/if}
					</li>
				{/each}
			</ul>
			{#if isRunning && safety?.power.hasBattery}<p class="mt-2 t-sm text-[var(--text-secondary)]">Jangan tutup layar laptop selama ujian.</p>{/if}
		</section>

		<section class="card overflow-hidden">
			<h2 class="card-title px-5 py-4">Buka di komputer ini</h2>
			{#each portals as portal (portal.role)}
				<button type="button" class="portal ui-transition" disabled={!isRunning} onclick={() => openPortal(portal.role)}>
					{portal.label}<Icon name="external-link" size={15} />
				</button>
			{/each}
		</section>
	</div>
</div>

<style>
	.hero { display: flex; align-items: center; gap: 1.5rem; min-height: 9rem; padding: 1.5rem; border-radius: .875rem; color: var(--night-text); background: radial-gradient(90% 160% at 0% 0%, #27407F 0%, transparent 60%), #101A33; }
	.state { display: flex; align-items: center; gap: .5rem; font-weight: 500; }
	.dot { width: .5rem; height: .5rem; border-radius: 50%; background: #3BB985; }
	.dot.off { background: var(--night-muted); }
	.address { margin-top: .25rem; font-size: 1.625rem; line-height: 1.25; font-weight: 600; letter-spacing: -.02em; overflow-wrap: anywhere; }
	.hero button { display: inline-flex; align-items: center; justify-content: center; gap: .5rem; }
	.light, .ghost { min-height: 2.5rem; padding-inline: 1rem; border-radius: .5rem; font-weight: 500; }
	.light { color: #1C3266; background: #fff; }
	.light:hover:not(:disabled) { background: #E8EDFA; }
	.light.big { min-height: 3rem; padding-inline: 1.5rem; }
	.ghost { color: var(--night-text); background: rgb(255 255 255 / .12); }
	.ghost:hover:not(:disabled) { background: rgb(255 255 255 / .2); }
	.hero button:disabled { opacity: .55; }
	.hero button:focus-visible { outline-color: #fff; }
	.link { text-decoration: underline; }
	.qr { display: grid; place-items: center; width: 10rem; height: 10rem; overflow: hidden; border-radius: .875rem; text-align: center; color: #3F4A60; background: #fff; }

	.stats { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 1rem; }
	.stats .card { padding: 1rem 1.25rem; }
	dt { display: flex; align-items: center; gap: .5rem; font-size: var(--text-sm); color: var(--text-secondary); }
	dt :global(svg) { color: var(--accent-vivid); }
	dd { margin-top: .25rem; font-size: 1.5rem; line-height: 1.2; font-weight: 600; letter-spacing: -.02em; font-variant-numeric: tabular-nums; }

	.columns { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); align-items: start; gap: 1.25rem; }

	.bar { display: flex; gap: .25rem; margin: .75rem 0 .5rem; }
	.bar i { flex: 1; height: .25rem; border-radius: 1rem; background: var(--status-warning-vivid); }
	.bar i.ok { background: var(--status-success-vivid); }
	.checks li { display: flex; align-items: center; gap: .625rem; min-height: 2.25rem; font-size: var(--text-sm); }
	.icon { display: grid; place-items: center; width: 1.5rem; height: 1.5rem; flex-shrink: 0; border-radius: 50%; color: var(--status-warning); background: var(--status-warning-soft); }
	.icon.ok { color: var(--status-success); background: var(--status-success-soft); }
	.portal { display: flex; align-items: center; justify-content: space-between; width: 100%; min-height: 2.75rem; padding-inline: 1.25rem; border-top: 1px solid var(--border-default); font-weight: 500; }
	.portal :global(svg) { color: var(--text-muted); }
	.portal:hover:not(:disabled) { background: var(--bg-canvas); }
	.portal:disabled { color: var(--text-muted); }
	.portal:focus-visible { outline-offset: -2px; }
</style>

<ConfirmDialog
	open={confirmServerAction === 'stop'}
	title="Matikan server ujian?"
	message={status.activeStudents > 0
		? `${status.activeStudents} siswa masih terhubung. Semua perangkat siswa dan pengawas akan terputus.`
		: 'Ujian tidak dapat dibuka sampai server dinyalakan lagi.'}
	confirmLabel="Matikan server"
	danger
	loading={busyAction === 'stop'}
	onconfirm={executeConfirmedServerAction}
	oncancel={() => (confirmServerAction = 'none')}
/>

<ConfirmDialog
	open={confirmServerAction === 'restart'}
	title="Nyalakan ulang server ujian?"
	message={status.activeStudents > 0
		? `${status.activeStudents} siswa masih terhubung. Semua perangkat akan terputus sebentar.`
		: 'Semua perangkat akan terputus sebentar.'}
	confirmLabel="Nyalakan ulang"
	loading={busyAction === 'restart'}
	onconfirm={executeConfirmedServerAction}
	oncancel={() => (confirmServerAction = 'none')}
/>
