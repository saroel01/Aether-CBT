<script lang="ts">
	import { onMount, tick } from 'svelte';
	import { serverLabels, examChecks } from './lib/utils/readiness';
	import ConfirmDialog from './lib/components/ConfirmDialog.svelte';
	import BrandMark from './lib/components/BrandMark.svelte';
	import Icon, { type IconName } from './lib/components/Icon.svelte';
	import ThemeToggle from './lib/components/ThemeToggle.svelte';
	import ToastContainer from './lib/components/ToastContainer.svelte';
	import { desktopApi, isWailsRuntime } from './lib/bridge';
	import { themeState } from './lib/stores/theme.svelte';
	import { toastState } from './lib/stores/toast.svelte';
	import type {
		AdminStatus,
		AutostartStatus,
		ConnectedClientsSnapshot,
		DoctorCheck,
		ExamReadiness,
		LogEntry,
		NavTab,
		NetworkOverview,
		PublicConfig,
		ServerStatus
	} from './lib/types';
	import { getErrorMessage } from './lib/utils/format';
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
		{ id: 'dashboard', label: 'Ringkasan', icon: 'server' },
		{ id: 'network', label: 'Jaringan & peserta', icon: 'globe' },
		{ id: 'settings', label: 'Pengaturan', icon: 'settings' },
		{ id: 'maintenance', label: 'Pemeliharaan', icon: 'wrench' },
		{ id: 'logs', label: 'Log server', icon: 'terminal' }
	];

	let runtimeConnected = $state(isWailsRuntime());
	let initialLoading = $state(true);
	let activeTab = $state<NavTab>('dashboard');
	let mobileMenuOpen = $state(false);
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
		configPath: ''
	});

	let network = $state<NetworkOverview | null>(null);
	let autostart = $state<AutostartStatus | null>(null);
	let doctorChecks = $state<DoctorCheck[]>([]);
	let adminStatus = $state<AdminStatus | null>(null);
	let readiness = $state<ExamReadiness | null>(null);
	let clients = $state<ConnectedClientsSnapshot>({ activeSessions: [], lanDevices: [] });
	let logs = $state<LogEntry[]>([]);
	let unreadErrorLogs = $state(0);

	const checks = $derived(examChecks(status, network, adminStatus, readiness));
	let workspace = $state<HTMLElement>();
	let pendingTab = $state<NavTab | null>(null);
	let settingsDirty = $state(false);
	let startupError = $state('');
	let clientError = $state(false);
	let themeBusy = $state(false);
	let statusVersion = 0;
	let networkVersion = 0;
	let clientVersion = 0;
	let dataVersion = 0;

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
				desktopApi.getAutostartStatus().then(value => { autostart = value; }),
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
		const [adm, ready] = await Promise.allSettled([desktopApi.getAdminStatus(), desktopApi.getExamReadiness()]);
		if (version !== dataVersion) return;
		adminStatus = adm.status === 'fulfilled' ? adm.value : null;
		readiness = ready.status === 'fulfilled' ? ready.value : null;
		if (adm.status === 'rejected') throw adm.reason;
		if (ready.status === 'rejected') throw ready.reason;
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
			const { host, port, dataDir, soalDir, autoStartServer } = config;
			const saved = await desktopApi.saveConfig({ host, port, dataDir, soalDir, autoStartServer, theme: pref });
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
			toastState.success(`Server Aether CBT aktif pada port ${status.port}.`);
			await Promise.all([refreshNetwork(), refreshClients(), refreshMaintenance()]).catch(reportFailure);
		} catch (err) {
			await refreshStatus().catch(reportFailure);
			toastState.error(getErrorMessage(err, 'Gagal menyalakan server.'));
		} finally {
			busyAction = '';
		}
	}

	async function handleStop(): Promise<void> {
		busyAction = 'stop';
		try {
			status = await desktopApi.stopServer();
			clients = { activeSessions: [], lanDevices: [] };
			toastState.success('Server Aether CBT dihentikan dan port telah dilepas.');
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
			toastState.success(`Server berhasil dimulai ulang pada port ${status.port}.`);
			await Promise.all([refreshNetwork(), refreshClients(), refreshMaintenance()]).catch(reportFailure);
		} catch (err) {
			toastState.error(getErrorMessage(err, 'Gagal memulai ulang server.'));
		} finally {
			busyAction = '';
		}
	}

	async function handleConfigSaved(next: PublicConfig, restartNow: boolean): Promise<void> {
		config = next;
		toastState.success('Pengaturan berhasil disimpan.');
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
		toastState.success('Daftar log dibersihkan.');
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
		mobileMenuOpen = false;
		if (tab === 'logs') {
			unreadErrorLogs = 0;
		}
		if (!isWailsRuntime()) return;
		if (tab === 'dashboard') {
			void refreshReadinessAndStatus().catch(reportFailure);
		} else if (tab === 'network') {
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

		// Refresh real SQLite readiness whenever proctor switches back from Portal Admin browser.
		const onWindowFocus = () => {
			if (isWailsRuntime() && !initialLoading && !startupError) {
				void refreshReadinessAndStatus().catch(reportFailure);
			}
		};
		window.addEventListener('focus', onWindowFocus);

		const timer = setInterval(() => {
			if (isWailsRuntime() && status.state === 'running' && activeTab === 'network') {
				void refreshClients();
			}
		}, 5000);

		return () => {
			offLog();
			offStatus();
			window.removeEventListener('focus', onWindowFocus);
			clearInterval(timer);
		};
	});
