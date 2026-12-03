<script lang="ts">
	import Button from '../lib/components/Button.svelte';
	import ConfirmDialog from '../lib/components/ConfirmDialog.svelte';
	import Icon from '../lib/components/Icon.svelte';
	import Input from '../lib/components/Input.svelte';
	import Select, { type SelectOption } from '../lib/components/Select.svelte';
	import Switch from '../lib/components/Switch.svelte';
	import ThemeToggle from '../lib/components/ThemeToggle.svelte';
	import { desktopApi } from '../lib/bridge';
	import { toastState } from '../lib/stores/toast.svelte';
	import type {
		AutostartStatus,
		NetworkOverview,
		PortCheckResult,
		PublicConfig,
		ThemePreference
	} from '../lib/types';
	import { getErrorMessage } from '../lib/utils/format';

	interface Props {
		config: PublicConfig;
		autostart: AutostartStatus | null;
		network: NetworkOverview | null;
		serverRunning: boolean;
		onConfigSaved: (next: PublicConfig, restartNow: boolean) => Promise<void>;
		onAutostartChanged: (next: AutostartStatus) => void;
	}

	let { config, autostart, network, serverRunning, onConfigSaved, onAutostartChanged }: Props =
		$props();

	let host = $state('');
	let portText = $state('3000');
	let dataDir = $state('');
	let soalDir = $state('');
	let autoStartServer = $state(false);
	let theme = $state<ThemePreference>('system');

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
		theme = config.theme;
	});

	const hostOptions = $derived<SelectOption<string>[]>([
		{ value: '', label: 'Semua antarmuka LAN (0.0.0.0 - Disarankan)' },
		{ value: '127.0.0.1', label: 'Hanya komputer ini (127.0.0.1 / Localhost)' },
		...(network?.interfaces ?? []).map((it) => ({
			value: it.ipv4,
			label: `Khusus ${it.name} (${it.ipv4})`
		}))
	]);

	async function runPortCheck(): Promise<void> {
		const portNum = Number.parseInt(portText.trim(), 10);
		if (!Number.isFinite(portNum)) {
			portCheck = {
				port: 0,
				available: false,
				usedBySelf: false,
				suggestedPort: 3000,
				message: 'Masukkan nomor port angka yang valid (misal 3000).'
			};
			return;
		}
		checkingPort = true;
		try {
			portCheck = await desktopApi.checkPort(host, portNum);
		} catch (err) {
			toastState.error(getErrorMessage(err, 'Gagal memeriksa ketersediaan port.'));
		} finally {
			checkingPort = false;
		}
	}

	async function browseDataDir(): Promise<void> {
		try {
			const picked = await desktopApi.pickDirectory('Pilih Folder Data Aether CBT', dataDir);
			if (picked) {
				dataDir = picked;
			}
		} catch (err) {
			toastState.error(getErrorMessage(err, 'Gagal membuka dialog folder.'));
		}
	}

	async function browseSoalDir(): Promise<void> {
		try {
			const picked = await desktopApi.pickDirectory('Pilih Folder Paket Soal', soalDir || dataDir);
			if (picked) {
				soalDir = picked;
			}
		} catch (err) {
			toastState.error(getErrorMessage(err, 'Gagal membuka dialog folder.'));
		}
	}

	async function handleSave(restartNow: boolean): Promise<void> {
		const portNum = Number.parseInt(portText.trim(), 10);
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
				theme
			});
			await onConfigSaved(saved, restartNow);
		} catch (err) {
			toastState.error(getErrorMessage(err, 'Gagal menyimpan konfigurasi.'));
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
					? 'Autostart saat komputer menyala berhasil diaktifkan.'
					: 'Autostart saat komputer menyala berhasil dinonaktifkan.'
			);
		} catch (err) {
			toastState.error(getErrorMessage(err, 'Gagal mengubah pengaturan autostart.'));
		} finally {
			autostartBusy = false;
		}
	}
</script>

