<script lang="ts">
	import Button from '../lib/components/Button.svelte';
	import ConfirmDialog from '../lib/components/ConfirmDialog.svelte';
	import Icon from '../lib/components/Icon.svelte';
	import Input from '../lib/components/Input.svelte';
	import SegmentedControl, { type SegmentOption } from '../lib/components/SegmentedControl.svelte';
	import Select, { type SelectOption } from '../lib/components/Select.svelte';
	import { desktopApi } from '../lib/bridge';
	import { toastState } from '../lib/stores/toast.svelte';
	import type {
		ActionResult,
		ConnectedClientsSnapshot,
		NetworkOverview,
		RouterTestResult
	} from '../lib/types';
	import { copyToClipboard, formatRelativeSeconds, getErrorMessage } from '../lib/utils/format';

	interface Props {
		network: NetworkOverview | null;
		clients: ConnectedClientsSnapshot;
		serverPort: number;
		onRefreshNetwork: () => Promise<void>;
		onRefreshClients: () => Promise<void>;
	}

	let { network, clients, serverPort, onRefreshNetwork, onRefreshClients }: Props = $props();

	let refreshing = $state(false);
	let testingGateway = $state('');
	let routerResults = $state<Record<string, RouterTestResult>>({});

	let firewallBusy = $state(false);
	let lastActionNote = $state<ActionResult | null>(null);

	// Static IP form state
	let selectedIface = $state('');
	let staticIp = $state('');
	let staticPrefix = $state('24');
	let staticGateway = $state('');
	let staticDnsPrimary = $state('');
	let staticDnsSecondary = $state('');
	let staticBusy = $state(false);
	let confirmMode = $state<'none' | 'static' | 'dhcp' | 'close-port'>('none');
	let updatedLanUrl = $state('');
	let copiedNewUrl = $state(false);

	// Connected clients tab
	let clientTab = $state<'sessions' | 'devices'>('sessions');
	const clientTabs: ReadonlyArray<SegmentOption<'sessions' | 'devices'>> = [
		{ value: 'sessions', label: 'Peserta ujian aktif', icon: 'users' },
		{ value: 'devices', label: 'Perangkat LAN terhubung', icon: 'laptop' }
	];

	const prefixOptions: ReadonlyArray<SelectOption<string>> = [
		{ value: '24', label: '/24 (255.255.255.0 - Umum di sekolah)' },
		{ value: '23', label: '/23 (255.255.254.0 - Hingga 510 host)' },
		{ value: '22', label: '/22 (255.255.252.0 - Hingga 1022 host)' },
		{ value: '16', label: '/16 (255.255.0.0 - Jaringan besar)' },
		{ value: '25', label: '/25 (255.255.255.128 - Hingga 126 host)' }
	];

	const ifaceOptions = $derived<SelectOption<string>[]>(
		(network?.interfaces ?? []).map((it) => ({
			value: it.name,
			label: `${it.name} (${it.ipv4})`
		}))
	);

	function prefillFromInterface(name: string): void {
		const found = (network?.interfaces ?? []).find((it) => it.name === name);
		if (!found) return;
		staticIp = found.ipv4;
		staticPrefix = String(found.prefixLen || 24);
		staticGateway = found.gateway || '';
		staticDnsPrimary = found.dnsServers[0] ?? found.gateway ?? '';
		staticDnsSecondary = found.dnsServers[1] ?? '';
	}

	$effect(() => {
		const list = network?.interfaces ?? [];
		if (list.length > 0 && !selectedIface) {
			const first = list[0];
			if (first) {
				selectedIface = first.name;
				prefillFromInterface(first.name);
			}
		}
	});

	async function handleRefreshAll(): Promise<void> {
		refreshing = true;
		try {
			await Promise.all([onRefreshNetwork(), onRefreshClients()]);
		} finally {
			refreshing = false;
		}
	}

	async function handleTestRouter(gatewayIp: string): Promise<void> {
		if (!gatewayIp) return;
		testingGateway = gatewayIp;
		try {
			const res = await desktopApi.testRouter(gatewayIp);
			routerResults = { ...routerResults, [gatewayIp]: res };
			if (res.reachable) {
				toastState.success(res.message);
			} else {
				toastState.warning(res.message);
			}
		} catch (err) {
			toastState.error(getErrorMessage(err, 'Gagal menguji router.'));
		} finally {
			testingGateway = '';
		}
	}

	async function handleFirewallAction(open: boolean): Promise<void> {
		firewallBusy = true;
		lastActionNote = null;
		try {
			const res = open
				? await desktopApi.openFirewallPort(serverPort)
				: await desktopApi.closeFirewallPort(serverPort);
			lastActionNote = res;
			if (res.success) {
				toastState.success(res.message);
				await onRefreshNetwork();
			} else {
				toastState.warning(res.message);
			}
		} catch (err) {
			toastState.error(getErrorMessage(err, 'Gagal mengubah pengaturan firewall.'));
		} finally {
			firewallBusy = false;
		}
	}

	async function handleRelaunchAdmin(): Promise<void> {
		try {
			const res = await desktopApi.relaunchAsAdmin();
			if (res.success) {
				toastState.success(res.message);
			} else {
				toastState.warning(res.message);
			}
		} catch (err) {
			toastState.error(getErrorMessage(err, 'Gagal menjalankan ulang sebagai Administrator.'));
		}
	}

	async function executeConfirmedStaticAction(): Promise<void> {
		const mode = confirmMode;
		if (mode === 'none') return;
		staticBusy = true;
		lastActionNote = null;
		try {
			const res =
				mode === 'static'
					? await desktopApi.applyStaticIP({
							interfaceName: selectedIface,
							ipv4: staticIp.trim(),
							prefixLen: Number.parseInt(staticPrefix, 10) || 24,
							gateway: staticGateway.trim(),
							dnsPrimary: staticDnsPrimary.trim(),
							dnsSecondary: staticDnsSecondary.trim()
						})
					: await desktopApi.revertToDHCP(selectedIface);

			lastActionNote = res;
			if (res.success) {
				toastState.success(res.message);
				await onRefreshNetwork();
				const updatedIface = (network?.interfaces ?? []).find((it) => it.name === selectedIface);
				const nextIp = mode === 'static' ? staticIp.trim() : updatedIface?.ipv4 ?? '';
				if (nextIp) {
					updatedLanUrl = `http://${nextIp}:${serverPort}`;
				}
			} else {
				toastState.warning(res.message);
			}
		} catch (err) {
			toastState.error(getErrorMessage(err, 'Gagal menerapkan konfigurasi IP.'));
		} finally {
			staticBusy = false;
			confirmMode = 'none';
		}
	}

	async function executeConfirmedClosePort(): Promise<void> {
		confirmMode = 'none';
		await handleFirewallAction(false);
	}

	async function copyUpdatedLanUrl(): Promise<void> {
		if (!updatedLanUrl) return;
		const ok = await copyToClipboard(updatedLanUrl);
		if (ok) {
			copiedNewUrl = true;
			toastState.success('Alamat LAN baru berhasil disalin.');
			setTimeout(() => {
				copiedNewUrl = false;
			}, 1800);
		}
	}

	async function copyCommand(cmd: string): Promise<void> {
		if (!cmd) return;
		const ok = await copyToClipboard(cmd);
		if (ok) {
			toastState.success('Perintah manual berhasil disalin.');
		}
	}