</script>

{#if initialLoading || !runtimeConnected || startupError}
	<div class="grid min-h-screen place-items-center p-5">
		<section class="panel w-full max-w-lg p-6">
			<BrandMark />
			{#if initialLoading}
				<p role="status" class="mt-5">Membaca pengaturan dan status server…</p>
			{:else if startupError}
				<p role="alert" class="my-5 text-[var(--status-danger)]">{startupError}</p>
				<button type="button" class="text-link" onclick={loadAll}>Coba lagi</button>
			{:else}
				<h1 class="mt-5 text-xl font-bold">Buka aplikasi Aether CBT Proctor</h1>
				<p class="mt-2 text-[var(--text-secondary)]">Kontrol server hanya tersedia di aplikasi desktop untuk Windows atau Linux.</p>
				<div class="mt-5"><ThemeToggle /></div>
			{/if}
		</section>
	</div>
{:else}
	<div class="flex h-screen w-full overflow-hidden bg-[var(--bg-canvas)] text-[var(--text-primary)]">
		<!-- Mobile top header -->
		<div
			class="fixed inset-x-0 top-0 z-40 flex h-14 items-center justify-between border-b border-[var(--border-default)] bg-[var(--bg-surface)] px-4 md:hidden"
		>
			<BrandMark subtitle="" />
			<div class="flex items-center gap-2">
				<span
					class="h-2.5 w-2.5 rounded-full {status.state === 'running'
						? 'bg-[var(--status-success)]'
						: status.state === 'error'
							? 'bg-[var(--status-danger)]'
							: 'bg-[var(--text-muted)]'}"
				></span>
				<button
					type="button"
					aria-label="Buka menu navigasi"
					onclick={() => (mobileMenuOpen = !mobileMenuOpen)}
					class="ui-transition inline-flex h-9 w-9 items-center justify-center rounded-lg border border-[var(--border-default)] bg-[var(--bg-surface)] text-[var(--text-primary)]"
				>
					<Icon name={mobileMenuOpen ? 'x' : 'menu'} size={18} />
				</button>
			</div>
		</div>

		{#if mobileMenuOpen}
			<button
				type="button"
				aria-label="Tutup menu"
				onclick={() => (mobileMenuOpen = false)}
				class="fixed inset-0 z-40 bg-black/40 md:hidden"
			></button>
		{/if}

		<!-- Sidebar -->
		<aside
			class="ui-transition fixed inset-y-0 left-0 z-50 flex w-56 shrink-0 flex-col justify-between gap-6 overflow-y-auto border-r border-[var(--border-default)] bg-[var(--bg-surface)] p-4 md:static md:visible md:translate-x-0 {mobileMenuOpen
				? 'visible translate-x-0'
				: 'invisible -translate-x-full'}"
		>
			<div class="flex flex-col gap-5">
				<div class="px-1.5 pt-1">
					<BrandMark />
				</div>

				<!-- Live server status strip always visible across tabs -->
				<div class="flex items-center justify-between rounded-xl border border-[var(--border-default)] bg-[var(--bg-subtle)] px-3 py-2 t-sm">
					<span class="inline-flex items-center gap-2 font-medium text-[var(--text-primary)]">
						<span
							class="h-2 w-2 rounded-full {status.state === 'running'
								? 'bg-[var(--status-success)]'
								: status.state === 'error'
									? 'bg-[var(--status-danger)]'
									: 'bg-[var(--text-muted)]'}"
						></span>
						{status.state === 'running' ? `Aktif :${status.port}` : serverLabels[status.state]}
					</span>
					<span class="t-dense tabular text-[var(--text-muted)]">
						{checks.count}/5
					</span>
				</div>

				<nav aria-label="Navigasi utama" class="flex flex-col gap-1">
					{#each navItems as item (item.id)}
						{@const active = activeTab === item.id}
						<button
							type="button"
							aria-current={active ? 'page' : undefined}
							onclick={() => selectTab(item.id)}
							class="ui-transition flex w-full items-center justify-between rounded-lg px-3 py-3 text-left text-[14px] font-medium {active
								? 'bg-[var(--accent)] text-[var(--accent-fg)]'
								: 'text-[var(--text-secondary)] hover:bg-[var(--bg-subtle)] hover:text-[var(--text-primary)]'}"
						>
							<span class="inline-flex items-center gap-3">
								<Icon name={item.icon} size={18} />
								<span>{item.label}</span>
							</span>
							{#if item.id === 'logs' && unreadErrorLogs > 0}
								<span
									class="inline-flex min-w-5 items-center justify-center rounded-full bg-[var(--status-danger)] px-1.5 py-0.5 t-dense tabular font-semibold text-white"
									title="Jumlah error server yang belum dibaca"
								>
									{unreadErrorLogs}
								</span>
							{/if}
						</button>
					{/each}
				</nav>
			</div>

			<div class="flex flex-col gap-3 border-t border-[var(--border-default)] pt-4">
				<ThemeToggle fullWidth iconOnly onSelect={saveTheme} />
				<div class="flex items-center justify-between px-1 t-dense tabular text-[var(--text-muted)]">
					<span>v{status.appVersion || '2.0.0'}</span>
					<span>
						{#if network?.privilege.isElevated}
							Administrator
						{:else if network?.privilege.os === 'windows'}
							Mode standar
						{:else}
							{network ? 'Linux lokal' : 'Akses tidak diketahui'}
						{/if}
					</span>
				</div>
			</div>
		</aside>

		<!-- Main Workspace Content -->
		<main bind:this={workspace} tabindex="-1" class="min-w-0 flex-1 overflow-y-auto pt-14 outline-none md:pt-0">
			<div class="mx-auto max-w-[1180px] p-4 sm:p-6 xl:p-8">
				{#if activeTab === 'dashboard'}
					<DashboardView
						{status}
						{network}
						{adminStatus}
						{readiness}
						{busyAction}
						{checks}
						onStart={handleStart}
						onStop={handleStop}
						onRestart={handleRestart}
						onRefreshAll={refreshReadinessAndStatus}
						onNavigate={selectTab}
					/>
				{:else if activeTab === 'network'}
					<NetworkView
						{network}
						{clients}
						{clientError}
						{status}
						serverPort={status.port || config.port || 3000}
						onRefreshNetwork={refreshNetwork}
						onRefreshClients={refreshClients}
					/>
				{:else if activeTab === 'settings'}
					<SettingsView
						{config}
						{autostart}
						{network}
						serverRunning={['starting', 'running', 'stopping'].includes(status.state)}
						{themeBusy}
						bind:dirty={settingsDirty}
						onConfigSaved={handleConfigSaved}
						onAutostartChanged={(next) => (autostart = next)}
					/>
				{:else if activeTab === 'maintenance'}
					<MaintenanceView
						{doctorChecks}
						{status}
						{adminStatus}
						onRefreshMaintenance={refreshMaintenance}
					/>
				{:else if activeTab === 'logs'}
					<LogsView {logs} onClear={handleClearLogs} />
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

<ToastContainer />
