<script lang="ts">
	import { onMount } from 'svelte';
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
		{ id: 'network', label: 'Jaringan & Klien', icon: 'globe' },
		{ id: 'settings', label: 'Pengaturan', icon: 'settings' },
		{ id: 'maintenance', label: 'Pemeliharaan', icon: 'wrench' },
		{ id: 'logs', label: 'Log Server', icon: 'terminal' }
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

	const readyStepsCount = $derived.by(() => {
		let count = 0;
		const running = status.state === 'running';
		if (running) count++;
		if (adminStatus?.hasAdmin) count++;
		const lanReady =
			(network?.interfaces.length ?? 0) > 0 &&
			Boolean(
				network &&
					((!network.firewall.active && !network.firewall.needsElevation) ||
						network.firewall.ruleExists)
			);
		if (lanReady) count++;
		const missingPkg = readiness?.sessionsMissingPackage ?? 0;
		const missingCls = readiness?.sessionsMissingClasses ?? 0;
		const readyActive = readiness?.readyActiveCount ?? readiness?.activeCount ?? 0;
		const dataReady = Boolean(
			readiness &&
				readiness.databaseExists &&
				readiness.studentCount > 0 &&
				readiness.soalPackageCount > 0 &&
				readiness.examCount > 0 &&
				(readiness.activeCount > 0 || readiness.scheduledCount > 0) &&
				missingPkg === 0 &&
				missingCls === 0
		);
		if (dataReady) count++;
		if (running && lanReady && dataReady && readyActive > 0) count++;
		return count;
	});

	async function loadAll(): Promise<void> {
		runtimeConnected = isWailsRuntime();
		if (!runtimeConnected) {
			initialLoading = false;
			return;
		}
		try {
			const [st, cfg, net, auto, doc, adm, ready, cli, logList] = await Promise.all([
				desktopApi.getServerStatus(),
				desktopApi.getConfig(),
				desktopApi.getNetworkOverview(),
				desktopApi.getAutostartStatus(),
				desktopApi.runDoctor(),
				desktopApi.getAdminStatus(),
				desktopApi.getExamReadiness(),
				desktopApi.getConnectedClients(),
				desktopApi.getLogs()
			]);
			status = st;
			config = cfg;
			if (cfg.theme === 'light' || cfg.theme === 'dark' || cfg.theme === 'system') {
				themeState.set(cfg.theme);
			}
			network = net;
			autostart = auto;
			doctorChecks = doc;
			adminStatus = adm;
			readiness = ready;
			clients = cli;
			logs = logList;
		} catch (err) {
			toastState.error(getErrorMessage(err, 'Gagal memuat data nyata dari layanan desktop.'));
		} finally {
			initialLoading = false;
		}
	}

	async function refreshNetwork(): Promise<void> {
		if (!isWailsRuntime()) return;
		network = await desktopApi.getNetworkOverview();
	}

	async function refreshClients(): Promise<void> {
		if (!isWailsRuntime()) return;
		clients = await desktopApi.getConnectedClients();
	}

	async function refreshMaintenance(): Promise<void> {
		if (!isWailsRuntime()) return;
		const [doc, adm, ready] = await Promise.all([
			desktopApi.runDoctor(),
			desktopApi.getAdminStatus(),
			desktopApi.getExamReadiness()
		]);
		doctorChecks = doc;
		adminStatus = adm;
		readiness = ready;
	}

	async function refreshReadinessAndStatus(): Promise<void> {
		if (!isWailsRuntime()) return;
		const [st, net, adm, ready, cli] = await Promise.all([
			desktopApi.getServerStatus(),
			desktopApi.getNetworkOverview(),
			desktopApi.getAdminStatus(),
			desktopApi.getExamReadiness(),
			desktopApi.getConnectedClients()
		]);
		status = st;
		network = net;
		adminStatus = adm;
		readiness = ready;
		clients = cli;
	}

	async function handleStart(): Promise<void> {
		busyAction = 'start';
		try {
			status = await desktopApi.startServer();
			toastState.success(`Server Aether CBT aktif pada port ${status.port}.`);
			await Promise.all([refreshNetwork(), refreshClients(), refreshMaintenance()]);
		} catch (err) {
			status = await desktopApi.getServerStatus();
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
			await Promise.all([refreshNetwork(), refreshClients(), refreshMaintenance()]);
		} catch (err) {
			toastState.error(getErrorMessage(err, 'Gagal memulai ulang server.'));
		} finally {
			busyAction = '';
		}
	}

	async function handleConfigSaved(next: PublicConfig, restartNow: boolean): Promise<void> {
		config = next;
		toastState.success('Pengaturan berhasil disimpan.');
		await refreshReadinessAndStatus();
		if (restartNow) {
			await handleRestart();
		}
	}

	async function handleClearLogs(): Promise<void> {
		await desktopApi.clearLogs();
		logs = [];
		unreadErrorLogs = 0;
		toastState.success('Daftar log dibersihkan.');
	}

	function selectTab(tab: NavTab): void {
		activeTab = tab;
		mobileMenuOpen = false;
		if (tab === 'logs') {
			unreadErrorLogs = 0;
		}
		if (!isWailsRuntime()) return;
		if (tab === 'dashboard') {
			void refreshReadinessAndStatus();
		} else if (tab === 'network') {
			void Promise.all([refreshNetwork(), refreshClients()]);
		} else if (tab === 'maintenance') {
			void refreshMaintenance();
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
			status = nextStatus;
		});

		// Refresh real SQLite readiness whenever proctor switches back from Portal Admin browser.
		const onWindowFocus = () => {
			if (isWailsRuntime()) {
				void refreshReadinessAndStatus();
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

{#if !initialLoading && !runtimeConnected}
	<!-- Honest runtime guard: never show fake mockup data when opened outside Wails desktop -->
	<div class="flex min-h-screen items-center justify-center bg-[var(--bg-canvas)] p-6 text-[var(--text-primary)]">
		<div class="w-full max-w-lg rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface)] p-7 shadow-[var(--shadow-card)]">
			<BrandMark />
			<h1 class="mt-5 font-display text-[22px] font-bold tracking-[-0.02em] text-[var(--text-primary)]">
				Buka melalui aplikasi desktop Aether CBT Proctor
			</h1>
			<p class="mt-2 t-body text-[var(--text-secondary)]">
				Halaman ini tidak menggunakan data simulasi atau mockup. Seluruh kontrol server, database SQLite, jaringan LAN, dan firewall hanya aktif ketika dijalankan di dalam aplikasi desktop native.
			</p>
			<div class="mt-5 flex flex-col gap-3 rounded-xl border border-[var(--border-default)] bg-[var(--bg-subtle)] p-4 t-sm text-[var(--text-primary)]">
				<div>
					<div class="font-semibold">Linux</div>
					<div class="mt-0.5 tabular text-[var(--text-secondary)]">./desktop/build/bin/aether-cbt-proctor</div>
				</div>
				<div>
					<div class="font-semibold">Windows 10/11</div>
					<div class="mt-0.5 tabular text-[var(--text-secondary)]">aether-cbt-proctor.exe (atau Aether CBT Proctor-amd64-installer.exe)</div>
				</div>
				<div>
					<div class="font-semibold">Mode pengembangan live (terhubung ke backend Go nyata)</div>
					<div class="mt-0.5 tabular text-[var(--text-secondary)]">cd desktop && wails dev -tags webkit2_41</div>
				</div>
			</div>
			<div class="mt-5 flex items-center justify-between">
				<span class="t-sm text-[var(--text-muted)]">Tema tampilan</span>
				<ThemeToggle />
			</div>
		</div>
	</div>
{:else}
	<div class="flex min-h-screen w-full bg-[var(--bg-canvas)] text-[var(--text-primary)]">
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
			class="ui-transition fixed inset-y-0 left-0 z-50 flex w-64 shrink-0 flex-col justify-between overflow-hidden border-r border-[var(--border-default)] bg-[var(--bg-surface)] p-4 md:static md:visible md:translate-x-0 {mobileMenuOpen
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
						{status.state === 'running' ? `Aktif :${status.port}` : 'Server berhenti'}
					</span>
					<span class="t-dense tabular text-[var(--text-muted)]">
						{readyStepsCount}/5 siap
					</span>
				</div>

				<nav aria-label="Navigasi utama" class="flex flex-col gap-1">
					{#each navItems as item (item.id)}
						{@const active = activeTab === item.id}
						<button
							type="button"
							onclick={() => selectTab(item.id)}
							class="ui-transition flex w-full items-center justify-between rounded-xl px-3 py-2.5 text-left t-body font-medium {active
								? 'bg-[var(--accent-soft)] text-[var(--accent)]'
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
				<ThemeToggle
					fullWidth
					onSelect={(pref) => {
						config = { ...config, theme: pref };
						if (isWailsRuntime()) {
							void desktopApi.saveConfig({
								host: config.host,
								port: config.port,
								dataDir: config.dataDir,
								soalDir: config.soalDir,
								autoStartServer: config.autoStartServer,
								theme: pref
							});
						}
					}}
				/>

				<div class="flex items-center justify-between px-1 t-dense tabular text-[var(--text-muted)]">
					<span>v{status.appVersion || '2.0.0'}</span>
					<span>
						{#if network?.privilege.isElevated}
							Administrator
						{:else if network?.privilege.os === 'windows'}
							Mode standar
						{:else}
							Linux lokal
						{/if}
					</span>
				</div>
			</div>
		</aside>

		<!-- Main Workspace Content -->
		<main class="min-w-0 flex-1 overflow-y-auto pt-14 md:pt-0">
			<div class="mx-auto max-w-5xl p-5 sm:p-7">
				{#if activeTab === 'dashboard'}
					<DashboardView
						{status}
						{network}
						{adminStatus}
						{readiness}
						{busyAction}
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
						serverPort={status.port || config.port || 3000}
						onRefreshNetwork={refreshNetwork}
						onRefreshClients={refreshClients}
					/>
				{:else if activeTab === 'settings'}
					<SettingsView
						{config}
						{autostart}
						{network}
						serverRunning={status.state === 'running'}
						onConfigSaved={handleConfigSaved}
						onAutostartChanged={(next) => (autostart = next)}
					/>
				{:else if activeTab === 'maintenance'}
					<MaintenanceView
						{doctorChecks}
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

<ToastContainer />
