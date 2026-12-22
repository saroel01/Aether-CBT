export type ServerState = 'stopped' | 'starting' | 'running' | 'stopping' | 'error';

export type ThemePreference = 'light' | 'dark' | 'system';
export type ResolvedTheme = 'light' | 'dark';

export type LogLevel = 'info' | 'warn' | 'error' | 'http';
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
	configPath: string;
}

export interface SaveConfigInput {
	host: string;
	port: number;
	dataDir: string;
	soalDir: string;
	autoStartServer: boolean;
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
	canElevateGui: boolean;
	detail: string;
}

export interface FirewallStatus {
	backend: string;
	available: boolean;
	active: boolean;
	port: number;
	ruleExists: boolean;
	ruleName: string;
	needsElevation: boolean;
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

export interface AutostartStatus {
	enabled: boolean;
	location: string;
	detail: string;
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

export interface ActiveSessionToken {
	sessionId: number;
	sessionName: string;
	examName: string;
	subjectName: string;
	token: string;
	status: string;
	startTime: string;
	endTime: string;
	hasPackage?: boolean;
	classCount?: number;
}

export interface ExamReadiness {
	databaseExists: boolean;
	adminCount: number;
	studentCount: number;
	classCount: number;
	roomCount: number;
	subjectCount: number;
	soalPackageCount: number;
	examCount: number;
	scheduledCount: number;
	activeCount: number;
	sessionsMissingPackage?: number;
	sessionsMissingClasses?: number;
	readyActiveCount?: number;
	blockingReasons?: string[];
	sessions: ActiveSessionToken[];
}

export interface AdminAccountInput {
	username: string;
	password: string;
	fullName: string;
	role: 'admin' | 'superadmin';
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
