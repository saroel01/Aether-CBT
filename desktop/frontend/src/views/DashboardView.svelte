<script lang="ts">
	import { connectionName, examChecks, lanAdapters, serverLabels } from '../lib/utils/readiness';
	import Button from '../lib/components/Button.svelte';
	import ConfirmDialog from '../lib/components/ConfirmDialog.svelte';
	import PageHead from '../lib/components/PageHead.svelte';
	import StatusBadge from '../lib/components/StatusBadge.svelte';
	import SubjectMark from '../lib/components/SubjectMark.svelte';
	import { dutySubject } from '../lib/utils/subject';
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
	import { copyToClipboard, formatUptime, getErrorMessage } from '../lib/utils/format';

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
		{role:'admin', label:'Halaman admin'}, {role:'teacher', label:'Halaman guru'},
		{role:'student', label:'Halaman siswa'}
	];
	const isRunning = $derived(status.state === 'running');

	interface Step { ok: boolean; label: string; go?: NavTab }
	const steps = $derived<Step[]>([
		{ ok: checks.server, label: checks.server ? 'Server menyala' : isRunning ? 'Data ujian tidak dapat dibaca' : 'Server belum menyala', ...(isRunning ? { go: 'maintenance' as const } : {}) },
		{ ok: checks.account, label: checks.account ? 'Akun admin tersedia' : 'Belum ada akun admin', go: 'maintenance' },
		{ ok: checks.lan, label: checks.lan ? 'Perangkat lain diizinkan masuk' : 'Izin perangkat lain belum pasti', go: localOnly ? 'settings' : 'network' },
		{ ok: checks.data, label: checks.data ? 'Data ujian lengkap' : 'Data ujian belum lengkap' },
		{ ok: checks.active, label: checks.active ? 'Ada jadwal yang aktif' : 'Belum ada jadwal yang aktif' }
	]);

	/** The database keeps UTC, sometimes as "2026-12-26 04:00:00" with no zone written. */
	const utc = (value: string) => new Date(/^\d{4}-\d\d-\d\d \d\d:\d\d(:\d\d)?$/.test(value) ? value.replace(' ', 'T') + 'Z' : value);

	function when(start: string, end: string): string {
		const from = utc(start);
		const to = utc(end);
		if (Number.isNaN(from.getTime()) || Number.isNaN(to.getTime())) return '';
		const day = new Intl.DateTimeFormat('id-ID', { weekday: 'long', day: 'numeric', month: 'long' }).format(from);
		const clock = new Intl.DateTimeFormat('id-ID', { hour: '2-digit', minute: '2-digit' });
		return `${day}, ${clock.format(from)}–${clock.format(to)}`;
	}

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
			toastState.success('Alamat disalin.');
			setTimeout(() => {
				copiedUrl = false;
			}, 1800);
		} else {
			toastState.error('Alamat belum tersalin. Ketik alamatnya secara manual.');
		}
	}

	async function handleCopyToken(sessionId: number, token: string): Promise<void> {
		const ok = await copyToClipboard(token);
		if (ok) {
			copiedTokenId = sessionId;
			toastState.success('Token ujian disalin.');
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

<div class="flex min-w-0 flex-col gap-5">
	<PageHead title="Beranda">
		<Button variant="secondary" loading={refreshingReadiness} onclick={handleManualRefresh}>
			<Icon name="refresh" size={16} /> Muat ulang
		</Button>
	</PageHead>

	{#if status.lastError}<p class="notice danger" role="alert">{status.lastError}</p>{/if}

	<section class="hero">
		{#if isRunning}
			<div class="min-w-0 flex-1">
				<p class="state"><span class="dot"></span>{serverLabels[status.state]}</p>
				{#if activeLanUrl}
					<p class="mt-4 t-sm text-[var(--night-muted)]">Alamat untuk siswa dan pengawas</p>
					<p class="address tabular">{activeLanUrl}</p>
					{#if lanOptions.length > 1}
						<div class="mt-3 w-64"><Select ariaLabel="Jaringan yang dipakai siswa" options={lanOptions} value={currentIp} onchange={(ip) => (selectedLanIp = ip)} size="sm" /></div>
					{/if}
				{:else}
					<p class="address">{localOnly ? 'Hanya bisa dibuka di komputer ini' : 'Komputer belum terhubung ke jaringan'}</p>
					<button type="button" class="link mt-2" onclick={() => onNavigate(localOnly ? 'settings' : 'network')}>{localOnly ? 'Ubah di Pengaturan' : 'Periksa jaringan'}</button>
				{/if}
				<div class="mt-5 flex flex-wrap gap-2">
					{#if activeLanUrl}
						<button type="button" class="light pressable ui-transition" onclick={handleCopyUrl}><Icon name={copiedUrl ? 'check' : 'copy'} size={16} />{copiedUrl ? 'Tersalin' : 'Salin alamat'}</button>
					{/if}
					<button type="button" class="ghost pressable ui-transition" disabled={!!busyAction} onclick={() => (confirmServerAction = 'restart')}><Icon name="refresh" size={16} />Nyalakan ulang</button>
					<button type="button" class="ghost pressable ui-transition" disabled={!!busyAction} onclick={() => (confirmServerAction = 'stop')}><Icon name="square" size={15} />Matikan</button>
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
			<div class="card"><dt><Icon name="users" size={16} />Siswa mengerjakan</dt><dd>{status.activeStudents}</dd></div>
			<div class="card"><dt><Icon name="laptop" size={16} />Perangkat terhubung</dt><dd>{status.lanDevices}</dd></div>
			<div class="card"><dt><Icon name="activity" size={16} />Lama menyala</dt><dd>{formatUptime(status.uptimeSeconds)}</dd></div>
		</dl>
	{/if}

	<div class="columns">
		<section class="card overflow-hidden">
			<h2 class="card-title px-5 py-4">Token ujian</h2>
			{#each sessions as session (session.sessionId)}
				{@const name = session.examName || session.subjectName || session.sessionName}
				<div class="exam">
					<SubjectMark name={dutySubject({ exam_name: session.examName, subject: session.subjectName }) || name} />
					<div class="min-w-0 flex-1">
						<h3>{name}</h3>
						<p class="muted">{when(session.startTime, session.endTime)}</p>
						{#if session.hasPackage === false || session.classCount === 0}<p class="t-sm text-[var(--status-warning)]">Jadwal belum lengkap</p>{/if}
					</div>
					{#if session.status === 'aktif'}<StatusBadge tone="success">Aktif</StatusBadge>{/if}
					{#if session.token}
						<button type="button" class="token tabular" aria-label={(visibleToken === session.sessionId ? 'Sembunyikan token ' : 'Tampilkan token ') + name}
							onclick={() => (visibleToken = visibleToken === session.sessionId ? null : session.sessionId)}>
							{visibleToken === session.sessionId ? session.token : 'Lihat token'}
						</button>
						<button type="button" class="copy ui-transition" aria-label={'Salin token ' + name} title="Salin token" onclick={() => handleCopyToken(session.sessionId, session.token)}>
							<Icon name={copiedTokenId === session.sessionId ? 'check' : 'copy'} size={16} />
						</button>
					{:else}<span class="muted">Belum ada token</span>{/if}
				</div>
			{:else}
				<p class="muted border-t border-[var(--border-default)] px-5 py-8 text-center">{readiness ? 'Belum ada jadwal ujian.' : 'Jadwal ujian belum dapat dibaca.'}</p>
			{/each}
			{#if pageCount > 1}
				<div class="flex items-center justify-end gap-3 border-t border-[var(--border-default)] px-5 py-3">
					<Button variant="secondary" size="sm" disabled={!page} onclick={() => (sessionPage = page - 1)}>Sebelumnya</Button>
					<span class="muted tabular">{page + 1} dari {pageCount}</span>
					<Button variant="secondary" size="sm" disabled={page + 1 >= pageCount} onclick={() => (sessionPage = page + 1)}>Berikutnya</Button>
				</div>
			{/if}
		</section>

		<div class="grid content-start gap-5">
			<section class="card p-5">
				<div class="flex items-baseline justify-between gap-2">
					<h2 class="card-title">Kesiapan</h2>
					<span class="muted tabular">{checks.count} dari 5</span>
				</div>
				<div class="bar" aria-hidden="true">{#each steps as step (step.label)}<i class:ok={step.ok}></i>{/each}</div>
				<ul class="checks">
					{#each steps as step (step.label)}
						<li>
							<span class="icon" class:ok={step.ok}><Icon name={step.ok ? 'check' : 'alert'} size={14} /></span>
							<span class="min-w-0 flex-1" class:font-medium={!step.ok}>{step.label}</span>
							{#if !step.ok && step.go}<button type="button" class="text-link" onclick={() => step.go && onNavigate(step.go)}>Perbaiki</button>{/if}
						</li>
					{/each}
				</ul>
				{#if readiness?.blockingReasons?.length}
					<ul class="note-box t-sm mt-2 grid max-h-32 gap-1 overflow-y-auto text-[var(--text-secondary)]">
						{#each readiness.blockingReasons as reason (reason)}<li>{reason}</li>{/each}
					</ul>
				{/if}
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

	.columns { display: grid; grid-template-columns: minmax(0, 1fr) 19rem; align-items: start; gap: 1.25rem; }
	@media (max-width: 66rem) { .columns { grid-template-columns: minmax(0, 1fr); } }
	.exam { display: flex; align-items: center; gap: .75rem; padding: .75rem 1.25rem; border-top: 1px solid var(--border-default); }
	h3 { font-size: var(--text-body); line-height: 1.35; font-weight: 600; }
	.token { min-height: 2.25rem; min-width: 5.5rem; text-align: right; font-weight: 600; color: var(--accent); }
	.token:hover { text-decoration: underline; }
	.copy { display: grid; place-items: center; width: 2.25rem; height: 2.25rem; border-radius: .5rem; color: var(--text-muted); }
	.copy:hover { color: var(--text-primary); background: var(--bg-subtle); }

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
		? `${status.activeStudents} siswa sedang mengerjakan ujian. Semua perangkat siswa dan pengawas akan terputus.`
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
		? `${status.activeStudents} siswa sedang mengerjakan ujian. Semua perangkat akan terputus sebentar.`
		: 'Semua perangkat akan terputus sebentar.'}
	confirmLabel="Nyalakan ulang"
	loading={busyAction === 'restart'}
	onconfirm={executeConfirmedServerAction}
	oncancel={() => (confirmServerAction = 'none')}
/>