</script>

<div class="flex flex-col gap-6">
	<header class="flex flex-wrap items-end justify-between gap-4">
		<div>
			<h2 class="t-section text-[var(--text-primary)]">Jaringan, firewall, dan perangkat</h2>
			<p class="mt-1 t-body text-[var(--text-secondary)]">
				Periksa antarmuka LAN/Wi-Fi, uji koneksi router, buka port firewall, atur IP statis aman, dan pantau klien terhubung.
			</p>
		</div>
		<Button variant="secondary" size="sm" loading={refreshing} onclick={handleRefreshAll}>
			<Icon name="refresh" size={15} />
			<span>Muat ulang</span>
		</Button>
	</header>

	<!-- Active Network Interfaces & Router Diagnostics -->
	<section class="rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface)] shadow-[var(--shadow-card)]">
		<div class="border-b border-[var(--border-default)] px-6 py-4">
			<h3 class="font-display text-[17px] font-bold text-[var(--text-primary)]">
				Antarmuka jaringan dan router aktif
			</h3>
		</div>

		{#if !network || network.interfaces.length === 0}
			<div class="px-6 py-8 text-center t-body text-[var(--text-muted)]">
				Tidak ada antarmuka Ethernet atau Wi-Fi aktif yang terdeteksi. Hubungkan komputer ke router atau switch lab terlebih dahulu.
			</div>
		{:else}
			<div class="divide-y divide-[var(--border-default)]">
				{#each network.interfaces as iface (iface.name + iface.ipv4)}
					{@const testRes = iface.gateway ? routerResults[iface.gateway] : undefined}
					<div class="flex flex-col gap-4 px-6 py-4 sm:flex-row sm:items-center sm:justify-between">
						<div class="flex items-start gap-3.5">
							<div
								class="flex h-10 w-10 shrink-0 items-center justify-center rounded-xl bg-[var(--accent-soft)] text-[var(--accent)]"
							>
								<Icon name={iface.kind === 'wifi' ? 'wifi' : 'ethernet'} size={19} />
							</div>
							<div class="min-w-0">
								<div class="flex flex-wrap items-center gap-2">
									<span class="t-body font-semibold text-[var(--text-primary)]">{iface.name}</span>
									{#if iface.isDefaultRoute}
										<span class="t-sm font-medium text-[var(--accent)]">Utama</span>
									{/if}
									{#if iface.dhcp === 'static' || iface.dhcp === 'dhcp'}
										<span class="t-sm text-[var(--text-muted)]">
											({iface.dhcp === 'static' ? 'IP Statis' : 'DHCP Otomatis'})
										</span>
									{/if}
								</div>
								<div class="mt-1 flex flex-wrap gap-x-5 gap-y-1 t-sm tabular text-[var(--text-secondary)]">
									<span>IP LAN: <strong class="text-[var(--text-primary)]">{iface.ipv4}</strong></span>
									<span>Subnet: {iface.subnetMask} (/{iface.prefixLen})</span>
									<span>Router: <strong class="text-[var(--text-primary)]">{iface.gateway || '-'}</strong></span>
									{#if iface.dnsServers.length > 0}
										<span>DNS: {iface.dnsServers.join(', ')}</span>
									{/if}
								</div>
								{#if testRes}
									<p
										class="mt-1.5 t-sm tabular {testRes.reachable
											? 'text-[var(--status-success)]'
											: 'text-[var(--status-danger)]'}"
									>
										{testRes.message}
									</p>
								{/if}
							</div>
						</div>

						{#if iface.gateway}
							<Button
								variant="secondary"
								size="sm"
								loading={testingGateway === iface.gateway}
								onclick={() => handleTestRouter(iface.gateway)}
							>
								<Icon name="activity" size={15} />
								<span>Uji router</span>
							</Button>
						{/if}
					</div>
				{/each}
			</div>
		{/if}
	</section>

	<!-- Firewall & Static IP Grid -->
	<div class="grid grid-cols-1 gap-6 lg:grid-cols-12">
		<!-- Firewall & OS Privileges -->
		<section
			class="flex flex-col justify-between gap-5 rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface)] p-6 shadow-[var(--shadow-card)] lg:col-span-5"
		>
			<div class="flex flex-col gap-4">
				<div class="flex items-start justify-between gap-3">
					<div>
						<h3 class="font-display text-[17px] font-bold text-[var(--text-primary)]">
							Firewall dan hak akses OS
						</h3>
						<p class="mt-1 t-sm text-[var(--text-secondary)]">
							Buka port TCP {serverPort} agar perangkat peserta dapat mengakses server dari jaringan lokal.
						</p>
					</div>
					<Icon
						name={network?.firewall.ruleExists ? 'shield-check' : 'shield-alert'}
						size={22}
						class={network?.firewall.ruleExists
							? 'shrink-0 text-[var(--status-success)]'
							: 'shrink-0 text-[var(--status-warning)]'}
					/>
				</div>

				{#if network}
					<div class="divide-y divide-[var(--border-default)] border-y border-[var(--border-default)]">
						<div class="py-3">
							<div class="t-sm text-[var(--text-muted)]">Hak akses aplikasi</div>
							<div class="mt-0.5 t-sm font-medium text-[var(--text-primary)]">
								{network.privilege.isElevated ? 'Administrator / Elevated' : 'Pengguna standar'}
							</div>
							<p class="mt-0.5 t-sm text-[var(--text-secondary)]">{network.privilege.detail}</p>
						</div>
						<div class="py-3">
							<div class="t-sm text-[var(--text-muted)]">Status firewall ({network.firewall.backend})</div>
							<p class="mt-0.5 t-sm text-[var(--text-primary)]">{network.firewall.detail}</p>
						</div>
					</div>
				{/if}

				<div class="flex flex-wrap gap-2.5">
					<Button
						variant="primary"
						size="sm"
						loading={firewallBusy}
						onclick={() => handleFirewallAction(true)}
					>
						<Icon name="unlock" size={15} />
						<span>Buka port {serverPort}</span>
					</Button>
					<Button
						variant="secondary"
						size="sm"
						loading={firewallBusy}
						onclick={() => (confirmMode = 'close-port')}
					>
						<Icon name="lock" size={15} />
						<span>Tutup port</span>
					</Button>
					{#if network?.privilege.os === 'windows' && !network.privilege.isElevated}
						<Button variant="warning" size="sm" onclick={handleRelaunchAdmin}>
							<Icon name="shield" size={15} />
							<span>Jalankan sebagai Admin (UAC)</span>
						</Button>
					{/if}
				</div>

				{#if network?.firewall.openCommand}
					<div class="rounded-xl border border-[var(--border-default)] bg-[var(--bg-subtle)] p-3">
						<div class="flex items-center justify-between gap-2">
							<span class="t-sm font-medium text-[var(--text-secondary)]">Perintah manual siap salin</span>
							<button
								type="button"
								onclick={() => copyCommand(network.firewall.openCommand)}
								class="ui-transition inline-flex items-center gap-1 t-sm font-medium text-[var(--accent)] hover:underline"
							>
								<Icon name="copy" size={13} />
								<span>Salin</span>
							</button>
						</div>
						<p class="mt-1.5 t-dense tabular break-all text-[var(--text-primary)]">
							{network.firewall.openCommand}
						</p>
					</div>
				{/if}
			</div>
		</section>

		<!-- Safe Static IP Configurator -->
		<section
			class="rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface)] p-6 shadow-[var(--shadow-card)] lg:col-span-7"
		>
			<h3 class="font-display text-[17px] font-bold text-[var(--text-primary)]">
				Pengaturan IP statis aman
			</h3>
			<p class="mt-1 t-sm text-[var(--text-secondary)]">
				Menetapkan alamat IP tetap mencegah alamat server berubah saat router dihidupkan ulang.
			</p>

			<div class="mt-4 grid grid-cols-1 gap-4 sm:grid-cols-2">
				<Select
					label="Adapter jaringan"
					options={ifaceOptions}
					bind:value={selectedIface}
					placeholder="Pilih adapter aktif"
					onchange={(val) => prefillFromInterface(val)}
					class="sm:col-span-2"
				/>

				<Input
					label="Alamat IPv4 statis"
					bind:value={staticIp}
					placeholder="192.168.10.20"
					required
				/>

				<Select
					label="Prefix / Subnet mask"
					options={prefixOptions}
					bind:value={staticPrefix}
				/>

				<Input
					label="Gateway (IP Router)"
					bind:value={staticGateway}
					placeholder="192.168.10.1"
					required
				/>

				<Input
					label="DNS utama (opsional)"
					bind:value={staticDnsPrimary}
					placeholder="192.168.10.1"
				/>

				<Input
					label="DNS sekunder (opsional)"
					bind:value={staticDnsSecondary}
					placeholder="8.8.8.8"
					class="sm:col-span-2"
				/>
			</div>

			{#if updatedLanUrl}
				<div class="mt-4 flex flex-wrap items-center justify-between gap-3 rounded-xl border border-[var(--status-success)]/40 bg-[var(--status-success-soft)] px-4 py-3">
					<div class="min-w-0">
						<div class="t-sm font-semibold text-[var(--status-success)]">Alamat LAN terbaru siap dibagikan</div>
						<div class="mt-0.5 t-body tabular truncate font-semibold text-[var(--text-primary)]">{updatedLanUrl}</div>
					</div>
					<Button variant="secondary" size="sm" onclick={copyUpdatedLanUrl}>
						<Icon name={copiedNewUrl ? 'check' : 'copy'} size={14} />
						<span>{copiedNewUrl ? 'Tersalin' : 'Salin alamat'}</span>
					</Button>
				</div>
			{/if}

			{#if lastActionNote?.manualCommand}
				<div class="mt-4 rounded-xl border border-[var(--border-default)] bg-[var(--bg-subtle)] p-3">
					<div class="flex items-center justify-between gap-2">
						<span class="t-sm font-medium text-[var(--text-secondary)]">Perintah cadangan</span>
						<button
							type="button"
							onclick={() => copyCommand(lastActionNote?.manualCommand ?? '')}
							class="ui-transition inline-flex items-center gap-1 t-sm font-medium text-[var(--accent)] hover:underline"
						>
							<Icon name="copy" size={13} />
							<span>Salin</span>
						</button>
					</div>
					<p class="mt-1 t-dense tabular break-all text-[var(--text-primary)]">
						{lastActionNote.manualCommand}
					</p>
				</div>
			{/if}

			<div class="mt-5 flex flex-wrap items-center justify-between gap-3 border-t border-[var(--border-default)] pt-4">
				<Button
					variant="secondary"
					size="sm"
					disabled={!selectedIface || staticBusy}
					onclick={() => (confirmMode = 'dhcp')}
				>
					<Icon name="refresh" size={15} />
					<span>Kembalikan ke DHCP</span>
				</Button>
				<Button
					variant="primary"
					size="sm"
					disabled={!selectedIface || !staticIp || !staticGateway || staticBusy}
					onclick={() => (confirmMode = 'static')}
				>
					<Icon name="check" size={15} />
					<span>Terapkan IP statis</span>
				</Button>
			</div>
		</section>
	</div>

	<!-- Connected Clients & Active Exam Sessions -->
	<section class="rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface)] shadow-[var(--shadow-card)]">
		<div class="flex flex-wrap items-center justify-between gap-4 border-b border-[var(--border-default)] px-6 py-4">
			<div>
				<h3 class="font-display text-[17px] font-bold text-[var(--text-primary)]">
					Klien dan perangkat terhubung
				</h3>
				<p class="mt-0.5 t-sm tabular text-[var(--text-muted)]">
					{clients.activeSessions.length} sesi ujian aktif · {clients.lanDevices.length} perangkat LAN terdeteksi dalam 10 menit terakhir
				</p>
			</div>
			<SegmentedControl
				options={clientTabs}
				value={clientTab}
				onchange={(next) => (clientTab = next)}
				ariaLabel="Tampilan daftar klien"
				compact
			/>
		</div>

		{#if clientTab === 'sessions'}
			{#if clients.activeSessions.length === 0}
				<div class="px-6 py-8 text-center t-body text-[var(--text-muted)]">
					Belum ada peserta yang sedang mengerjakan ujian saat ini.
				</div>
			{:else}
				<div class="overflow-x-auto">
					<table class="w-full border-collapse text-left">
						<thead>
							<tr class="border-b border-[var(--border-default)] t-sm text-[var(--text-muted)]">
								<th class="px-6 py-3 font-medium">Peserta</th>
								<th class="px-4 py-3 font-medium">Ruang & kelas</th>
								<th class="px-4 py-3 font-medium">Mata pelajaran</th>
								<th class="px-4 py-3 font-medium">Progres</th>
								<th class="px-6 py-3 font-medium">Status</th>
							</tr>
						</thead>
						<tbody class="divide-y divide-[var(--border-default)]">
							{#each clients.activeSessions as sess (sess.participantId + sess.noId)}
								<tr class="t-sm">
									<td class="px-6 py-3.5">
										<div class="font-medium text-[var(--text-primary)]">{sess.fullName}</div>
										<div class="t-dense tabular text-[var(--text-muted)]">{sess.noId}</div>
									</td>
									<td class="px-4 py-3.5 text-[var(--text-secondary)]">
										<div>{sess.roomName}</div>
										<div class="t-dense text-[var(--text-muted)]">{sess.className}</div>
									</td>
									<td class="px-4 py-3.5 text-[var(--text-secondary)]">
										<div>{sess.subjectName}</div>
										<div class="t-dense text-[var(--text-muted)]">{sess.sessionName}</div>
									</td>
									<td class="px-4 py-3.5 tabular text-[var(--text-primary)]">
										{sess.answeredCount}/{sess.totalQuestions}
									</td>
									<td class="px-6 py-3.5">
										{#if sess.locked}
											<span class="font-medium text-[var(--status-danger)]">Terkunci ({sess.tabSwitchCount}x)</span>
										{:else if sess.tabSwitchCount > 0}
											<span class="font-medium text-[var(--status-warning)]">Pindah tab ({sess.tabSwitchCount}x)</span>
										{:else}
											<span class="font-medium text-[var(--status-success)]">Aktif normal</span>
										{/if}
									</td>
								</tr>
							{/each}
						</tbody>
					</table>
				</div>
			{/if}
		{:else if clients.lanDevices.length === 0}
			<div class="px-6 py-8 text-center t-body text-[var(--text-muted)]">
				Belum ada perangkat LAN yang menghubungi server dalam 10 menit terakhir.
			</div>
		{:else}
			<div class="overflow-x-auto">
				<table class="w-full border-collapse text-left">
					<thead>
						<tr class="border-b border-[var(--border-default)] t-sm text-[var(--text-muted)]">
							<th class="px-6 py-3 font-medium">Alamat IP perangkat</th>
							<th class="px-4 py-3 font-medium">Browser / klien</th>
							<th class="px-4 py-3 font-medium">Portal diakses</th>
							<th class="px-4 py-3 font-medium">Permintaan</th>
							<th class="px-6 py-3 font-medium">Aktivitas terakhir</th>
						</tr>
					</thead>
					<tbody class="divide-y divide-[var(--border-default)]">
						{#each clients.lanDevices as dev (dev.ip)}
							<tr class="t-sm">
								<td class="px-6 py-3.5 tabular font-medium text-[var(--text-primary)]">{dev.ip}</td>
								<td class="px-4 py-3.5 text-[var(--text-secondary)]">{dev.clientLabel}</td>
								<td class="px-4 py-3.5 text-[var(--text-secondary)]">{dev.lastPath}</td>
								<td class="px-4 py-3.5 tabular text-[var(--text-secondary)]">{dev.requestCount}</td>
								<td class="px-6 py-3.5 tabular text-[var(--text-muted)]">
									{formatRelativeSeconds(dev.lastSeenUnix)}
								</td>
							</tr>
						{/each}
					</tbody>
				</table>
			</div>
		{/if}
	</section>
</div>

<ConfirmDialog
	open={confirmMode === 'static'}
	title="Terapkan IP statis?"
	message={`Adapter "${selectedIface}" akan diatur ke ${staticIp}/${staticPrefix} dengan gateway ${staticGateway}. Koneksi jaringan komputer ini dapat terputus beberapa detik selama perubahan berlangsung.`}
	confirmLabel="Ya, terapkan IP statis"
	loading={staticBusy}
	onconfirm={executeConfirmedStaticAction}
	oncancel={() => (confirmMode = 'none')}
/>

<ConfirmDialog
	open={confirmMode === 'dhcp'}
	title="Kembalikan adapter ke DHCP?"
	message={`Adapter "${selectedIface}" akan dikembalikan untuk menerima alamat IP dan DNS secara otomatis dari router (DHCP).`}
	confirmLabel="Ya, kembalikan ke DHCP"
	loading={staticBusy}
	onconfirm={executeConfirmedStaticAction}
	oncancel={() => (confirmMode = 'none')}
/>

<ConfirmDialog
	open={confirmMode === 'close-port'}
	title={`Tutup port firewall ${serverPort}?`}
	message={`Menutup port TCP ${serverPort} akan memutus akses seluruh komputer peserta dan pengawas di ruang ujian dari jaringan LAN.`}
	confirmLabel={`Ya, tutup port ${serverPort}`}
	danger
	loading={firewallBusy}
	onconfirm={executeConfirmedClosePort}
	oncancel={() => (confirmMode = 'none')}
/>
