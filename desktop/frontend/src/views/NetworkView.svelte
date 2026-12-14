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
		ServerStatus,
		ConnectedClientsSnapshot,
		NetworkOverview,
		RouterTestResult
	} from '../lib/types';
	import { copyToClipboard, formatRelativeSeconds, getErrorMessage } from '../lib/utils/format';

	interface Props {
		network: NetworkOverview | null;
		clients: ConnectedClientsSnapshot;
		serverPort: number;
		clientError: boolean;
		status: ServerStatus;
		onRefreshNetwork: () => Promise<void>;
		onRefreshClients: () => Promise<void>;
	}

	let { network, clients, clientError, serverPort, status, onRefreshNetwork, onRefreshClients }: Props = $props();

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
	let confirmMode = $state<'none' | 'static' | 'dhcp' | 'close-port' | 'open-port' | 'relaunch'>('none');
	let updatedIp = $state('');
	const updatedLanUrl = $derived(updatedIp && status.state === 'running' &&
		(!status.host || status.host === '0.0.0.0' || status.host === updatedIp) &&
		network?.interfaces.some(it => it.ipv4 === updatedIp && it.name === selectedIface)
		? `http://${updatedIp}:${serverPort}` : '');
	const currentIface = $derived(network?.interfaces.find(it => it.name === selectedIface));
	let copiedNewUrl = $state(false);

	// Connected clients tab
	let clientTab = $state<'sessions' | 'devices'>('sessions');
	let section = $state<'monitor' | 'manage'>('monitor');
	let query = $state('');
	let pageIndex = $state(0);
	const filter = $derived(query.trim().toLowerCase());
	const sessions = $derived(clients.activeSessions.filter(row => [
		row.noId, row.fullName, row.className, row.roomName, row.sessionName, row.subjectName,
		row.locked ? 'terkunci' : row.tabSwitchCount ? 'pindah tab' : 'aktif'
	].join(' ').toLowerCase().includes(filter)));
	const devices = $derived(clients.lanDevices.filter(row =>
		[row.ip, row.clientLabel, row.lastPath].join(' ').toLowerCase().includes(filter)));
	const rowCount = $derived(clientTab === 'sessions' ? sessions.length : devices.length);
	const pageCount = $derived(Math.ceil(rowCount / 10));
	const page = $derived(Math.max(0, Math.min(pageCount - 1, pageIndex)));
	const clientTabs: ReadonlyArray<SegmentOption<'sessions' | 'devices'>> = [
		{ value: 'sessions', label: 'Peserta aktif', icon: 'users' },
		{ value: 'devices', label: 'Perangkat LAN', icon: 'laptop' }
	];

	const prefixOptions: ReadonlyArray<SelectOption<string>> = Array.from({length:23}, (_, i) => {
		const bits = i + 8;
		const mask = [0,8,16,24].map(start => 256 - 2 ** (8 - Math.min(8,Math.max(0, bits - start))));
		return {value:String(bits), label:`/${bits} · ${mask.join('.')}`};
	});

	const ifaceOptions = $derived<SelectOption<string>[]>(
		(network?.interfaces ?? []).filter((it,i,all) => all.findIndex(other => it.name === other.name) === i).map((it) => ({
			value: it.name,
			label: `${it.name} (${it.ipv4})`
		}))
	);

	function prefillFromInterface(name: string): void {
		const found = (network?.interfaces ?? []).find((it) => it.name === name);
		if (!found) return;
		updatedIp = '';
		staticIp = found.ipv4;
		staticPrefix = String(found.prefixLen || 24);
		staticGateway = found.gateway || '';
		staticDnsPrimary = found.dnsServers?.[0] ?? found.gateway ?? '';
		staticDnsSecondary = found.dnsServers?.[1] ?? '';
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
		} catch (err) {
			toastState.error(getErrorMessage(err, 'Jaringan tidak dapat diperbarui.'));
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
		if ((mode !== 'static' && mode !== 'dhcp') || !currentIface) { confirmMode = 'none'; return; }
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
				updatedIp = nextIp;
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

<div class="flex flex-col gap-4">
	<header class="flex flex-wrap items-end justify-between gap-4">
		<div>
			<h2 class="t-section text-[var(--text-primary)]">Jaringan & peserta</h2>
			<p class="mt-1 t-body text-[var(--text-secondary)]">
				{status.state === 'running' ? 'Port ' + serverPort + ' · ' + status.activeStudents + ' peserta aktif' : 'Server belum aktif'}
			</p>
		</div>
		<Button variant="secondary" size="sm" loading={refreshing} onclick={handleRefreshAll}>
			<Icon name="refresh" size={15} />
			<span>Muat ulang</span>
		</Button>
	</header>

	<SegmentedControl ariaLabel="Bagian jaringan"
		options={[{value:'monitor',label:'Pemantauan'},{value:'manage',label:'Koneksi & firewall'}] as const}
		value={section} onchange={(next) => (section = next)} />
	{#if section === 'manage'}
	<!-- Active Network Interfaces & Router Diagnostics -->
	<section class="rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface)] shadow-[var(--shadow-card)]">
		<div class="border-b border-[var(--border-default)] px-6 py-4">
			<h3 class="font-display text-[17px] font-bold text-[var(--text-primary)]">
				Koneksi jaringan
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
									{#if iface.dnsServers?.length > 0}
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
	<div class="grid grid-cols-1 gap-4 lg:grid-cols-12">
		<!-- Firewall & OS Privileges -->
		<section
			class="flex flex-col justify-between gap-5 rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface)] p-6 shadow-[var(--shadow-card)] lg:col-span-5"
		>
			<div class="flex flex-col gap-4">
				<div class="flex items-start justify-between gap-3">
					<div>
						<h3 class="font-display text-[17px] font-bold text-[var(--text-primary)]">
							Firewall
						</h3>
						<p class="mt-1 t-sm text-[var(--text-secondary)]">
							Periksa izin koneksi masuk pada port TCP {serverPort}.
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
						disabled={!network || staticBusy} onclick={() => (confirmMode = 'open-port')}
					>
						<Icon name="unlock" size={15} />
						<span>Buka port {serverPort}</span>
					</Button>
					<Button
						variant="secondary"
						size="sm"
						loading={firewallBusy}
						disabled={!network || staticBusy} onclick={() => (confirmMode = 'close-port')}
					>
						<Icon name="lock" size={15} />
						<span>Tutup port</span>
					</Button>
					{#if network?.privilege.os === 'windows' && !network.privilege.isElevated}
						<Button variant="warning" size="sm" onclick={() => (confirmMode = 'relaunch')}>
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
				Alamat IP
			</h3>
			<p class="mt-1 t-sm text-[var(--text-secondary)]">
				Menetapkan alamat IP tetap mencegah alamat server berubah saat router dihidupkan ulang.
			</p>

			<div class="mt-4 grid grid-cols-1 gap-4 sm:grid-cols-2">
				<Select
					label="Adaptor jaringan"
					options={ifaceOptions}
					bind:value={selectedIface}
					placeholder="Pilih adaptor aktif"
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
						<div class="t-sm font-semibold text-[var(--status-success)]">Alamat LAN baru</div>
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
					disabled={firewallBusy || !currentIface || staticBusy}
					onclick={() => (confirmMode = 'dhcp')}
				>
					<Icon name="refresh" size={15} />
					<span>Kembalikan ke DHCP</span>
				</Button>
				<Button
					variant="primary"
					size="sm"
					disabled={firewallBusy || !currentIface || !staticIp || !staticGateway || staticBusy}
					onclick={() => (confirmMode = 'static')}
				>
					<Icon name="check" size={15} />
					<span>Terapkan IP statis</span>
				</Button>
			</div>
		</section>
	</div>

	{:else}
	<!-- Connected Clients & Active Exam Sessions -->
	<section class="rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface)] shadow-[var(--shadow-card)]">
		<div class="flex flex-wrap items-center justify-between gap-4 border-b border-[var(--border-default)] px-6 py-4">
			<div>
				<h3 class="font-display text-[17px] font-bold text-[var(--text-primary)]">
					Pemantauan
				</h3>
				<p class="mt-0.5 t-sm tabular text-[var(--text-muted)]">
					{clientError ? 'Tidak dapat membaca daftar terbaru.' : clients.activeSessions.length + ' peserta · ' + clients.lanDevices.length + ' perangkat dalam 10 menit terakhir'}
				</p>
			</div>
			<SegmentedControl
				options={clientTabs}
				value={clientTab}
				onchange={(next) => { clientTab = next; query = ''; pageIndex = 0; }}
				ariaLabel="Tampilan daftar klien"
				compact
			/>
		</div>

		<div class="flex flex-wrap items-center justify-between gap-2 px-5 py-3">
			<Input aria-label="Cari peserta atau perangkat" class="w-full sm:w-64" bind:value={query}
				oninput={() => (pageIndex = 0)}
				placeholder={clientTab === 'sessions' ? 'Nama, ruang, kelas, status…' : 'Alamat IP atau peramban…'} />
			{#if pageCount > 1 && !clientError}
				<div class="flex items-center gap-2">
					<Button size="sm" variant="secondary" disabled={page === 0} onclick={() => (pageIndex = page - 1)}>Sebelumnya</Button>
					<span class="muted">{page + 1} / {pageCount}</span>
					<Button size="sm" variant="secondary" disabled={page + 1 >= pageCount} onclick={() => (pageIndex = page + 1)}>Berikutnya</Button>
				</div>
			{/if}
		</div>
		{#if clientError}
			<p class="notice mx-5 mb-4">Coba muat ulang daftar.</p>
		{:else if !rowCount && filter}
			<p class="muted p-5">Tidak ada hasil untuk “{query}”.</p>
		{:else if clientTab === 'sessions'}
			{#if clients.activeSessions.length === 0}
				<div class="px-6 py-8 text-center t-body text-[var(--text-muted)]">
					Belum ada peserta yang sedang mengerjakan ujian saat ini.
				</div>
			{:else}
				<div class="overflow-x-auto">
					<table class="w-full min-w-[630px] border-collapse text-left">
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
							{#each sessions.slice(10 * page, 10 * page + 10) as sess}
								<tr class="t-sm">
									<td class="px-6 py-2.5">
										<div class="font-medium text-[var(--text-primary)]">{sess.fullName}</div>
										<div class="t-dense tabular text-[var(--text-muted)]">{sess.noId}</div>
									</td>
									<td class="px-4 py-2.5 text-[var(--text-secondary)]">
										<div>{sess.roomName}</div>
										<div class="t-dense text-[var(--text-muted)]">{sess.className}</div>
									</td>
									<td class="px-4 py-2.5 text-[var(--text-secondary)]">
										<div>{sess.subjectName}</div>
										<div class="t-dense text-[var(--text-muted)]">{sess.sessionName}</div>
									</td>
									<td class="px-4 py-2.5 tabular text-[var(--text-primary)]">
										{sess.answeredCount}/{sess.totalQuestions}
									</td>
									<td class="px-6 py-2.5">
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
				<table class="w-full min-w-[630px] border-collapse text-left">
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
						{#each devices.slice(10 * page, 10 * page + 10) as dev (dev.ip)}
							<tr class="t-sm">
								<td class="px-6 py-2.5 tabular font-medium text-[var(--text-primary)]">{dev.ip}</td>
								<td class="px-4 py-2.5 text-[var(--text-secondary)]">{dev.clientLabel}</td>
								<td class="px-4 py-2.5 text-[var(--text-secondary)]">{dev.lastPath}</td>
								<td class="px-4 py-2.5 tabular text-[var(--text-secondary)]">{dev.requestCount}</td>
								<td class="px-6 py-2.5 tabular text-[var(--text-muted)]">
									{formatRelativeSeconds(dev.lastSeenUnix)}
								</td>
							</tr>
						{/each}
					</tbody>
				</table>
			</div>
		{/if}
	</section>
	{/if}
</div>

<ConfirmDialog
	open={confirmMode === 'static'}
	title="Terapkan IP statis?"
	message={`Adaptor "${selectedIface}" akan diatur ke ${staticIp}/${staticPrefix} dengan gateway ${staticGateway}. Koneksi jaringan komputer ini dapat terputus beberapa detik selama perubahan berlangsung.`}
	confirmLabel="Ya, terapkan IP statis"
	loading={staticBusy}
	onconfirm={executeConfirmedStaticAction}
	oncancel={() => (confirmMode = 'none')}
/>

<ConfirmDialog
	open={confirmMode === 'dhcp'}
	title="Kembalikan adaptor ke DHCP?"
	message={`Adaptor "${selectedIface}" akan dikembalikan untuk menerima alamat IP dan DNS secara otomatis dari router (DHCP).`}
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

<ConfirmDialog
	open={confirmMode === 'open-port'}
	title={`Izinkan koneksi ke port ${serverPort}?`}
	message="Aturan firewall akan mengizinkan koneksi masuk ke port ini. Pastikan komputer terhubung ke jaringan tepercaya."
	confirmLabel="Buka port"
	onconfirm={() => { confirmMode = 'none'; void handleFirewallAction(true); }}
	oncancel={() => (confirmMode = 'none')}
/>

<ConfirmDialog
	open={confirmMode === 'relaunch'}
	title="Jalankan ulang sebagai administrator?"
	message="Panel akan ditutup dan server akan berhenti. Akses peserta serta pengawas dapat terputus."
	confirmLabel="Jalankan ulang" danger
	onconfirm={() => { confirmMode = 'none'; void handleRelaunchAdmin(); }}
	oncancel={() => (confirmMode = 'none')}
/>
