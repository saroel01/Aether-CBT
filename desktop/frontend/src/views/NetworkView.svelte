<script lang="ts">
	import type { Snippet } from 'svelte';
	import Button from '../lib/components/Button.svelte';
	import ConfirmDialog from '../lib/components/ConfirmDialog.svelte';
	import Icon from '../lib/components/Icon.svelte';
	import PageHead from '../lib/components/PageHead.svelte';
	import StatusBadge, { type StatusTone } from '../lib/components/StatusBadge.svelte';
	import { connectionName } from '../lib/utils/readiness';
	import { subjectHue } from '../lib/utils/subject';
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
		RouterTestResult,
		SafetyStatus
	} from '../lib/types';
	import { copyToClipboard, formatRelativeSeconds, getErrorMessage } from '../lib/utils/format';

	interface Props {
		switcher: Snippet;
		section: 'clients' | 'network';
		network: NetworkOverview | null;
		safety: SafetyStatus | null;
		clients: ConnectedClientsSnapshot;
		serverPort: number;
		clientError: boolean;
		status: ServerStatus;
		onRefreshNetwork: () => Promise<void>;
		onRefreshClients: () => Promise<void>;
	}

	let { section, switcher, network, safety, clients, clientError, serverPort, status, onRefreshNetwork, onRefreshClients }: Props = $props();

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
	let editing = $state(false);
	let confirmMode = $state<'none' | 'static' | 'dhcp' | 'close-port' | 'open-port'>('none');
	let updatedIp = $state('');
	const updatedLanUrl = $derived(updatedIp && status.state === 'running' &&
		(!status.host || status.host === '0.0.0.0' || status.host === updatedIp) &&
		network?.interfaces.some(it => it.ipv4 === updatedIp && it.name === selectedIface)
		? `http://${updatedIp}:${serverPort}` : '');
	const currentIface = $derived(network?.interfaces.find(it => it.name === selectedIface));
	let copiedNewUrl = $state(false);

	// Connected clients tab
	let clientTab = $state<'sessions' | 'devices'>('sessions');
	let query = $state('');
	let pageIndex = $state(0);
	const filter = $derived(query.trim().toLowerCase());
	const sessions = $derived(clients.activeSessions.filter(row => [
		row.noId, row.fullName, row.className, row.roomName, row.sessionName, row.subjectName,
		row.connected ? 'mengerjakan' : 'terputus', row.locked ? 'terkunci' : '', row.tabSwitchCount ? 'keluar layar' : ''
	].join(' ').toLowerCase().includes(filter)));
	const connected = $derived(sessions.filter((row) => row.connected).length);
	// Old packages do not report how far a student is.
	const hasProgress = $derived(clients.activeSessions.some((row) => row.totalQuestions > 0));
	const firewall = $derived(network?.firewall);
	const access = $derived<{ tone: StatusTone; label: string; detail: string }>(
		!firewall ? { tone: 'neutral', label: 'Belum dapat dibaca', detail: 'Tekan Muat ulang untuk mencoba lagi.' }
		: safety?.otherDeviceSeen ? { tone: 'success', label: 'Sudah terbukti', detail: 'HP atau komputer lain sudah berhasil membuka ujian dari komputer ini.' }
		: firewall.blocked ? { tone: 'danger', label: 'Diblokir', detail: firewall.detail }
		: firewall.open ? { tone: 'success', label: 'Diizinkan', detail: firewall.detail }
		: { tone: 'warning', label: 'Belum pasti', detail: firewall.detail });
	const devices = $derived(clients.lanDevices.filter(row =>
		[row.ip, row.clientLabel, row.lastPath].join(' ').toLowerCase().includes(filter)));
	const rowCount = $derived(clientTab === 'sessions' ? sessions.length : devices.length);
	const pageCount = $derived(Math.ceil(rowCount / 10));
	const page = $derived(Math.max(0, Math.min(pageCount - 1, pageIndex)));
	const clientTabs: ReadonlyArray<SegmentOption<'sessions' | 'devices'>> = [
		{ value: 'sessions', label: 'Siswa', icon: 'users' },
		{ value: 'devices', label: 'Perangkat', icon: 'laptop' }
	];

	const prefixOptions: ReadonlyArray<SelectOption<string>> = Array.from({length:23}, (_, i) => {
		const bits = i + 8;
		const mask = [0,8,16,24].map(start => 256 - 2 ** (8 - Math.min(8,Math.max(0, bits - start))));
		return {value:String(bits), label:`/${bits} · ${mask.join('.')}`};
	});

	const ifaceOptions = $derived<SelectOption<string>[]>(
		(network?.interfaces ?? []).filter((it,i,all) => all.findIndex(other => it.name === other.name) === i).map((it) => ({
			value: it.name,
			label: `${connectionName(it)}, ${it.name} (${it.ipv4})`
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
			toastState.error(getErrorMessage(err, 'Router belum dapat diuji.'));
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
			toastState.error(getErrorMessage(err, 'Izin perangkat lain belum berubah.'));
		} finally {
			firewallBusy = false;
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
			toastState.error(getErrorMessage(err, 'Alamat komputer belum berubah.'));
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
			toastState.success('Alamat baru disalin.');
			setTimeout(() => {
				copiedNewUrl = false;
			}, 1800);
		}
	}

	async function copyCommand(cmd: string): Promise<void> {
		if (!cmd) return;
		const ok = await copyToClipboard(cmd);
		if (ok) {
			toastState.success('Perintah disalin.');
		}
	}
</script>

{#snippet command(title: string, text: string)}
	<div class="note-box">
		<div class="flex items-center justify-between gap-3">
			<span class="t-sm font-medium">{title}</span>
			<button type="button" class="text-link" onclick={() => copyCommand(text)}>Salin</button>
		</div>
		<p class="mt-1 t-dense break-all text-[var(--text-secondary)]">{text}</p>
	</div>
{/snippet}

<div class="flex flex-col gap-5">
	<PageHead title={section === 'clients' ? 'Siswa terhubung' : 'Bantuan teknis'}>
		<Button variant="secondary" loading={refreshing} onclick={handleRefreshAll}>
			<Icon name="refresh" size={16} /> Muat ulang
		</Button>
	</PageHead>
	{#if section === 'network'}{@render switcher()}{/if}

	{#if section === 'clients'}
		<section class="card overflow-hidden">
			<div class="flex flex-wrap items-center gap-3 px-5 py-4">
				<div class="w-72"><Input aria-label="Cari" bind:value={query} oninput={() => (pageIndex = 0)}
					placeholder={clientTab === 'sessions' ? 'Cari nama, ruang, atau kelas' : 'Cari alamat atau peramban'} /></div>
				<SegmentedControl options={clientTabs} value={clientTab} ariaLabel="Yang ditampilkan" compact
					onchange={(next) => { clientTab = next; query = ''; pageIndex = 0; }} />
				{#if !clientError}<span class="muted tabular ml-auto">{clientTab === 'sessions' ? `${connected} terhubung, ${rowCount - connected} terputus` : `${rowCount} perangkat`}</span>{/if}
			</div>

			{#if clientError}
				<p class="notice mx-5 mb-5">Daftar terbaru belum dapat dibaca. Muat ulang untuk mencoba lagi.</p>
			{:else if !rowCount}
				<p class="empty">
					{#if filter}Tidak ada yang cocok dengan “{query}”.
					{:else if status.state !== 'running'}Server belum menyala.
					{:else if clientTab === 'sessions'}Belum ada siswa yang mengerjakan ujian.
					{:else}Belum ada perangkat yang membuka ujian dalam 10 menit terakhir.{/if}
				</p>
			{:else if clientTab === 'sessions'}
				<table>
					<thead><tr><th>Siswa</th><th>Ruang</th><th>Ujian</th>{#if hasProgress}<th>Dijawab</th>{/if}<th>Status</th></tr></thead>
					<tbody>
						{#each sessions.slice(10 * page, 10 * page + 10) as row (row.noId + row.sessionName)}
							<tr>
								<td><strong>{row.fullName}</strong><span>{row.noId}, {row.className}</span></td>
								<td>{row.roomName}</td>
								<td><i class="subject-tint" style:--hue={subjectHue(row.subjectName)}>{row.subjectName}</i></td>
								{#if hasProgress}<td class="tabular whitespace-nowrap">{row.totalQuestions ? `${row.answeredCount} dari ${row.totalQuestions}` : '-'}</td>{/if}
								<td>
									{#if !row.connected}<StatusBadge tone="neutral">Terputus</StatusBadge>
									{:else if row.locked}<StatusBadge tone="danger">Terkunci</StatusBadge>
									{:else}<StatusBadge tone="accent">Mengerjakan</StatusBadge>{/if}
									{#if !row.connected && row.lastSeenUnix}<span class="mt-1 block">Terakhir {formatRelativeSeconds(row.lastSeenUnix).toLowerCase()}</span>{/if}
									{#if row.tabSwitchCount > 0}<span class="mt-1 block">{row.tabSwitchCount} kali keluar layar</span>{/if}
								</td>
							</tr>
						{/each}
					</tbody>
				</table>
			{:else}
				<table>
					<thead><tr><th>Alamat perangkat</th><th>Peramban</th><th>Halaman terakhir</th><th>Terakhir aktif</th></tr></thead>
					<tbody>
						{#each devices.slice(10 * page, 10 * page + 10) as dev (dev.ip)}
							<tr>
								<td class="tabular"><strong>{dev.ip}</strong></td>
								<td>{dev.clientLabel}</td>
								<td>{dev.lastPath}</td>
								<td class="tabular">{formatRelativeSeconds(dev.lastSeenUnix)}</td>
							</tr>
						{/each}
					</tbody>
				</table>
			{/if}
			{#if pageCount > 1 && !clientError}
				<div class="flex items-center justify-end gap-3 border-t border-[var(--border-default)] px-5 py-3">
					<Button size="sm" variant="secondary" disabled={page === 0} onclick={() => (pageIndex = page - 1)}>Sebelumnya</Button>
					<span class="muted tabular">{page + 1} dari {pageCount}</span>
					<Button size="sm" variant="secondary" disabled={page + 1 >= pageCount} onclick={() => (pageIndex = page + 1)}>Berikutnya</Button>
				</div>
			{/if}
		</section>
	{:else}
		<section class="card overflow-hidden">
			<h2 class="card-title px-5 py-4">Sambungan komputer ini</h2>
			{#each network?.interfaces ?? [] as iface (iface.name + iface.ipv4)}
				{@const result = iface.gateway ? routerResults[iface.gateway] : undefined}
				<div class="iface">
					<span class="mark"><Icon name={iface.kind === 'wifi' ? 'wifi' : 'ethernet'} size={18} /></span>
					<div class="min-w-0 flex-1">
						<div class="flex flex-wrap items-center gap-2">
							<strong class="font-semibold">{connectionName(iface)}</strong>
							{#if iface.isDefaultRoute}<StatusBadge tone="accent">Utama</StatusBadge>{/if}
						</div>
						<p class="muted tabular">Alamat {iface.ipv4}{#if iface.gateway}, router {iface.gateway}{/if}{#if iface.dhcp === 'static'}, alamat tetap{:else if iface.dhcp === 'dhcp'}, alamat bisa berubah{/if}</p>
						{#if result}<p class="t-sm mt-1 {result.reachable ? 'text-[var(--status-success)]' : 'text-[var(--status-danger)]'}">{result.message}</p>{/if}
					</div>
					{#if iface.gateway}
						<Button variant="secondary" size="sm" loading={testingGateway === iface.gateway} onclick={() => handleTestRouter(iface.gateway)}>Uji sambungan</Button>
					{/if}
				</div>
			{:else}
				<p class="empty">Belum ada sambungan. Hubungkan komputer ini ke Wi-Fi atau kabel LAN sekolah.</p>
			{/each}
		</section>

		<div class="grid items-start gap-5 xl:grid-cols-2">
			<section class="card grid gap-4 p-5">
				<div class="flex items-center justify-between gap-3">
					<h2 class="card-title">Izin perangkat lain</h2>
					<StatusBadge tone={access.tone}>{access.label}</StatusBadge>
				</div>
				<p class="t-sm text-[var(--text-secondary)]">{access.detail}</p>
				{#if firewall && (firewall.ruleExists || !firewall.open && !safety?.otherDeviceSeen)}<div class="flex flex-wrap gap-2">
					{#if !firewall.open && !safety?.otherDeviceSeen}<Button loading={firewallBusy} disabled={staticBusy} onclick={() => (confirmMode = 'open-port')}>Izinkan</Button>{/if}
					{#if firewall.ruleExists}<Button variant="secondary" loading={firewallBusy} disabled={staticBusy} onclick={() => (confirmMode = 'close-port')}>Cabut izin</Button>{/if}
				</div>{/if}
				{#if firewall?.openCommand && !firewall.open}
					<details>
						<summary class="text-link">Atur lewat terminal</summary>
						<div class="mt-2">{@render command('Perintah izin', firewall.openCommand)}</div>
					</details>
				{/if}
			</section>

			<section class="card grid gap-4 p-5">
				<div>
					<h2 class="card-title">Alamat tetap</h2>
					<p class="t-sm mt-1 text-[var(--text-secondary)]">Dengan alamat tetap, alamat ujian tidak berubah saat router dinyalakan ulang.</p>
				</div>
				{#if updatedLanUrl}
					<div class="note-box flex flex-wrap items-center justify-between gap-3">
						<div><p class="t-sm text-[var(--text-muted)]">Alamat ujian yang baru</p><p class="tabular font-semibold">{updatedLanUrl}</p></div>
						<Button variant="secondary" size="sm" onclick={copyUpdatedLanUrl}><Icon name={copiedNewUrl ? 'check' : 'copy'} size={14} /> {copiedNewUrl ? 'Tersalin' : 'Salin'}</Button>
					</div>
				{/if}
				{#if lastActionNote?.manualCommand}{@render command('Atur lewat terminal', lastActionNote.manualCommand)}{/if}
				<details open={editing} ontoggle={(e) => (editing = e.currentTarget.open)}>
					<summary class="text-link">Atur alamat</summary>
					<div class="mt-4 grid gap-4 sm:grid-cols-2">
						<Select label="Sambungan" options={ifaceOptions} bind:value={selectedIface} placeholder="Pilih sambungan" onchange={(val) => prefillFromInterface(val)} class="sm:col-span-2" />
						<Input label="Alamat IP" bind:value={staticIp} placeholder="192.168.10.20" />
						<Select label="Subnet mask" options={prefixOptions} bind:value={staticPrefix} />
						<Input label="Alamat router (gateway)" bind:value={staticGateway} placeholder="192.168.10.1" class="sm:col-span-2" />
						<Input label="DNS utama" bind:value={staticDnsPrimary} placeholder="Boleh kosong" />
						<Input label="DNS cadangan" bind:value={staticDnsSecondary} placeholder="Boleh kosong" />
						<div class="flex flex-wrap justify-end gap-2 sm:col-span-2">
							<Button variant="secondary" disabled={firewallBusy || !currentIface || staticBusy} onclick={() => (confirmMode = 'dhcp')}>Pakai alamat otomatis</Button>
							<Button variant="secondary" disabled={firewallBusy || !currentIface || !staticIp || !staticGateway || staticBusy} onclick={() => (confirmMode = 'static')}>Terapkan alamat tetap</Button>
						</div>
					</div>
				</details>
			</section>
		</div>
	{/if}
</div>

<style>
	.empty { padding: 2.5rem 1.25rem; border-top: 1px solid var(--border-default); text-align: center; color: var(--text-muted); }
	.iface { display: flex; align-items: center; gap: .875rem; padding: .875rem 1.25rem; border-top: 1px solid var(--border-default); }
	.mark { display: grid; place-items: center; width: 2.375rem; height: 2.375rem; flex-shrink: 0; border-radius: .625rem; color: var(--accent); background: var(--accent-soft); }
	table { width: 100%; border-collapse: collapse; text-align: left; font-size: var(--text-sm); overflow-wrap: break-word; }
	th { padding: .625rem .75rem; font-weight: 500; color: var(--text-muted); background: var(--bg-canvas); }
	td { padding: .625rem .75rem; color: var(--text-secondary); }
	th, td { border-top: 1px solid var(--border-default); }
	th, td:nth-child(4) { white-space: nowrap; }
	th:first-child, td:first-child { padding-left: 1.25rem; }
	th:last-child, td:last-child { padding-right: 1.25rem; }
	td strong { display: block; font-size: var(--text-body); font-weight: 500; color: var(--text-primary); }
	td span { color: var(--text-muted); }
	td i { display: inline-block; padding: .0625rem .5rem; border-radius: .375rem; font-style: normal; font-weight: 500; }
</style>

<ConfirmDialog
	open={confirmMode === 'static'}
	title="Terapkan alamat tetap?"
	message={`Sambungan ${selectedIface} akan memakai alamat ${staticIp}. Jaringan komputer ini dapat terputus beberapa detik.`}
	confirmLabel="Terapkan"
	loading={staticBusy}
	onconfirm={executeConfirmedStaticAction}
	oncancel={() => (confirmMode = 'none')}
/>

<ConfirmDialog
	open={confirmMode === 'dhcp'}
	title="Pakai alamat otomatis?"
	message={`Router akan menentukan alamat untuk ${selectedIface}. Alamat ujian mungkin berubah, jadi periksa lagi sebelum dibagikan.`}
	confirmLabel="Pakai alamat otomatis"
	loading={staticBusy}
	onconfirm={executeConfirmedStaticAction}
	oncancel={() => (confirmMode = 'none')}
/>

<ConfirmDialog
	open={confirmMode === 'close-port'}
	title="Cabut izin perangkat lain?"
	message="Semua perangkat siswa dan pengawas akan terputus dari ujian."
	confirmLabel="Cabut izin"
	danger
	loading={firewallBusy}
	onconfirm={executeConfirmedClosePort}
	oncancel={() => (confirmMode = 'none')}
/>

<ConfirmDialog
	open={confirmMode === 'open-port'}
	title="Izinkan perangkat lain masuk?"
	message={`HP dan komputer lain di jaringan ini dapat membuka ujian. ${network?.privilege.os === 'windows' ? 'Windows akan bertanya sekali, pilih Ya.' : 'Kata sandi komputer ini akan diminta.'}`}
	confirmLabel="Izinkan"
	onconfirm={() => { confirmMode = 'none'; void handleFirewallAction(true); }}
	oncancel={() => (confirmMode = 'none')}
/>
