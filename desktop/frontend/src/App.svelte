<script lang="ts">
	import { onMount, tick } from 'svelte';
	import { addressChange, lanAdapters, serverLabels } from './lib/utils/readiness';
	import ConfirmDialog from './lib/components/ConfirmDialog.svelte';
	import BrandMark from './lib/components/BrandMark.svelte';
	import Icon, { type IconName } from './lib/components/Icon.svelte';
	import SegmentedControl, { type SegmentOption } from './lib/components/SegmentedControl.svelte';
	import ThemeToggle from './lib/components/ThemeToggle.svelte';
	import ToastContainer from './lib/components/ToastContainer.svelte';
	import { desktopApi, isWailsRuntime } from './lib/bridge';
	import { themeState } from './lib/stores/theme.svelte';
	import { toastState } from './lib/stores/toast.svelte';
	import type {
		AdminStatus,
		ConnectedClientsSnapshot,
		DoctorCheck,
		LogEntry,
		NavTab,
		NetworkOverview,
		PublicConfig,
		SafetyStatus,
		ServerStatus
	} from './lib/types';
	import { getErrorMessage } from './lib/utils/format';
	import ClientsView from './views/ClientsView.svelte';
	import DashboardView from './views/DashboardView.svelte';
	import LogsView from './views/LogsView.svelte';
	import MaintenanceView from './views/MaintenanceView.svelte';
	import NetworkView from './views/NetworkView.svelte';
	import SettingsView from './views/SettingsView.svelte';

	interface NavItem {
		id: NavTab;
		label: string;
		icon: IconName;
	}

	const navItems: ReadonlyArray<NavItem> = [
		{ id: 'dashboard', label: 'Beranda', icon: 'home' },
		{ id: 'clients', label: 'Siswa terhubung', icon: 'users' },
		{ id: 'maintenance', label: 'Data dan akun', icon: 'folder' },
		{ id: 'settings', label: 'Pengaturan', icon: 'settings' },
		{ id: 'network', label: 'Bantuan teknis', icon: 'wrench' }
	];

	let runtimeConnected = $state(isWailsRuntime());
	let initialLoading = $state(true);
	let activeTab = $state<NavTab>('dashboard');
	let busyAction = $state('');

	let status = $state<ServerStatus>({
		state: 'stopped',
		host: '',
		port: 3000,
		listenAddr: '',
		startedAt: '',
		uptimeSeconds: 0,
		databasePath: '',
		databaseOk: false,
		databaseBytes: 0,
		activeStudents: 0,
		lanDevices: 0,
		lastError: '',
		appVersion: '2.0.0'
	});

	let config = $state<PublicConfig>({
		host: '',
		port: 3000,
		dataDir: '',
		soalDir: '',
		autoStartServer: false,
		theme: 'system',
		backupCopyDir: '',
		configPath: ''
	});

	let network = $state<NetworkOverview | null>(null);
	/** The app opens and turns the server on when the computer starts. Null until known. */
	let startsItself = $state<boolean | null>(null);
	let doctorChecks = $state<DoctorCheck[]>([]);
	let adminStatus = $state<AdminStatus | null>(null);
	let safety = $state<SafetyStatus | null>(null);
	let closeRequested = $state(false);
	let quitting = $state(false);
	let clients = $state<ConnectedClientsSnapshot>({ activeSessions: [], lanDevices: [] });
	let logs = $state<LogEntry[]>([]);
	let unreadErrorLogs = $state(0);

	/** Network help and the server log share one place in the menu. */
	const helpTabs: ReadonlyArray<SegmentOption<'network' | 'logs'>> = [
		{ value: 'network', label: 'Jaringan' },
		{ value: 'logs', label: 'Catatan server' }
	];
	const menuTab = $derived(activeTab === 'logs' ? 'network' : activeTab);
	let workspace = $state<HTMLElement>();
	let pendingTab = $state<NavTab | null>(null);
	let settingsDirty = $state(false);
	let startupError = $state('');
	let clientError = $state(false);
	let themeBusy = $state(false);
	let sharedIp = $state('');
	let addressPicked = $state(false);
	const moved = $derived(addressChange(sharedIp, status, network));
	const addresses = $derived(lanAdapters(status, network).map((iface) => iface.ipv4));
	/** Another port that works, while the server cannot start on the chosen one. */
	let freePort = $state(0);
	let statusVersion = 0;
	let networkVersion = 0;
	let clientVersion = 0;
	let dataVersion = 0;

	// The first address stands until the proctor picks or confirms another one, also after a restart.
	// Until somebody uses the server it follows the connection that leads to the router.
	$effect(() => {
		const best = addresses[0];
		if (best && (!sharedIp || (!addressPicked && !moved && status.lanDevices === 0))) sharedIp = best;
	});

	$effect(() => {
		if (status.state !== 'error') {
			freePort = 0;
			return;
		}
		let current = true;
		void desktopApi.checkPort(config.host, config.port)
			.then((check) => { if (current) freePort = check.available ? 0 : check.suggestedPort; })
			.catch(() => {});
		return () => { current = false; };
	});

	async function loadAll(): Promise<void> {
		runtimeConnected = isWailsRuntime();
		startupError = '';
		initialLoading = true;
		try {
			if (!runtimeConnected) return;
			const cfg = await desktopApi.getConfig();
			config = cfg;
			themeState.set(cfg.theme);
			await refreshStatus();
			const results = await Promise.allSettled([
				refreshNetwork(), refreshClients(), refreshMaintenance(),
				desktopApi.getStartsItself().then(value => { startsItself = value; }),
				desktopApi.getLogs().then(list => {
					const known = new Set(list.map(entry => entry.id));
					logs = [...list, ...logs.filter(item => !known.has(item.id))].slice(-500);
				})
			]);
			for (const result of results) {
				if (result.status === 'rejected') reportFailure(result.reason);
			}
		} catch (err) {
			startupError = getErrorMessage(err, 'Tidak dapat membaca pengaturan dan status server.');
		} finally {
			initialLoading = false;
		}
	}

	function reportFailure(err: unknown) {
		toastState.error(getErrorMessage(err, 'Pembaruan gagal. Periksa kembali status.'));
	}

	async function refreshStatus() {
		const version = ++statusVersion;
		const next = await desktopApi.getServerStatus();
		if (version === statusVersion) status = next;
	}

	async function refreshNetwork() {
		const version = ++networkVersion;
		try {
			const next = await desktopApi.getNetworkOverview();
			if (version === networkVersion) network = next;
		} catch (error) {
			if (version === networkVersion) network = null;
			throw error;
		}
	}

	async function refreshClients() {
		const version = ++clientVersion;
		try {
			const next = await desktopApi.getConnectedClients();
			if (version === clientVersion) {
				clients = next;
				clientError = false;
			}
		} catch {
			if (version === clientVersion) clientError = true;
		}
	}

	async function refreshData() {
		const version = ++dataVersion;
		const [adm, safe] = await Promise.allSettled([desktopApi.getAdminStatus(), desktopApi.getSafetyStatus()]);
		if (version !== dataVersion) return;
		adminStatus = adm.status === 'fulfilled' ? adm.value : null;
		safety = safe.status === 'fulfilled' ? safe.value : null;
		if (adm.status === 'rejected') throw adm.reason;
		if (safe.status === 'rejected') throw safe.reason;
	}

	async function refreshMaintenance() {
		await Promise.all([refreshData(), desktopApi.runDoctor().then(doc => { doctorChecks = doc; },
			err => { doctorChecks = []; throw err; })]);
	}

	async function refreshReadinessAndStatus() {
		await Promise.all([refreshStatus(), refreshNetwork(), refreshData(), refreshClients()]);
	}

	async function saveTheme(pref: PublicConfig['theme']) {
		if (themeBusy || busyAction) {
			themeState.set(config.theme);
			return;
		}
		themeBusy = true;
		try {
			const { host, port, dataDir, soalDir } = config;
			const saved = await desktopApi.saveConfig({ host, port, dataDir, soalDir, theme: pref });
			config.theme = saved.theme;
		} catch (err) {
			themeState.set(config.theme);
			reportFailure(err);
		} finally {
			themeBusy = false;
		}
	}

	async function handleStart(): Promise<void> {
		busyAction = 'start';
		try {
			status = await desktopApi.startServer();
			toastState.success('Server ujian menyala.');
			await Promise.all([refreshNetwork(), refreshClients(), refreshMaintenance()]).catch(reportFailure);
		} catch (err) {
			await refreshStatus().catch(reportFailure);
			toastState.error(getErrorMessage(err, 'Gagal menyalakan server.'));
		} finally {
			busyAction = '';
		}
	}

	async function handleFreePort(): Promise<void> {
		const { host, dataDir, soalDir, theme } = config;
		try {
			config = await desktopApi.saveConfig({ host, port: freePort, dataDir, soalDir, theme });
		} catch (err) {
			toastState.error(getErrorMessage(err, 'Port belum diganti.'));
			return;
		}
		await handleStart();
	}

	async function handleStop(): Promise<void> {
		busyAction = 'stop';
		try {
			status = await desktopApi.stopServer();
			clients = { activeSessions: [], lanDevices: [] };
			toastState.success('Server ujian dihentikan.');
		} catch (err) {
			toastState.error(getErrorMessage(err, 'Gagal menghentikan server.'));
		} finally {
			busyAction = '';
		}
	}

	async function handleRestart(): Promise<void> {
		busyAction = 'restart';
		try {
			status = await desktopApi.restartServer();
			toastState.success('Server ujian sudah menyala kembali.');
			await Promise.all([refreshNetwork(), refreshClients(), refreshMaintenance()]).catch(reportFailure);
		} catch (err) {
			await refreshStatus().catch(reportFailure);
			toastState.error(getErrorMessage(err, 'Gagal memulai ulang server.'));
		} finally {
			busyAction = '';
		}
	}

	async function handleConfigSaved(next: PublicConfig, restartNow: boolean): Promise<void> {
		config = next;
		toastState.success('Pengaturan disimpan.');
		await refreshReadinessAndStatus().catch(reportFailure);
		if (restartNow) {
			await handleRestart();
		}
	}

	async function handleClearLogs(): Promise<void> {
		const lastId = logs[logs.length - 1]?.id ?? 0;
		try {
			await desktopApi.clearLogs();
		} catch (err) {
			reportFailure(err);
			return;
		}
		logs = logs.filter(entry => entry.id > lastId);
		unreadErrorLogs = 0;
		toastState.success('Tampilan catatan dikosongkan.');
	}

	function selectTab(tab: NavTab): void {
		if (settingsDirty && activeTab === 'settings' && tab !== 'settings') {
			pendingTab = tab;
			return;
		}
		activeTab = tab;
		void tick().then(() => {
			workspace?.scrollTo(0, 0);
			workspace?.focus({ preventScroll: true });
		});
		if (tab === 'logs') {
			unreadErrorLogs = 0;
		}
		if (!isWailsRuntime()) return;
		if (tab === 'dashboard') {
			void refreshReadinessAndStatus().catch(reportFailure);
		} else if (tab === 'network' || tab === 'clients') {
			void Promise.all([refreshNetwork(), refreshClients()]).catch(reportFailure);
		} else if (tab === 'maintenance') {
			void refreshMaintenance().catch(reportFailure);
		}
	}

	onMount(() => {
		void loadAll();

		const offLog = desktopApi.onServerLog((entry) => {
			const next = [...logs, entry];
			logs = next.length > 500 ? next.slice(next.length - 500) : next;
			if (entry.level === 'error' && activeTab !== 'logs') {
				unreadErrorLogs += 1;
			}
		});

		const offStatus = desktopApi.onServerStatus((nextStatus) => {
			statusVersion++;
			status = nextStatus;
		});

		const offClose = desktopApi.onCloseRequested(() => {
			void refreshStatus().catch(() => {});
			closeRequested = true;
		});

		const offNetwork = desktopApi.onNetworkChanged(() => {
			void refreshNetwork().then(() => {
				if (moved) toastState.warning(moved.to ? 'Alamat ujian berubah. Lihat Beranda.' : 'Jaringan terputus. Lihat Beranda.');
			}).catch(reportFailure);
		});

		// Refresh when the proctor comes back from the browser.
		const onWindowFocus = () => {
			if (isWailsRuntime() && !initialLoading && !startupError) {
				void refreshReadinessAndStatus().catch(reportFailure);
			}
		};
		window.addEventListener('focus', onWindowFocus);

		const timer = setInterval(() => {
			if (isWailsRuntime() && status.state === 'running' && activeTab === 'clients') {
				void refreshClients();
			}
		}, 5000);

		const safetyTimer = setInterval(() => {
			if (isWailsRuntime() && !initialLoading) void desktopApi.getSafetyStatus().then((next) => (safety = next)).catch(() => {});
		}, 10_000);

		return () => {
			offLog();
			offStatus();
			offClose();
			offNetwork();
			clearInterval(safetyTimer);
			window.removeEventListener('focus', onWindowFocus);
			clearInterval(timer);
		};
	});
