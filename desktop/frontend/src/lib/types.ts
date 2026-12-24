export type ServerState = 'stopped' | 'starting' | 'running' | 'stopping' | 'error';

export type ThemePreference = 'light' | 'dark' | 'system';
export type ResolvedTheme = 'light' | 'dark';

export type LogLevel = 'info' | 'warn' | 'error';
export type PortalRole = 'admin' | 'teacher' | 'student';
export type NavTab = 'dashboard' | 'clients' | 'network' | 'settings' | 'maintenance' | 'logs';

export interface ServerStatus {
	state: ServerState;
	host: string;
	port: number;
	listenAddr: string;
	startedAt: string;
	uptimeSeconds: number;
	databasePath: string;
	databaseOk: boolean;
	databaseBytes: number;
	activeStudents: number;
	lanDevices: number;
	lastError: string;
	appVersion: string;
}

export interface PublicConfig {
	host: string;
	port: number;
	dataDir: string;
	soalDir: string;
	autoStartServer: boolean;
	theme: ThemePreference;
	/** Second place for automatic backups, empty when unused. */
	backupCopyDir: string;
	configPath: string;
}

export interface SaveConfigInput {
	host: string;
	port: number;
	dataDir: string;
	soalDir: string;
	theme: ThemePreference;
}

export interface PortCheckResult {
	port: number;
	available: boolean;
	usedBySelf: boolean;
	suggestedPort: number;
	message: string;
}

export interface NetworkInterface {
	name: string;
	kind: 'ethernet' | 'wifi' | 'other' | string;
	ipv4: string;
	subnetMask: string;
	prefixLen: number;
	gateway: string;
	dnsServers: string[];
	mac: string;
	dhcp: 'dhcp' | 'static' | 'unknown' | string;
	isDefaultRoute: boolean;
}

export interface RouterTestResult {
	gatewayIp: string;
	reachable: boolean;
	latencyMs: number;
	method: string;
	message: string;
}

export interface PrivilegeStatus {
	os: string;
	isElevated: boolean;
}

export interface FirewallStatus {
	backend: string;
	available: boolean;
	active: boolean;
	port: number;
	ruleExists: boolean;
	/** Nothing on this computer keeps other devices out. */
	open: boolean;
	blocked: boolean;
	ruleName: string;
	openCommand: string;
	closeCommand: string;
	detail: string;
}

export interface NetworkOverview {
	interfaces: NetworkInterface[];
	privilege: PrivilegeStatus;
	firewall: FirewallStatus;
	primaryUrl: string;
}

export interface ActionResult {
	success: boolean;
	needsElevation: boolean;
	message: string;
	manualCommand: string;
}

export interface StaticIPConfig {
	interfaceName: string;
	ipv4: string;
	prefixLen: number;
	gateway: string;
	dnsPrimary: string;
	dnsSecondary: string;
}

export interface DoctorCheck {
	name: string;
	ok: boolean;
	severity: 'ok' | 'warn' | 'error' | string;
	detail: string;
}

export interface AdminStatus {
	databaseExists: boolean;
	hasAdmin: boolean;
	adminCount: number;
	usernames: string[];
}

export interface SafetyStatus {
	diskFreeBytes: number;
	diskLow: boolean;
	/** RFC 3339, empty when no automatic backup exists yet. */
	lastAutoBackup: string;
	autoBackupDir: string;
	autoBackupFailed: boolean;
	/** Empty when no second folder is chosen. */
	backupCopyState: '' | 'ok' | 'waiting' | 'missing' | 'failed';
	/** A phone or another computer opened the exam since the server or network last changed. */
	otherDeviceSeen: boolean;
	power: { hasBattery: boolean; onBattery: boolean; percent: number };
	canSleep: boolean;
	/** RFC 3339, this computer's clock. */
	now: string;
	clockBehind: boolean;
	logFile: string;
}

export interface AdminAccountInput {
	username: string;
	password: string;
	fullName: string;
	/** Empty: a new account becomes an admin, an existing one keeps its role. */
	role: string;
	tenantId: number;
	force: boolean;
}

export interface AdminAccountResult {
	username: string;
	role: string;
	updated: boolean;
}

export interface ArchiveBackupResult {
	archivePath: string;
	sizeBytes: number;
	databaseBytes: number;
	soalFileCount: number;
	createdAt: string;
}

export interface ArchiveRestoreResult {
	restoredFrom: string;
	targetDb: string;
	targetSoalDir: string;
	safetyBackup: string;
	soalFileCount: number;
}

export interface ActiveParticipant {
	participantId: number;
	noId: string;
	fullName: string;
	className: string;
	roomName: string;
	subjectName: string;
	sessionName: string;
	answeredCount: number;
	totalQuestions: number;
	tabSwitchCount: number;
	locked: boolean;
	loginTime: string;
	lastActivity: string;
	connected: boolean;
	/** 0 when not seen since the server started. */
	lastSeenUnix: number;
}

export interface LANDevice {
	ip: string;
	clientLabel: string;
	lastPath: string;
	lastSeen: string;
	lastSeenUnix: number;
	requestCount: number;
}

export interface ConnectedClientsSnapshot {
	activeSessions: ActiveParticipant[];
	lanDevices: LANDevice[];
}

export interface LogEntry {
	id: number;
	timestamp: string;
	level: LogLevel | string;
	source: string;
	message: string;
}
