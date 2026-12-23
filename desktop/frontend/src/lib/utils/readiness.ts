import type { AdminStatus, NetworkOverview, ServerStatus } from '../types';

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

/** What this computer needs before students can open the exam. */
export function serverChecks(status: ServerStatus, network: NetworkOverview | null, admin: AdminStatus | null) {
	const rule = network?.firewall;
	return {
		server: status.state === 'running' && status.databaseOk,
		account: !!admin?.hasAdmin,
		lan: lanAdapters(status, network).length > 0 && !!rule?.available && rule.port === status.port && rule.ruleExists
	};
}