</script>

{#snippet switcher()}
	<div><SegmentedControl options={helpTabs} value={activeTab === 'logs' ? 'logs' : 'network'} onchange={selectTab} ariaLabel="Bagian bantuan teknis" /></div>
{/snippet}

{#if initialLoading || !runtimeConnected || startupError}
	<div class="grid min-h-screen place-items-center p-5">
		<section class="card w-full max-w-lg p-6">
			<BrandMark />
			{#if initialLoading}
				<p role="status" class="mt-5">Membaca pengaturan dan status server…</p>
			{:else if startupError}
				<p role="alert" class="my-5 text-[var(--status-danger)]">{startupError}</p>
				<button type="button" class="text-link" onclick={loadAll}>Coba lagi</button>
			{:else}
				<h1 class="mt-5 t-section">Buka lewat aplikasi Aether CBT Proctor</h1>
				<p class="mt-2 text-[var(--text-secondary)]">Halaman ini hanya berfungsi di dalam aplikasi untuk Windows atau Linux.</p>
				<div class="mt-5"><ThemeToggle /></div>
			{/if}
		</section>
	</div>
{:else}
	<div class="flex h-screen w-full overflow-hidden bg-[var(--bg-canvas)] text-[var(--text-primary)]">
		<aside class="side">
			<div class="px-3 pt-2"><BrandMark onNight /></div>

			<nav aria-label="Navigasi utama" class="mt-7 flex flex-col gap-1">
				{#each navItems as item (item.id)}
					<button type="button" class="nav ui-transition" aria-current={menuTab === item.id ? 'page' : undefined} onclick={() => selectTab(item.id)}>
						<Icon name={item.icon} size={18} />
						<span class="flex-1">{item.label}</span>
						{#if item.id === 'network' && unreadErrorLogs > 0}
							<span class="count tabular">{unreadErrorLogs}<span class="sr-only"> kesalahan baru</span></span>
						{/if}
					</button>
				{/each}
			</nav>

			<div class="mt-auto grid gap-3">
				<p class="flex items-center gap-2.5 px-3 text-[var(--night-text)] t-sm">
					<span class="dot" class:on={status.state === 'running'} class:bad={status.state === 'error'}></span>{serverLabels[status.state]}
				</p>
				<div class="theme"><ThemeToggle fullWidth iconOnly onSelect={saveTheme} /></div>
				<p class="px-3 t-dense tabular text-[var(--night-muted)]">Versi {status.appVersion || '2.0.0'}</p>
			</div>
		</aside>

		<!-- Main Workspace Content -->
		<main bind:this={workspace} tabindex="-1" class="min-w-0 flex-1 overflow-y-auto outline-none">
			<div class="mx-auto max-w-[1120px] px-8 py-8">
				{#if activeTab === 'dashboard'}
					<DashboardView
						{status}
						{network}
						{adminStatus}
						{safety}
						{busyAction}
						{moved}
						{freePort}
						address={moved ? moved.to : sharedIp}
						onAddress={(ip) => { sharedIp = ip; addressPicked = true; }}
						onFreePort={handleFreePort}
						onStart={handleStart}
						onStop={handleStop}
						onRestart={handleRestart}
						onRefreshAll={refreshReadinessAndStatus}
						onNavigate={selectTab}
					/>
				{:else if activeTab === 'clients'}
					<ClientsView {clients} {clientError} {status} onRefresh={refreshClients} />
				{:else if activeTab === 'network'}
					<NetworkView
						{switcher}
						{network}
						{safety}
						{status}
						serverPort={status.port || config.port || 3000}
						onRefreshNetwork={refreshNetwork}
					/>
				{:else if activeTab === 'settings'}
					<SettingsView
						{config}
						{startsItself}
						{network}
						serverRunning={['starting', 'running', 'stopping'].includes(status.state)}
						{themeBusy}
						bind:dirty={settingsDirty}
						onConfigSaved={handleConfigSaved}
						onStartsItself={(next) => (startsItself = next)}
					/>
				{:else if activeTab === 'maintenance'}
					<MaintenanceView
						{doctorChecks}
						{status}
						{adminStatus}
						{safety}
						{config}
						onConfig={(next) => (config = next)}
						onRefreshMaintenance={refreshMaintenance}
					/>
				{:else if activeTab === 'logs'}
					<LogsView {logs} {switcher} logFile={safety?.logFile ?? ''} onClear={handleClearLogs} />
				{/if}
			</div>
		</main>
	</div>
{/if}

<ConfirmDialog
	open={pendingTab !== null}
	title="Buang perubahan pengaturan?"
	message="Perubahan yang belum disimpan akan hilang jika Anda pindah halaman."
	confirmLabel="Buang perubahan" danger
	oncancel={() => (pendingTab = null)}
	onconfirm={() => {
		settingsDirty = false;
		if (pendingTab) selectTab(pendingTab);
		pendingTab = null;
	}}
/>

<ConfirmDialog
	open={closeRequested}
	title={quitting ? 'Menutup aplikasi' : 'Tutup aplikasi dan matikan server?'}
	message={quitting ? 'Server dimatikan, lalu cadangan terakhir dibuat. Jendela ini menutup sendiri.' : status.activeStudents > 0
		? `${status.activeStudents} siswa masih terhubung. Semua perangkat siswa dan pengawas akan terputus.`
		: 'Ujian tidak dapat dibuka sampai aplikasi ini dibuka dan server dinyalakan lagi.'}
	confirmLabel="Tutup dan matikan" danger
	loading={quitting}
	oncancel={() => (closeRequested = false)}
	onconfirm={async () => {
		quitting = true;
		try {
			await desktopApi.confirmQuit();
		} catch (err) {
			quitting = false;
			reportFailure(err);
		}
	}}
/>

<ToastContainer />

<style>
	.side { display: flex; flex-direction: column; flex: 0 0 14.5rem; padding: 1rem .75rem; overflow-y: auto; background: var(--night); }
	.nav { display: flex; align-items: center; gap: .75rem; min-height: 2.5rem; padding-inline: .75rem; border-radius: .5rem; text-align: left; font-size: var(--text-sm); font-weight: 500; color: var(--night-muted); }
	.nav:hover { color: var(--night-text); background: rgb(255 255 255 / .06); }
	.nav[aria-current='page'] { color: #fff; background: rgb(255 255 255 / .13); }
	.nav:focus-visible { outline-color: #fff; outline-offset: -2px; }
	.count { min-width: 1.25rem; padding: 0 .375rem; border-radius: 1rem; text-align: center; font-size: var(--text-dense); font-weight: 600; color: #fff; background: #B0332C; }
	.dot { width: .5rem; height: .5rem; border-radius: 50%; background: var(--night-muted); }
	.dot.on { background: #3BB985; }
	.dot.bad { background: #F3A29B; }
	.theme { --bg-subtle: rgb(255 255 255 / .06); --bg-surface: rgb(255 255 255 / .16); --border-strong: transparent; --text-muted: var(--night-muted); --text-primary: #fff; }
</style>
