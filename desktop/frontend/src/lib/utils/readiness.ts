import type { AdminStatus, ExamReadiness, NetworkOverview, ServerStatus } from '../types';

export const serverLabels = {
	running: 'Server menyala', starting: 'Menyalakan server…',
	stopping: 'Menghentikan server…', stopped: 'Server mati', error: 'Server bermasalah'
};

/** How people know the connection, instead of the system's own device name. */
export function connectionName(iface: { name: string; kind: string }): string {
	return iface.kind === 'wifi' ? 'Wi-Fi' : iface.kind === 'ethernet' ? 'Kabel LAN' : iface.name;
}

// Restrict sharing to the actual listener, never an unrelated Wi-Fi adapter.
export function lanAdapters(status: ServerStatus, network: NetworkOverview | null) {
	if (status.state !== 'running') return [];
	return (network?.interfaces ?? []).filter((iface, i, all) =>
		iface.ipv4 && !iface.ipv4.startsWith('127.') &&
		(!status.host || status.host === '0.0.0.0' || status.host === iface.ipv4) &&
		all.findIndex(other => other.ipv4 === iface.ipv4) === i
	);
}

export function examChecks(status: ServerStatus, network: NetworkOverview | null,
	admin: AdminStatus | null, exam: ExamReadiness | null) {
	const server = status.state === 'running' && status.databaseOk;
	const account = !!admin?.hasAdmin;
	const rule = network?.firewall;
	const lan = lanAdapters(status, network).length > 0 && !!rule?.available &&
		rule.port === status.port && rule.ruleExists;
	const data = !!exam?.databaseExists && exam.studentCount > 0 && exam.roomCount > 0 &&
		exam.classCount > 0 && exam.soalPackageCount > 0 && exam.examCount > 0 &&
		exam.activeCount + exam.scheduledCount > 0 && !exam.sessionsMissingPackage &&
		!exam.sessionsMissingClasses && !exam.blockingReasons?.length;
	const active = (exam?.readyActiveCount ?? 0) > 0;
	return { server, account, lan, data, active,
		count: [server, account, lan, data, active].filter(Boolean).length };
}
