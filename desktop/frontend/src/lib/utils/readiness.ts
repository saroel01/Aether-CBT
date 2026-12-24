import type { AdminStatus, NavTab, NetworkInterface, NetworkOverview, SafetyStatus, ServerStatus } from '../types';

export const serverLabels = {
	running: 'Server menyala', starting: 'Menyalakan server…',
	stopping: 'Menghentikan server…', stopped: 'Server mati', error: 'Server bermasalah'
};

/** How people know the connection, instead of the system's own device name. */
export function connectionName(iface: { name: string; kind: string }): string {
	return iface.kind === 'wifi' ? 'Wi-Fi' : iface.kind === 'ethernet' ? 'Kabel LAN' : iface.name;
}

/** Only this computer can open the exam, because the proctor chose so. */
export function isLocalOnly(status: ServerStatus): boolean {
	return status.host === 'localhost' || status.host.startsWith('127.');
}

// Restrict sharing to the actual listener, never an unrelated Wi-Fi adapter.
export function lanAdapters(status: ServerStatus, network: NetworkOverview | null): NetworkInterface[] {
	if (status.state !== 'running') return [];
	return (network?.interfaces ?? []).filter((iface, i, all) =>
		iface.ipv4 && !iface.ipv4.startsWith('127.') &&
		(!status.host || status.host === '0.0.0.0' || status.host === iface.ipv4) &&
		all.findIndex(other => other.ipv4 === iface.ipv4) === i
	);
}

/**
 * Compares the address that was handed out with the addresses of this computer now. Null means
 * that it still works, so a short break that ends with the same address leaves no warning behind.
 */
export function addressChange(shared: string, status: ServerStatus, network: NetworkOverview | null) {
	if (!shared || !network || status.state !== 'running' || isLocalOnly(status)) return null;
	const adapters = lanAdapters(status, network);
	if (adapters.some(iface => iface.ipv4 === shared)) return null;
	return { from: shared, to: adapters[0]?.ipv4 ?? '' };
}

/** "Kamis, 24 Des 13.40", in this computer's own time. */
export function formatClock(value: string): string {
	return new Intl.DateTimeFormat('id-ID', { weekday: 'long', day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' }).format(new Date(value));
}

export interface ReadinessStep {
	id: string;
	ok: boolean;
	label: string;
	/** Where to put it right, when that is possible in this app. */
	go?: NavTab;
}

/** What this computer needs before and during an exam. */
export function readinessSteps(
	status: ServerStatus, network: NetworkOverview | null, admin: AdminStatus | null,
	safety: SafetyStatus | null, address: string
): ReadinessStep[] {
	const running = status.state === 'running';
	const steps: ReadinessStep[] = [
		running && status.databaseOk ? { id: 'server', ok: true, label: 'Server menyala' }
			: running ? { id: 'server', ok: false, label: 'Data ujian tidak dapat dibaca', go: 'maintenance' }
			: { id: 'server', ok: false, label: 'Server belum menyala' },
		admin?.hasAdmin ? { id: 'account', ok: true, label: 'Akun admin tersedia' }
			: { id: 'account', ok: false, label: admin ? 'Belum ada akun admin' : 'Akun admin belum dapat dibaca', go: 'maintenance' },
		otherDevices(status, network, safety)
	];

	const current = lanAdapters(status, network).find(iface => iface.ipv4 === address);
	if (current?.dhcp === 'static') steps.push({ id: 'address', ok: true, label: 'Alamat ujian tetap' });
	if (current?.dhcp === 'dhcp') steps.push({ id: 'address', ok: false, label: 'Alamat ujian bisa berubah sendiri', go: 'network' });

	if (safety?.power.hasBattery) {
		steps.push(safety.power.onBattery
			? { id: 'power', ok: false, label: `Laptop memakai baterai, tersisa ${safety.power.percent}%` }
			: { id: 'power', ok: true, label: 'Pengisi daya terpasang' });
	}
	if (running && safety?.canSleep) {
		steps.push({ id: 'sleep', ok: false, label: 'Komputer masih bisa tidur sendiri. Matikan mode tidurnya.' });
	}
	if (safety) {
		steps.push(safety.clockBehind
			? { id: 'clock', ok: false, label: `Jam komputer mundur: ${formatClock(safety.now)}. Betulkan jamnya.` }
			: { id: 'clock', ok: true, label: `Jam komputer ${formatClock(safety.now)}` });
	}
	return steps;
}

/** A device that got in proves more than any setting, so that comes first. */
function otherDevices(status: ServerStatus, network: NetworkOverview | null, safety: SafetyStatus | null): ReadinessStep {
	const id = 'devices';
	if (status.state === 'running' && isLocalOnly(status)) {
		return { id, ok: false, label: 'Hanya komputer ini yang bisa membuka ujian', go: 'settings' };
	}
	if (status.state === 'running' && !lanAdapters(status, network).length) {
		return { id, ok: false, label: 'Komputer belum terhubung ke jaringan', go: 'network' };
	}
	if (status.state === 'running' && safety?.otherDeviceSeen) return { id, ok: true, label: 'Perangkat lain sudah bisa masuk' };
	if (network?.firewall.blocked) return { id, ok: false, label: 'Perangkat lain diblokir komputer ini', go: 'network' };
	if (network?.firewall.open) return { id, ok: true, label: 'Perangkat lain diizinkan masuk' };
	return { id, ok: false, label: 'Izin perangkat lain belum pasti', go: 'network' };
}
