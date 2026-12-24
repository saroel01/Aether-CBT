import type {
	ActionResult,
	AdminAccountInput,
	AdminAccountResult,
	AdminStatus,
	ArchiveBackupResult,
	ArchiveRestoreResult,
	ConnectedClientsSnapshot,
	DoctorCheck,
	LogEntry,
	NetworkOverview,
	PortCheckResult,
	PortalRole,
	PublicConfig,
	RouterTestResult,
	SaveConfigInput,
	SafetyStatus,
	ServerStatus,
	StaticIPConfig
} from './types';

interface WailsAppBindings {
	GetServerStatus(): Promise<ServerStatus>;
	StartServer(): Promise<ServerStatus>;
	StopServer(): Promise<ServerStatus>;
	RestartServer(): Promise<ServerStatus>;
	OpenPortal(role: string): Promise<void>;
	GetConfig(): Promise<PublicConfig>;
	SaveConfig(input: SaveConfigInput): Promise<PublicConfig>;
	CheckPort(host: string, port: number): Promise<PortCheckResult>;
	PickDirectory(title: string, defaultDir: string): Promise<string>;
	GetNetworkOverview(): Promise<NetworkOverview>;
	TestRouter(gatewayIp: string): Promise<RouterTestResult>;
	GenerateQRDataURL(rawUrl: string): Promise<string>;
	GetConnectedClients(): Promise<ConnectedClientsSnapshot>;
	OpenFirewallPort(port: number): Promise<ActionResult>;
	CloseFirewallPort(port: number): Promise<ActionResult>;
	ApplyStaticIP(cfg: StaticIPConfig): Promise<ActionResult>;
	RevertToDHCP(ifaceName: string): Promise<ActionResult>;
	GetStartsItself(): Promise<boolean>;
	SetStartsItself(on: boolean): Promise<boolean>;
	SetBackupCopyDir(dir: string): Promise<PublicConfig>;
	RunDoctor(): Promise<DoctorCheck[]>;
	GetAdminStatus(): Promise<AdminStatus>;
	GetSafetyStatus(): Promise<SafetyStatus>;
	ConfirmQuit(): Promise<void>;
	SaveAdminAccount(input: AdminAccountInput): Promise<AdminAccountResult>;
	BackupArchiveDialog(): Promise<ArchiveBackupResult | null>;
	RestoreArchiveDialog(): Promise<ArchiveRestoreResult | null>;
	GetLogs(): Promise<LogEntry[]>;
	ClearLogs(): Promise<void>;
}

interface WailsRuntime {
	EventsOnMultiple?: (
		eventName: string,
		callback: (...data: unknown[]) => void,
		maxCallbacks: number
	) => () => void;
	EventsOn?: (eventName: string, callback: (...data: unknown[]) => void) => () => void;
}

interface WailsWindow extends Window {
	go?: {
		main?: {
			App?: WailsAppBindings;
		};
	};
	runtime?: WailsRuntime;
}

const RUNTIME_UNAVAILABLE_ERR =
	'Layanan desktop Wails tidak terhubung. Jalankan aplikasi melalui file eksekusi Aether CBT Proctor, bukan membuka HTML statis secara langsung di browser.';

function getApp(): WailsAppBindings | null {
	if (typeof window === 'undefined') return null;
	const w = window as WailsWindow;
	return w.go?.main?.App ?? null;
}

function requireApp(): WailsAppBindings {
	const app = getApp();
	if (!app) {
		throw new Error(RUNTIME_UNAVAILABLE_ERR);
	}
	return app;
}

function getRuntime(): WailsRuntime | null {
	if (typeof window === 'undefined') return null;
	const w = window as WailsWindow;
	return w.runtime ?? null;
}

export function isWailsRuntime(): boolean {
	return getApp() !== null;
}

function subscribeEvent(eventName: string, callback: (...data: unknown[]) => void): () => void {
	const rt = getRuntime();
	if (!rt) return () => {};
	if (typeof rt.EventsOnMultiple === 'function') {
		return rt.EventsOnMultiple(eventName, callback, -1);
	}
	if (typeof rt.EventsOn === 'function') {
		return rt.EventsOn(eventName, callback);
	}
	return () => {};
}