<div class="flex flex-col gap-6">
	<header>
		<h2 class="t-section text-[var(--text-primary)]">Pengaturan server dan aplikasi</h2>
		<p class="mt-1 t-body text-[var(--text-secondary)]">
			Sesuaikan port layanan, lokasi penyimpanan database dan paket soal, serta perilaku autostart komputer.
		</p>
	</header>

	<!-- Server Port & Storage -->
	<section class="rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface)] p-6 shadow-[var(--shadow-card)]">
		<h3 class="font-display text-[17px] font-bold text-[var(--text-primary)]">
			Server, port, dan folder penyimpanan
		</h3>

		<div class="mt-5 grid grid-cols-1 gap-5 sm:grid-cols-2">
			<Select
				label="Alamat jaringan (Host)"
				options={hostOptions}
				bind:value={host}
				hint="Pilih Semua antarmuka LAN agar seluruh komputer siswa dapat terhubung."
			/>

			<div class="flex flex-col gap-1.5">
				<div class="flex items-end gap-2">
					<Input
						label="Port server"
						bind:value={portText}
						inputmode="numeric"
						placeholder="3000"
						class="flex-1"
					/>
					<Button variant="secondary" loading={checkingPort} onclick={runPortCheck}>
						Periksa port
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
					<p class="t-sm text-[var(--text-muted)]">Default 3000 (mendukung 80, 443, atau 1024-65535).</p>
				{/if}
			</div>

			<div class="sm:col-span-2">
				<div class="flex items-end gap-2">
					<Input
						label="Folder data utama (database & antrean)"
						bind:value={dataDir}
						placeholder="/path/to/data"
						class="flex-1"
					/>
					<Button variant="secondary" onclick={browseDataDir}>
						<Icon name="folder" size={16} />
						<span>Pilih folder</span>
					</Button>
				</div>
				<p class="mt-1 t-sm text-[var(--text-muted)]">
					Menyimpan file cbt_aether.db (SQLite WAL) dan direktori antrean pengiriman jawaban.
				</p>
			</div>

			<div class="sm:col-span-2">
				<div class="flex items-end gap-2">
					<Input
						label="Folder paket soal"
						bind:value={soalDir}
						placeholder="/path/to/data/soal"
						class="flex-1"
					/>
					<Button variant="secondary" onclick={browseSoalDir}>
						<Icon name="folder" size={16} />
						<span>Pilih folder</span>
					</Button>
				</div>
			</div>
		</div>

		<div class="mt-6 flex flex-wrap items-center justify-between gap-3 border-t border-[var(--border-default)] pt-4">
			<span class="t-sm text-[var(--text-muted)]">
				Berkas konfigurasi: {config.configPath}
			</span>
			<div class="flex flex-wrap gap-2.5">
				<Button variant="secondary" loading={saving} onclick={() => handleSave(false)}>
					Simpan pengaturan
				</Button>
				{#if serverRunning}
					<Button variant="primary" loading={saving} onclick={() => (confirmRestartOpen = true)}>
						<Icon name="refresh" size={15} />
						<span>Simpan & mulai ulang server</span>
					</Button>
				{/if}
			</div>
		</div>
	</section>

	<!-- Startup & Appearance -->
	<section class="rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface)] p-6 shadow-[var(--shadow-card)]">
		<h3 class="font-display text-[17px] font-bold text-[var(--text-primary)]">
			Otomatisasi dan tampilan
		</h3>

		<div class="mt-4 flex flex-col divide-y divide-[var(--border-default)]">
			<div class="py-4">
				<Switch
					checked={autostart?.enabled ?? false}
					disabled={autostartBusy}
					label="Jalankan otomatis saat komputer menyala"
					description={autostart?.detail ?? 'Mengaktifkan autostart pengguna tanpa memerlukan hak Administrator.'}
					onchange={handleToggleAutostart}
				/>
				{#if autostart?.location}
					<p class="mt-1.5 t-dense break-all text-[var(--text-muted)]">Lokasi: {autostart.location}</p>
				{/if}
			</div>

			<div class="py-4">
				<Switch
					checked={autoStartServer}
					label="Otomatis nyalakan server saat panel dibuka"
					description="Langsung menyalakan server ujian begitu aplikasi Panel Proktor dijalankan."
					onchange={(next) => {
						autoStartServer = next;
						void handleSave(false);
					}}
				/>
			</div>

			<div class="flex flex-wrap items-center justify-between gap-4 pt-4">
				<div>
					<div class="t-body font-medium text-[var(--text-primary)]">Tema antarmuka</div>
					<p class="mt-0.5 t-sm text-[var(--text-muted)]">
						Sesuaikan tampilan Terang, Gelap, atau mengikuti tema sistem operasi.
					</p>
				</div>
				<ThemeToggle
					onSelect={(pref) => {
						theme = pref;
						void handleSave(false);
					}}
				/>
			</div>
		</div>
	</section>
</div>

<ConfirmDialog
	open={confirmRestartOpen}
	title="Simpan pengaturan dan mulai ulang server?"
	message="Seluruh komputer peserta dan pengawas yang sedang tersambung akan terputus sesaat selama server dimulai ulang untuk menerapkan pengaturan baru."
	confirmLabel="Ya, simpan & mulai ulang"
	loading={saving}
	onconfirm={executeSaveAndRestart}
	oncancel={() => (confirmRestartOpen = false)}
/>
