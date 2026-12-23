<script lang="ts">
	import Button from '../lib/components/Button.svelte';
	import ConfirmDialog from '../lib/components/ConfirmDialog.svelte';
	import Icon from '../lib/components/Icon.svelte';
	import PageHead from '../lib/components/PageHead.svelte';
	import Input from '../lib/components/Input.svelte';
	import Select, { type SelectOption } from '../lib/components/Select.svelte';
	import Switch from '../lib/components/Switch.svelte';
	import { desktopApi } from '../lib/bridge';
	import { toastState } from '../lib/stores/toast.svelte';
	import type {
		AutostartStatus,
		NetworkOverview,
		PortCheckResult,
		PublicConfig
	} from '../lib/types';
	import { getErrorMessage } from '../lib/utils/format';

	interface Props {
		config: PublicConfig;
		autostart: AutostartStatus | null;
		network: NetworkOverview | null;
		serverRunning: boolean;
		themeBusy: boolean;
		dirty?: boolean;
		onConfigSaved: (next: PublicConfig, restartNow: boolean) => Promise<void>;
		onAutostartChanged: (next: AutostartStatus) => void;
	}

	let { config, autostart, network, serverRunning, themeBusy, dirty = $bindable(false), onConfigSaved, onAutostartChanged }: Props =
		$props();

	let host = $state('');
	let portText = $state('3000');
	let dataDir = $state('');
	let soalDir = $state('');
	let autoStartServer = $state(false);
	const changed = $derived(host !== config.host || portText !== String(config.port) ||
		dataDir !== config.dataDir || soalDir !== config.soalDir || autoStartServer !== config.autoStartServer);
	$effect(() => { dirty = changed; });

	function readPort() {
		const value = portText.trim();
		return /^\d{1,5}$/.test(value) ? Number(value) : NaN;
	}

	let portCheck = $state<PortCheckResult | null>(null);
	let checkingPort = $state(false);
	let saving = $state(false);
	let autostartBusy = $state(false);
	let confirmRestartOpen = $state(false);

	async function executeSaveAndRestart(): Promise<void> {
		confirmRestartOpen = false;
		await handleSave(true);
	}

	$effect(() => {
		host = config.host;
		portText = String(config.port || 3000);
		dataDir = config.dataDir;
		soalDir = config.soalDir;
		autoStartServer = config.autoStartServer;
	});

	$effect(() => {
		// Invalidate obsolete availability results.
		void host;
		void portText;
		portCheck = null;
	});

	const hostOptions = $derived<SelectOption<string>[]>([
		{ value: '', label: 'Semua perangkat di jaringan' },
		{ value: '127.0.0.1', label: 'Hanya komputer ini' },
		...(host && host !== '127.0.0.1' && !network?.interfaces.some(it => it.ipv4 === host)
			? [{value:host, label:host === '0.0.0.0' ? 'Semua perangkat di jaringan' : host}] : []),
		...(network?.interfaces ?? []).filter((it,i,all) => it.ipv4 !== '127.0.0.1' && all.findIndex(other => other.ipv4 === it.ipv4) === i).map((it) => ({
			value: it.ipv4,
			label: `Hanya lewat ${it.name} (${it.ipv4})`
		}))
	]);

	async function runPortCheck(): Promise<void> {
		const portNum = readPort();
		if (!Number.isFinite(portNum)) {
			portCheck = {
				port: 0,
				available: false,
				usedBySelf: false,
				suggestedPort: 0,
				message: 'Isi dengan angka, misalnya 3000.'
			};
			return;
		}
		checkingPort = true;
		try {
			const address = host;
			const result = await desktopApi.checkPort(address, portNum);
			if (host === address && readPort() === portNum) portCheck = result;
		} catch (err) {
			toastState.error(getErrorMessage(err, 'Port belum dapat diperiksa.'));
		} finally {
			checkingPort = false;
		}
	}

	async function browseDataDir(): Promise<void> {
		try {
			const picked = await desktopApi.pickDirectory('Pilih folder data ujian', dataDir);
			if (picked) {
				dataDir = picked;
			}
		} catch (err) {
			toastState.error(getErrorMessage(err, 'Pilihan folder belum dapat dibuka.'));
		}
	}

	async function browseSoalDir(): Promise<void> {
		try {
			const picked = await desktopApi.pickDirectory('Pilih folder soal', soalDir || dataDir);
			if (picked) {
				soalDir = picked;
			}
		} catch (err) {
			toastState.error(getErrorMessage(err, 'Pilihan folder belum dapat dibuka.'));
		}
	}

	async function handleSave(restartNow: boolean): Promise<void> {
		const portNum = readPort();
		if (!Number.isFinite(portNum)) {
			toastState.error('Nomor port harus berupa angka.');
			return;
		}
		saving = true;
		try {
			const saved = await desktopApi.saveConfig({
				host,
				port: portNum,
				dataDir: dataDir.trim(),
				soalDir: soalDir.trim(),
				autoStartServer,
				theme: config.theme
			});
			await onConfigSaved(saved, restartNow);
		} catch (err) {
			toastState.error(getErrorMessage(err, 'Pengaturan belum disimpan.'));
		} finally {
			saving = false;
		}
	}

	async function handleToggleAutostart(next: boolean): Promise<void> {
		autostartBusy = true;
		try {
			const updated = await desktopApi.setAutostart(next);
			onAutostartChanged(updated);
			toastState.success(
				updated.enabled
					? 'Aplikasi akan terbuka saat komputer dinyalakan.'
					: 'Aplikasi tidak lagi terbuka otomatis.'
			);
		} catch (err) {
			toastState.error(getErrorMessage(err, 'Pengaturan belum berubah.'));
		} finally {
			autostartBusy = false;
		}
	}