export const desktopApi = {
	async getServerStatus(): Promise<ServerStatus> {
		return requireApp().GetServerStatus();
	},

	async startServer(): Promise<ServerStatus> {
		return requireApp().StartServer();
	},

	async stopServer(): Promise<ServerStatus> {
		return requireApp().StopServer();
	},

	async restartServer(): Promise<ServerStatus> {
		return requireApp().RestartServer();
	},

	async openPortal(role: PortalRole): Promise<void> {
		return requireApp().OpenPortal(role);
	},

	async getConfig(): Promise<PublicConfig> {
		return requireApp().GetConfig();
	},

	async saveConfig(input: SaveConfigInput): Promise<PublicConfig> {
		return requireApp().SaveConfig(input);
	},

	async checkPort(host: string, port: number): Promise<PortCheckResult> {
		return requireApp().CheckPort(host, port);
	},

	async pickDirectory(title: string, defaultDir: string): Promise<string> {
		return requireApp().PickDirectory(title, defaultDir);
	},

	async getNetworkOverview(): Promise<NetworkOverview> {
		return requireApp().GetNetworkOverview();
	},

	async testRouter(gatewayIp: string): Promise<RouterTestResult> {
		return requireApp().TestRouter(gatewayIp);
	},

	async generateQRDataURL(rawUrl: string): Promise<string> {
		return requireApp().GenerateQRDataURL(rawUrl);
	},

	async getConnectedClients(): Promise<ConnectedClientsSnapshot> {
		return requireApp().GetConnectedClients();
	},

	async openFirewallPort(port: number): Promise<ActionResult> {
		return requireApp().OpenFirewallPort(port);
	},

	async closeFirewallPort(port: number): Promise<ActionResult> {
		return requireApp().CloseFirewallPort(port);
	},

	async applyStaticIP(cfg: StaticIPConfig): Promise<ActionResult> {
		return requireApp().ApplyStaticIP(cfg);
	},

	async revertToDHCP(ifaceName: string): Promise<ActionResult> {
		return requireApp().RevertToDHCP(ifaceName);
	},

	async getStartsItself(): Promise<boolean> {
		return requireApp().GetStartsItself();
	},

	async setStartsItself(on: boolean): Promise<boolean> {
		return requireApp().SetStartsItself(on);
	},

	/** An empty dir stops copying backups. */
	async setBackupCopyDir(dir: string): Promise<PublicConfig> {
		return requireApp().SetBackupCopyDir(dir);
	},

	async runDoctor(): Promise<DoctorCheck[]> {
		return requireApp().RunDoctor();
	},

	async getAdminStatus(): Promise<AdminStatus> {
		return requireApp().GetAdminStatus();
	},

	async getSafetyStatus(): Promise<SafetyStatus> {
		return requireApp().GetSafetyStatus();
	},

	async confirmQuit(): Promise<void> {
		return requireApp().ConfirmQuit();
	},

	onCloseRequested(callback: () => void): () => void {
		return subscribeEvent('app:close-requested', callback);
	},

	onNetworkChanged(callback: () => void): () => void {
		return subscribeEvent('network:changed', callback);
	},

	async saveAdminAccount(input: AdminAccountInput): Promise<AdminAccountResult> {
		return requireApp().SaveAdminAccount(input);
	},

	async backupArchiveDialog(): Promise<ArchiveBackupResult | null> {
		return requireApp().BackupArchiveDialog();
	},

	async restoreArchiveDialog(): Promise<ArchiveRestoreResult | null> {
		return requireApp().RestoreArchiveDialog();
	},

	async getLogs(): Promise<LogEntry[]> {
		return requireApp().GetLogs();
	},

	async clearLogs(): Promise<void> {
		return requireApp().ClearLogs();
	},

	onServerLog(handler: (entry: LogEntry) => void): () => void {
		return subscribeEvent('server:log', (payload: unknown) => {
			if (payload && typeof payload === 'object' && 'message' in payload) {
				handler(payload as LogEntry);
			}
		});
	},

	onServerStatus(handler: (status: ServerStatus) => void): () => void {
		return subscribeEvent('server:status', (payload: unknown) => {
			if (payload && typeof payload === 'object' && 'state' in payload) {
				handler(payload as ServerStatus);
			}
		});
	}
};
