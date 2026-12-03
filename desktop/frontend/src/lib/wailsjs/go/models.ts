export namespace loghub {
	
	export class Entry {
	    id: number;
	    timestamp: string;
	    level: string;
	    source: string;
	    message: string;
	
	    static createFrom(source: any = {}) {
	        return new Entry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.timestamp = source["timestamp"];
	        this.level = source["level"];
	        this.source = source["source"];
	        this.message = source["message"];
	    }
	}

}

export namespace main {
	
	export class NetworkOverview {
	    interfaces: sysops.NetworkInterface[];
	    privilege: sysops.PrivilegeStatus;
	    firewall: sysops.FirewallStatus;
	    primaryUrl: string;
	
	    static createFrom(source: any = {}) {
	        return new NetworkOverview(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.interfaces = this.convertValues(source["interfaces"], sysops.NetworkInterface);
	        this.privilege = this.convertValues(source["privilege"], sysops.PrivilegeStatus);
	        this.firewall = this.convertValues(source["firewall"], sysops.FirewallStatus);
	        this.primaryUrl = source["primaryUrl"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class PortCheckResult {
	    port: number;
	    available: boolean;
	    usedBySelf: boolean;
	    suggestedPort: number;
	    message: string;
	
	    static createFrom(source: any = {}) {
	        return new PortCheckResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.port = source["port"];
	        this.available = source["available"];
	        this.usedBySelf = source["usedBySelf"];
	        this.suggestedPort = source["suggestedPort"];
	        this.message = source["message"];
	    }
	}
	export class SaveConfigInput {
	    host: string;
	    port: number;
	    dataDir: string;
	    soalDir: string;
	    autoStartServer: boolean;
	    theme: string;
	
	    static createFrom(source: any = {}) {
	        return new SaveConfigInput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.host = source["host"];
	        this.port = source["port"];
	        this.dataDir = source["dataDir"];
	        this.soalDir = source["soalDir"];
	        this.autoStartServer = source["autoStartServer"];
	        this.theme = source["theme"];
	    }
	}

}

export namespace ops {
	
	export class ActiveSessionToken {
	    sessionId: number;
	    sessionName: string;
	    examName: string;
	    subjectName: string;
	    token: string;
	    status: string;
	    startTime: string;
	    endTime: string;
	    hasPackage: boolean;
	    classCount: number;
	
	    static createFrom(source: any = {}) {
	        return new ActiveSessionToken(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.sessionName = source["sessionName"];
	        this.examName = source["examName"];
	        this.subjectName = source["subjectName"];
	        this.token = source["token"];
	        this.status = source["status"];
	        this.startTime = source["startTime"];
	        this.endTime = source["endTime"];
	        this.hasPackage = source["hasPackage"];
	        this.classCount = source["classCount"];
	    }
	}
	export class AdminAccountInput {
	    username: string;
	    password: string;
	    fullName: string;
	    role: string;
	    tenantId: number;
	    force: boolean;
	
	    static createFrom(source: any = {}) {
	        return new AdminAccountInput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.username = source["username"];
	        this.password = source["password"];
	        this.fullName = source["fullName"];
	        this.role = source["role"];
	        this.tenantId = source["tenantId"];
	        this.force = source["force"];
	    }
	}
	export class AdminAccountResult {
	    username: string;
	    role: string;
	    updated: boolean;
	
	    static createFrom(source: any = {}) {
	        return new AdminAccountResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.username = source["username"];
	        this.role = source["role"];
	        this.updated = source["updated"];
	    }
	}
	export class AdminStatus {
	    databaseExists: boolean;
	    hasAdmin: boolean;
	    adminCount: number;
	    usernames: string[];
	
	    static createFrom(source: any = {}) {
	        return new AdminStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.databaseExists = source["databaseExists"];
	        this.hasAdmin = source["hasAdmin"];
	        this.adminCount = source["adminCount"];
	        this.usernames = source["usernames"];
	    }
	}
	export class ArchiveBackupResult {
	    archivePath: string;
	    sizeBytes: number;
	    databaseBytes: number;
	    soalFileCount: number;
	    createdAt: string;
	
	    static createFrom(source: any = {}) {
	        return new ArchiveBackupResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.archivePath = source["archivePath"];
	        this.sizeBytes = source["sizeBytes"];
	        this.databaseBytes = source["databaseBytes"];
	        this.soalFileCount = source["soalFileCount"];
	        this.createdAt = source["createdAt"];
	    }
	}
	export class ArchiveRestoreResult {
	    restoredFrom: string;
	    targetDb: string;
	    targetSoalDir: string;
	    safetyBackup: string;
	    soalFileCount: number;
	
	    static createFrom(source: any = {}) {
	        return new ArchiveRestoreResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.restoredFrom = source["restoredFrom"];
	        this.targetDb = source["targetDb"];
	        this.targetSoalDir = source["targetSoalDir"];
	        this.safetyBackup = source["safetyBackup"];
	        this.soalFileCount = source["soalFileCount"];
	    }
	}
	export class DoctorCheck {
	    name: string;
	    ok: boolean;
	    severity: string;
	    detail: string;
	
	    static createFrom(source: any = {}) {
	        return new DoctorCheck(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.ok = source["ok"];
	        this.severity = source["severity"];
	        this.detail = source["detail"];
	    }
	}
	export class ExamReadiness {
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
	    sessionsMissingPackage: number;
	    sessionsMissingClasses: number;
	    readyActiveCount: number;
	    blockingReasons: string[];
	    sessions: ActiveSessionToken[];
	
	    static createFrom(source: any = {}) {
	        return new ExamReadiness(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.databaseExists = source["databaseExists"];
	        this.adminCount = source["adminCount"];
	        this.studentCount = source["studentCount"];
	        this.classCount = source["classCount"];
	        this.roomCount = source["roomCount"];
	        this.subjectCount = source["subjectCount"];
	        this.soalPackageCount = source["soalPackageCount"];
	        this.examCount = source["examCount"];
	        this.scheduledCount = source["scheduledCount"];
	        this.activeCount = source["activeCount"];
	        this.sessionsMissingPackage = source["sessionsMissingPackage"];
	        this.sessionsMissingClasses = source["sessionsMissingClasses"];
	        this.readyActiveCount = source["readyActiveCount"];
	        this.blockingReasons = source["blockingReasons"];
	        this.sessions = this.convertValues(source["sessions"], ActiveSessionToken);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace server {
	
	export class ActiveParticipant {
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
	
	    static createFrom(source: any = {}) {
	        return new ActiveParticipant(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.participantId = source["participantId"];
	        this.noId = source["noId"];
	        this.fullName = source["fullName"];
	        this.className = source["className"];
	        this.roomName = source["roomName"];
	        this.subjectName = source["subjectName"];
	        this.sessionName = source["sessionName"];
	        this.answeredCount = source["answeredCount"];
	        this.totalQuestions = source["totalQuestions"];
	        this.tabSwitchCount = source["tabSwitchCount"];
	        this.locked = source["locked"];
	        this.loginTime = source["loginTime"];
	        this.lastActivity = source["lastActivity"];
	    }
	}
	export class LANDevice {
	    ip: string;
	    clientLabel: string;
	    lastPath: string;
	    lastSeen: string;
	    lastSeenUnix: number;
	    requestCount: number;
	
	    static createFrom(source: any = {}) {
	        return new LANDevice(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ip = source["ip"];
	        this.clientLabel = source["clientLabel"];
	        this.lastPath = source["lastPath"];
	        this.lastSeen = source["lastSeen"];
	        this.lastSeenUnix = source["lastSeenUnix"];
	        this.requestCount = source["requestCount"];
	    }
	}
	export class ConnectedClientsSnapshot {
	    activeSessions: ActiveParticipant[];
	    lanDevices: LANDevice[];
	
	    static createFrom(source: any = {}) {
	        return new ConnectedClientsSnapshot(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.activeSessions = this.convertValues(source["activeSessions"], ActiveParticipant);
	        this.lanDevices = this.convertValues(source["lanDevices"], LANDevice);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class StatusSnapshot {
	    state: string;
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
	
	    static createFrom(source: any = {}) {
	        return new StatusSnapshot(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.state = source["state"];
	        this.host = source["host"];
	        this.port = source["port"];
	        this.listenAddr = source["listenAddr"];
	        this.startedAt = source["startedAt"];
	        this.uptimeSeconds = source["uptimeSeconds"];
	        this.databasePath = source["databasePath"];
	        this.databaseOk = source["databaseOk"];
	        this.databaseBytes = source["databaseBytes"];
	        this.activeStudents = source["activeStudents"];
	        this.lanDevices = source["lanDevices"];
	        this.lastError = source["lastError"];
	        this.appVersion = source["appVersion"];
	    }
	}

}

export namespace settings {
	
	export class PublicConfig {
	    host: string;
	    port: number;
	    dataDir: string;
	    soalDir: string;
	    autoStartServer: boolean;
	    theme: string;
	    configPath: string;
	
	    static createFrom(source: any = {}) {
	        return new PublicConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.host = source["host"];
	        this.port = source["port"];
	        this.dataDir = source["dataDir"];
	        this.soalDir = source["soalDir"];
	        this.autoStartServer = source["autoStartServer"];
	        this.theme = source["theme"];
	        this.configPath = source["configPath"];
	    }
	}

}

export namespace sysops {
	
	export class ActionResult {
	    success: boolean;
	    needsElevation: boolean;
	    message: string;
	    manualCommand: string;
	
	    static createFrom(source: any = {}) {
	        return new ActionResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.success = source["success"];
	        this.needsElevation = source["needsElevation"];
	        this.message = source["message"];
	        this.manualCommand = source["manualCommand"];
	    }
	}
	export class AutostartStatus {
	    enabled: boolean;
	    location: string;
	    detail: string;
	
	    static createFrom(source: any = {}) {
	        return new AutostartStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.enabled = source["enabled"];
	        this.location = source["location"];
	        this.detail = source["detail"];
	    }
	}
	export class FirewallStatus {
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
	
	    static createFrom(source: any = {}) {
	        return new FirewallStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.backend = source["backend"];
	        this.available = source["available"];
	        this.active = source["active"];
	        this.port = source["port"];
	        this.ruleExists = source["ruleExists"];
	        this.ruleName = source["ruleName"];
	        this.needsElevation = source["needsElevation"];
	        this.openCommand = source["openCommand"];
	        this.closeCommand = source["closeCommand"];
	        this.detail = source["detail"];
	    }
	}
	export class NetworkInterface {
	    name: string;
	    kind: string;
	    ipv4: string;
	    subnetMask: string;
	    prefixLen: number;
	    gateway: string;
	    dnsServers: string[];
	    mac: string;
	    dhcp: string;
	    isDefaultRoute: boolean;
	
	    static createFrom(source: any = {}) {
	        return new NetworkInterface(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.kind = source["kind"];
	        this.ipv4 = source["ipv4"];
	        this.subnetMask = source["subnetMask"];
	        this.prefixLen = source["prefixLen"];
	        this.gateway = source["gateway"];
	        this.dnsServers = source["dnsServers"];
	        this.mac = source["mac"];
	        this.dhcp = source["dhcp"];
	        this.isDefaultRoute = source["isDefaultRoute"];
	    }
	}
	export class PrivilegeStatus {
	    os: string;
	    isElevated: boolean;
	    canElevateGui: boolean;
	    detail: string;
	
	    static createFrom(source: any = {}) {
	        return new PrivilegeStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.os = source["os"];
	        this.isElevated = source["isElevated"];
	        this.canElevateGui = source["canElevateGui"];
	        this.detail = source["detail"];
	    }
	}
	export class RouterTestResult {
	    gatewayIp: string;
	    reachable: boolean;
	    latencyMs: number;
	    method: string;
	    message: string;
	
	    static createFrom(source: any = {}) {
	        return new RouterTestResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.gatewayIp = source["gatewayIp"];
	        this.reachable = source["reachable"];
	        this.latencyMs = source["latencyMs"];
	        this.method = source["method"];
	        this.message = source["message"];
	    }
	}
	export class StaticIPConfig {
	    interfaceName: string;
	    ipv4: string;
	    prefixLen: number;
	    gateway: string;
	    dnsPrimary: string;
	    dnsSecondary: string;
	
	    static createFrom(source: any = {}) {
	        return new StaticIPConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.interfaceName = source["interfaceName"];
	        this.ipv4 = source["ipv4"];
	        this.prefixLen = source["prefixLen"];
	        this.gateway = source["gateway"];
	        this.dnsPrimary = source["dnsPrimary"];
	        this.dnsSecondary = source["dnsSecondary"];
	    }
	}

}