</script>

<div class="flex flex-col gap-5">
	<PageHead title="Pengaturan" />

	<!-- Server Port & Storage -->
	<section class="card p-5">
		<h2 class="card-title">Server ujian</h2>

		<div class="mt-5 grid grid-cols-1 gap-5 sm:grid-cols-2">
			<Select
				label="Siapa yang bisa membuka ujian"
				options={hostOptions}
				bind:value={host}
			/>

			<div class="flex flex-col gap-1.5">
				<div class="flex flex-wrap items-end gap-2">
					<Input
						label="Port"
						bind:value={portText}
						inputmode="numeric"
						placeholder="3000"
						class="min-w-[130px] flex-1"
					/>
					<Button variant="secondary" loading={checkingPort} onclick={runPortCheck}>
						Periksa
					</Button>
				</div>

				{#if portCheck}
					<div class="flex flex-wrap items-center gap-2 t-sm">
						<span
							class={portCheck.available
								? 'text-[var(--status-success)]'
								: 'text-[var(--status-danger)]'}
						>
							{portCheck.message}
						</span>
						{#if !portCheck.available && portCheck.suggestedPort > 0}
							<button
								type="button"
								onclick={() => {
									portText = String(portCheck?.suggestedPort ?? 3001);
									void runPortCheck();
								}}
								class="font-medium text-[var(--accent)] hover:underline"
							>
								Gunakan port {portCheck.suggestedPort}
							</button>
						{/if}
					</div>
				{:else}
					<p class="t-sm text-[var(--text-muted)]">Biasanya 3000. Pilihan lain: 80, 443, atau 1024 sampai 65535.</p>
				{/if}
			</div>

			<div class="sm:col-span-2">
				<div class="flex flex-wrap items-end gap-2">
					<Input
						label="Folder data ujian"
						bind:value={dataDir} disabled={serverRunning || saving}
						
						class="min-w-[130px] flex-1"
					/>
					<Button variant="secondary" disabled={serverRunning || saving} onclick={browseDataDir}>
						<Icon name="folder" size={16} />
						<span>Pilih folder</span>
					</Button>
				</div>
				<p class="mt-1 t-sm text-[var(--text-muted)]">
					{serverRunning ? 'Matikan server untuk mengganti folder.' : 'Data lama tidak ikut pindah ke folder baru.'}
				</p>
			</div>

			<div class="sm:col-span-2">
				<div class="flex flex-wrap items-end gap-2">
					<Input
						label="Folder soal"
						bind:value={soalDir} disabled={serverRunning || saving}
						
						class="min-w-[130px] flex-1"
					/>
					<Button variant="secondary" disabled={serverRunning || saving} onclick={browseSoalDir}>
						<Icon name="folder" size={16} />
						<span>Pilih folder</span>
					</Button>
				</div>
			</div>
		</div>

		<div class="mt-4 border-t border-[var(--border-default)] pt-4">
			<Switch checked={autoStartServer} disabled={saving}
				label="Nyalakan server saat aplikasi dibuka"
				onchange={(next) => (autoStartServer = next)} />
		</div>
		<div class="mt-6 flex flex-wrap items-center justify-between gap-3 border-t border-[var(--border-default)] pt-4">
			<span class="t-sm text-[var(--text-muted)]">
				{changed ? 'Perubahan belum disimpan' : ''}
			</span>
			<div class="flex flex-wrap gap-2.5">
				<Button variant="primary" disabled={!changed || themeBusy} loading={saving} onclick={() => handleSave(false)}>
					Simpan
				</Button>
				{#if serverRunning}
					<Button variant="secondary" disabled={themeBusy} loading={saving} onclick={() => (confirmRestartOpen = true)}>
						<Icon name="refresh" size={15} />
						<span>Simpan dan nyalakan ulang</span>
					</Button>
				{/if}
			</div>
		</div>
	</section>

	<!-- Startup & Appearance -->
	<section class="card p-5">
		<h2 class="card-title">Saat komputer dinyalakan</h2>

		<div class="mt-4">
				<Switch
					checked={autostart?.enabled ?? false}
					disabled={autostartBusy || !autostart}
					label="Buka aplikasi ini secara otomatis"
					description={autostart ? '' : 'Status belum dapat dibaca.'}
					onchange={handleToggleAutostart}
				/>
			</div>
	</section>
</div>

<ConfirmDialog
	open={confirmRestartOpen}
	title="Simpan dan nyalakan ulang server?"
	message="Semua perangkat siswa dan pengawas akan terputus sebentar."
	confirmLabel="Simpan dan nyalakan ulang"
	loading={saving}
	onconfirm={executeSaveAndRestart}
	oncancel={() => (confirmRestartOpen = false)}
/>
