<script lang="ts">
	import Button from '../lib/components/Button.svelte';
	import ConfirmDialog from '../lib/components/ConfirmDialog.svelte';
	import Icon from '../lib/components/Icon.svelte';
	import Select, { type SelectOption } from '../lib/components/Select.svelte';
	import { desktopApi } from '../lib/bridge';
	import { toastState } from '../lib/stores/toast.svelte';
	import type {
		AdminStatus,
		ExamReadiness,
		NetworkOverview,
		NavTab,
		PortalRole,
		ServerStatus
	} from '../lib/types';
	import { copyToClipboard, formatBytes, formatUptime, getErrorMessage } from '../lib/utils/format';

	interface Props {
		status: ServerStatus;
		network: NetworkOverview | null;
		adminStatus: AdminStatus | null;
		readiness: ExamReadiness | null;
		busyAction: string;
		onStart: () => Promise<void>;
		onStop: () => Promise<void>;
		onRestart: () => Promise<void>;
		onRefreshAll: () => Promise<void>;
		onNavigate: (tab: NavTab) => void;
	}

	let {
		status,
		network,
		adminStatus,
		readiness,
		busyAction,
		onStart,
		onStop,
		onRestart,
		onRefreshAll,
		onNavigate
	}: Props = $props();

	let selectedLanIp = $state('');
	let qrDataUrl = $state('');
	let qrLoading = $state(false);
	let copiedUrl = $state(false);
	let copiedTokenId = $state<number | null>(null);
	let openingFirewall = $state(false);
	let refreshingReadiness = $state(false);
	let confirmServerAction = $state<'none' | 'stop' | 'restart'>('none');

	async function executeConfirmedServerAction(): Promise<void> {
		const action = confirmServerAction;
		confirmServerAction = 'none';
		if (action === 'stop') {
			await onStop();
		} else if (action === 'restart') {
			await onRestart();
		}
	}

	const isRunning = $derived(status.state === 'running');
	const isTransitioning = $derived(status.state === 'starting' || status.state === 'stopping');

	const lanOptions = $derived<SelectOption<string>[]>(
		(network?.interfaces ?? []).map((iface) => ({
			value: iface.ipv4,
			label: `${iface.name} (${iface.ipv4})`
		}))
	);

	$effect(() => {
		const list = network?.interfaces ?? [];
		if (list.length > 0 && !list.some((it) => it.ipv4 === selectedLanIp)) {
			selectedLanIp = list[0]?.ipv4 ?? '';
		}
	});

	const activeLanUrl = $derived(
		selectedLanIp
			? `http://${selectedLanIp}:${status.port || 3000}`
			: `http://localhost:${status.port || 3000}`
	);

	$effect(() => {
		const targetUrl = activeLanUrl;
		let cancelled = false;
		qrLoading = true;
		desktopApi
			.generateQRDataURL(targetUrl)
			.then((dataUrl) => {
				if (!cancelled) {
					qrDataUrl = dataUrl;
				}
			})
			.catch(() => {
				if (!cancelled) {
					qrDataUrl = '';
				}
			})
			.finally(() => {
				if (!cancelled) {
					qrLoading = false;
				}
			});
		return () => {
			cancelled = true;
		};
	});

	// --- Real 5-step Exam Readiness Derivation (100% live OS & SQLite state) ---
	const step1Done = $derived(isRunning);
	const step2Done = $derived(Boolean(adminStatus?.hasAdmin));
	const hasLanAdapter = $derived((network?.interfaces.length ?? 0) > 0);
	const firewallReady = $derived(
		Boolean(
			network &&
				((!network.firewall.active && !network.firewall.needsElevation) ||
					network.firewall.ruleExists)
		)
	);
	const step3Done = $derived(hasLanAdapter && firewallReady);

	const missingExamData = $derived.by(() => {
		if (!readiness || !readiness.databaseExists) {
			return ['Nyalakan server terlebih dahulu agar basis data ujian disiapkan'];
		}
		if (Array.isArray(readiness.blockingReasons) && readiness.blockingReasons.length > 0) {
			return readiness.blockingReasons;
		}
		const items: string[] = [];
		if (readiness.classCount === 0 || readiness.roomCount === 0) {
			items.push('Kelas dan ruang ujian belum lengkap di Portal Admin');
		}
		if (readiness.studentCount === 0) {
			items.push('Daftar peserta belum dimasukkan di Portal Admin');
		}
		if (readiness.soalPackageCount === 0) {
			items.push('Paket soal belum diunggah di Portal Admin');
		}
		if (readiness.examCount === 0) {
			items.push('Definisi ujian belum dibuat di Portal Admin');
		}
		if (readiness.activeCount === 0 && readiness.scheduledCount === 0) {
			items.push('Belum ada gelombang ujian yang dijadwalkan atau diaktifkan');
		}
		return items;
	});

	const missingPkgCount = $derived(readiness?.sessionsMissingPackage ?? 0);
	const missingClsCount = $derived(readiness?.sessionsMissingClasses ?? 0);
	const readyActiveCount = $derived(readiness?.readyActiveCount ?? readiness?.activeCount ?? 0);

	const step4Done = $derived(
		Boolean(
			readiness &&
				readiness.databaseExists &&
				readiness.studentCount > 0 &&
				readiness.soalPackageCount > 0 &&
				readiness.examCount > 0 &&
				(readiness.activeCount > 0 || readiness.scheduledCount > 0) &&
				missingPkgCount === 0 &&
				missingClsCount === 0
		)
	);

	const step5Done = $derived(isRunning && step3Done && step4Done && readyActiveCount > 0);

	const completedSteps = $derived(
		[step1Done, step2Done, step3Done, step4Done, step5Done].filter(Boolean).length
	);

	const progressPercent = $derived(Math.round((completedSteps / 5) * 100));

	const primaryInterface = $derived(network?.interfaces[0] ?? null);

	async function handleCopyUrl(): Promise<void> {
		const ok = await copyToClipboard(activeLanUrl);
		if (ok) {
			copiedUrl = true;
			toastState.success('Alamat LAN berhasil disalin ke papan klip.');
			setTimeout(() => {
				copiedUrl = false;
			}, 1800);
		} else {
			toastState.error('Gagal menyalin alamat LAN.');
		}
	}

	async function handleCopyToken(sessionId: number, token: string): Promise<void> {
		const ok = await copyToClipboard(token);
		if (ok) {
			copiedTokenId = sessionId;
			toastState.success(`Token sesi ${token} berhasil disalin.`);
			setTimeout(() => {
				if (copiedTokenId === sessionId) copiedTokenId = null;
			}, 1800);
		} else {
			toastState.error('Gagal menyalin token.');
		}
	}

	async function openPortal(role: PortalRole): Promise<void> {
		try {
			await desktopApi.openPortal(role);
		} catch (err) {
			toastState.error(getErrorMessage(err, 'Gagal membuka browser.'));
		}
	}

	async function handleQuickOpenFirewall(): Promise<void> {
		openingFirewall = true;
		try {
			const port = status.port || 3000;
			const res = await desktopApi.openFirewallPort(port);
			if (res.success) {
				toastState.success(res.message);
				await onRefreshAll();
			} else {
				toastState.warning(res.message);
				onNavigate('network');
			}
		} catch (err) {
			toastState.error(getErrorMessage(err, 'Gagal membuka port firewall.'));
		} finally {
			openingFirewall = false;
		}
	}

	async function handleManualRefresh(): Promise<void> {
		refreshingReadiness = true;
		try {
			await onRefreshAll();
			toastState.success('Status kesiapan ujian diperbarui dari sistem dan database.');
		} finally {
			refreshingReadiness = false;
		}
	}

	const statusTitle = $derived(
		status.state === 'running'
			? 'Server ujian sedang aktif'
			: status.state === 'starting'
				? 'Sedang menyalakan server...'
				: status.state === 'stopping'
					? 'Sedang menghentikan server...'
					: status.state === 'error'
						? 'Server memerlukan perhatian'
						: 'Server ujian sedang berhenti'
	);

	const statusColor = $derived(
		status.state === 'running'
			? 'bg-[var(--status-success)]'
			: status.state === 'error'
				? 'bg-[var(--status-danger)]'
				: status.state === 'starting' || status.state === 'stopping'
					? 'bg-[var(--status-warning)]'
					: 'bg-[var(--text-muted)]'
	);
</script>

<div class="flex flex-col gap-6">
	<header class="flex flex-wrap items-end justify-between gap-4">
		<div>
			<h2 class="t-section text-[var(--text-primary)]">Ringkasan proktor</h2>
			<p class="mt-1 t-body text-[var(--text-secondary)]">
				Tugas Anda membuat komputer ini bisa dibuka dari ruang ujian, lalu menyerahkan alamatnya.
			</p>
		</div>
		<Button variant="secondary" size="sm" loading={refreshingReadiness} onclick={handleManualRefresh}>
			<Icon name="refresh" size={15} />
			<span>Perbarui status</span>
		</Button>
	</header>

	{#if status.lastError}
		<div
			class="flex items-start gap-3 rounded-2xl border border-[var(--status-danger)]/40 bg-[var(--status-danger-soft)] px-5 py-4"
		>
			<Icon name="alert" size={20} class="mt-0.5 shrink-0 text-[var(--status-danger)]" />
			<div class="min-w-0">
				<h3 class="t-body font-semibold text-[var(--status-danger)]">Kendala saat menjalankan server</h3>
				<p class="mt-0.5 t-sm break-words text-[var(--text-primary)]">{status.lastError}</p>
			</div>
		</div>
	{/if}

	<!-- Main Server Control Surface -->
	<section
		class="rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface)] shadow-[var(--shadow-card)]"
	>
		<div class="flex flex-wrap items-center justify-between gap-5 p-6">
			<div class="flex items-center gap-4">
				<div
					class="flex h-12 w-12 shrink-0 items-center justify-center rounded-2xl {isRunning
						? 'bg-[var(--status-success-soft)] text-[var(--status-success)]'
						: 'bg-[var(--bg-subtle)] text-[var(--text-muted)]'}"
				>
					<Icon name="server" size={24} />
				</div>
				<div>
					<div class="flex items-center gap-2.5">
						<span class="h-2.5 w-2.5 shrink-0 rounded-full {statusColor}"></span>
						<h3 class="font-display text-[19px] font-bold tracking-[-0.02em] text-[var(--text-primary)]">
							{statusTitle}
						</h3>
					</div>
					<p class="mt-1 t-sm tabular text-[var(--text-muted)]">
						{#if isRunning}
							Aktif pada port {status.port} selama {formatUptime(status.uptimeSeconds)}
						{:else}
							Siap dijalankan pada port {status.port || 3000} ({status.host || 'semua antarmuka LAN'})
						{/if}
					</p>
				</div>
			</div>

			<div class="flex flex-wrap items-center gap-2.5">
				{#if isRunning}
					<Button
						variant="secondary"
						loading={busyAction === 'restart'}
						disabled={busyAction !== '' || isTransitioning}
						onclick={() => (confirmServerAction = 'restart')}
					>
						<Icon name="refresh" size={16} />
						<span>Mulai ulang</span>
					</Button>
					<Button
						variant="danger"
						loading={busyAction === 'stop'}
						disabled={busyAction !== '' || isTransitioning}
						onclick={() => (confirmServerAction = 'stop')}
					>
						<Icon name="square" size={15} />
						<span>Hentikan server</span>
					</Button>
				{:else}
					<Button
						variant="primary"
						size="lg"
						loading={busyAction === 'start'}
						disabled={busyAction !== '' || isTransitioning}
						onclick={onStart}
					>
						<Icon name="play" size={16} />
						<span>Mulai server ujian</span>
					</Button>
				{/if}
			</div>
		</div>

		<div
			class="grid grid-cols-2 divide-y divide-[var(--border-default)] border-t border-[var(--border-default)] sm:grid-cols-4 sm:divide-x sm:divide-y-0"
		>
			<div class="px-6 py-4">
				<div class="t-sm text-[var(--text-muted)]">Durasi aktif</div>
				<div class="mt-1 t-body tabular font-semibold text-[var(--text-primary)]">
					{isRunning ? formatUptime(status.uptimeSeconds) : 'Berhenti'}
				</div>
			</div>
			<div class="px-6 py-4">
				<div class="t-sm text-[var(--text-muted)]">Basis data SQLite</div>
				<div
					class="mt-1 t-body tabular font-semibold {status.databaseOk
						? 'text-[var(--status-success)]'
						: 'text-[var(--text-primary)]'}"
				>
					{status.databaseOk ? 'WAL aktif' : status.databaseBytes > 0 ? 'Siap' : 'Belum dibuat'}
					{#if status.databaseBytes > 0}
						<span class="t-sm font-normal text-[var(--text-muted)]">
							({formatBytes(status.databaseBytes)})
						</span>
					{/if}
				</div>
			</div>
			<div class="px-6 py-4">
				<div class="t-sm text-[var(--text-muted)]">Peserta ujian aktif</div>
				<div class="mt-1 t-body tabular font-semibold text-[var(--text-primary)]">
					{status.activeStudents} peserta
				</div>
			</div>
			<div class="px-6 py-4">
				<div class="t-sm text-[var(--text-muted)]">Perangkat LAN aktif</div>
				<div class="mt-1 t-body tabular font-semibold text-[var(--text-primary)]">
					{status.lanDevices} perangkat
				</div>
			</div>
		</div>
	</section>

	<!-- Guided 5-Step Exam Preparation Workflow (100% Real System & SQLite State) -->
	<section class="rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface)] shadow-[var(--shadow-card)]">
		<div class="flex flex-wrap items-center justify-between gap-4 border-b border-[var(--border-default)] px-6 py-4">
			<div>
				<h3 class="font-display text-[17px] font-bold text-[var(--text-primary)]">
					Alur persiapan hingga ujian berjalan
				</h3>
				<p class="mt-0.5 t-sm text-[var(--text-secondary)]">
					{#if completedSteps === 5}
						Semua tahap terpenuhi. Ujian siap dan dapat langsung diakses oleh peserta serta pengawas ruang.
					{:else}
						Selesaikan tahap yang belum bertanda selesai secara berurutan. Status diperbarui otomatis dari sistem dan database.
					{/if}
				</p>
			</div>
			<div class="flex items-center gap-3">
				<span class="t-sm tabular font-semibold text-[var(--text-primary)]">
					{completedSteps}/5 tahap siap
				</span>
				<div class="h-2 w-24 overflow-hidden rounded-full bg-[var(--bg-subtle)]">
					<div
						class="ui-transition h-full rounded-full {completedSteps === 5
							? 'bg-[var(--status-success)]'
							: 'bg-[var(--accent)]'}"
						style="width: {progressPercent}%"
					></div>
				</div>
			</div>
		</div>

		<ol class="divide-y divide-[var(--border-default)]">
			<!-- Step 1: Server -->
			<li class="flex flex-col gap-3 px-6 py-4 sm:flex-row sm:items-center sm:justify-between">
				<div class="flex items-start gap-3.5">
					<span
						class="mt-0.5 flex h-7 w-7 shrink-0 items-center justify-center rounded-full t-sm tabular font-semibold {step1Done
							? 'bg-[var(--status-success-soft)] text-[var(--status-success)]'
							: 'bg-[var(--accent-soft)] text-[var(--accent)]'}"
					>
						{#if step1Done}
							<Icon name="check" size={15} />
						{:else}
							1
						{/if}
					</span>
					<div class="min-w-0">
						<div class="t-body font-semibold text-[var(--text-primary)]">
							Nyalakan server Aether CBT lokal
						</div>
						<p class="mt-0.5 t-sm text-[var(--text-secondary)]">
							{#if step1Done}
								Server aktif di port {status.port} dan siap menerima koneksi dari jaringan ruang ujian.
							{:else}
								Nyalakan server terlebih dahulu agar Portal Admin, Pengawas, dan Peserta dapat diakses.
							{/if}
						</p>
					</div>
				</div>
				{#if !step1Done}
					<Button
						variant="primary"
						size="sm"
						loading={busyAction === 'start'}
						disabled={busyAction !== '' || isTransitioning}
						onclick={onStart}
					>
						<Icon name="play" size={14} />
						<span>Mulai server</span>
					</Button>
				{:else}
					<span class="shrink-0 t-sm font-medium text-[var(--status-success)]">Selesai</span>
				{/if}
			</li>

			<!-- Step 2: Admin Account -->
			<li class="flex flex-col gap-3 px-6 py-4 sm:flex-row sm:items-center sm:justify-between">
				<div class="flex items-start gap-3.5">
					<span
						class="mt-0.5 flex h-7 w-7 shrink-0 items-center justify-center rounded-full t-sm tabular font-semibold {step2Done
							? 'bg-[var(--status-success-soft)] text-[var(--status-success)]'
							: 'bg-[var(--status-warning-soft)] text-[var(--status-warning)]'}"
					>
						{#if step2Done}
							<Icon name="check" size={15} />
						{:else}
							2
						{/if}
					</span>
					<div class="min-w-0">
						<div class="t-body font-semibold text-[var(--text-primary)]">
							Siapkan akun admin sekolah
						</div>
						<p class="mt-0.5 t-sm text-[var(--text-secondary)]">
							{#if step2Done && adminStatus}
								Tersedia {adminStatus.adminCount} akun admin aktif ({adminStatus.usernames.join(', ')}).
							{:else}
								Belum ada akun admin di database. Buat akun admin pertama agar operator bisa masuk ke Portal Admin.
							{/if}
						</p>
					</div>
				</div>
				{#if !step2Done}
					<Button variant="primary" size="sm" onclick={() => onNavigate('maintenance')}>
						<Icon name="key" size={14} />
						<span>Buat akun admin</span>
					</Button>
				{:else}
					<span class="shrink-0 t-sm font-medium text-[var(--status-success)]">Selesai</span>
				{/if}
			</li>

			<!-- Step 3: LAN & Firewall -->
			<li class="flex flex-col gap-3 px-6 py-4 sm:flex-row sm:items-center sm:justify-between">
				<div class="flex items-start gap-3.5">
					<span
						class="mt-0.5 flex h-7 w-7 shrink-0 items-center justify-center rounded-full t-sm tabular font-semibold {step3Done
							? 'bg-[var(--status-success-soft)] text-[var(--status-success)]'
							: 'bg-[var(--status-warning-soft)] text-[var(--status-warning)]'}"
					>
						{#if step3Done}
							<Icon name="check" size={15} />
						{:else}
							3
						{/if}
					</span>
					<div class="min-w-0">
						<div class="t-body font-semibold text-[var(--text-primary)]">
							Pastikan koneksi LAN dan port firewall terbuka
						</div>
						<p class="mt-0.5 t-sm text-[var(--text-secondary)]">
							{#if !hasLanAdapter}
								Belum ada adapter Ethernet atau Wi-Fi aktif. Hubungkan komputer ini ke router atau switch ruang ujian.
							{:else if !firewallReady && network?.firewall.needsElevation}
								Adapter {primaryInterface?.name} ({primaryInterface?.ipv4}) aktif, tetapi status firewall ({network.firewall.backend}) memerlukan otorisasi untuk dipastikan. Klik Buka port {status.port || 3000} agar akses siswa terjamin.
							{:else if !firewallReady}
								Adapter {primaryInterface?.name} ({primaryInterface?.ipv4}) aktif, tetapi firewall belum membuka port {status.port || 3000} untuk siswa.
							{:else}
								Terhubung pada {primaryInterface?.name} ({primaryInterface?.ipv4}) dan port {status.port || 3000} dapat diakses dari jaringan LAN.
							{/if}
						</p>
					</div>
				</div>
				{#if !hasLanAdapter}
					<Button variant="secondary" size="sm" onclick={() => onNavigate('network')}>
						<Icon name="globe" size={14} />
						<span>Periksa jaringan</span>
					</Button>
				{:else if !firewallReady}
					<Button
						variant="primary"
						size="sm"
						loading={openingFirewall}
						onclick={handleQuickOpenFirewall}
					>
						<Icon name="unlock" size={14} />
						<span>Buka port {status.port || 3000}</span>
					</Button>
				{:else}
					<span class="shrink-0 t-sm font-medium text-[var(--status-success)]">Selesai</span>
				{/if}
			</li>

			<!-- Step 4: Exam Data in Portal Admin (Real SQLite counts) -->
			<li class="flex flex-col gap-3 px-6 py-4 sm:flex-row sm:items-center sm:justify-between">
				<div class="flex items-start gap-3.5">
					<span
						class="mt-0.5 flex h-7 w-7 shrink-0 items-center justify-center rounded-full t-sm tabular font-semibold {step4Done
							? 'bg-[var(--status-success-soft)] text-[var(--status-success)]'
							: 'bg-[var(--bg-subtle)] text-[var(--text-secondary)]'}"
					>
						{#if step4Done}
							<Icon name="check" size={15} />
						{:else}
							4
						{/if}
					</span>
					<div class="min-w-0">
						<div class="t-body font-semibold text-[var(--text-primary)]">
							Lengkapi data ujian di Portal Admin
						</div>
						{#if readiness && readiness.databaseExists}
							<p class="mt-0.5 t-sm tabular text-[var(--text-secondary)]">
								Saat ini di basis data: {readiness.studentCount} peserta · {readiness.classCount} kelas · {readiness.roomCount} ruang · {readiness.soalPackageCount} paket soal · {readiness.examCount} ujian · {readyActiveCount} gelombang siap ({readiness.scheduledCount} terjadwal).
							</p>
						{/if}
						{#if missingExamData.length > 0}
							<p class="mt-1 t-sm text-[var(--status-warning)]">
								Perlu dilengkapi di Portal Admin: {missingExamData.join('; ')}.
							</p>
						{:else if readiness && readyActiveCount === 0 && readiness.scheduledCount > 0}
							<p class="mt-1 t-sm text-[var(--text-secondary)]">
								Data lengkap. Ubah status gelombang dari Terjadwal menjadi Aktif di Portal Admin saat ujian dimulai.
							</p>
						{/if}
						<p class="mt-1 t-dense text-[var(--text-muted)]">
							Tombol Buka Portal Admin membuka browser di komputer server ini, bukan di komputer peserta.
						</p>
					</div>
				</div>
				<Button
					variant={step4Done ? 'secondary' : 'primary'}
					size="sm"
					disabled={!isRunning}
					title={isRunning ? 'Membuka Portal Admin di browser komputer server ini' : 'Nyalakan server terlebih dahulu'}
					onclick={() => openPortal('admin')}
				>
					<Icon name="external-link" size={14} />
					<span>Buka Portal Admin</span>
				</Button>
			</li>

			<!-- Step 5: Distribute URL, QR, Token & Launch Proctor/Student Portals -->
			<li class="flex flex-col gap-3 px-6 py-4 sm:flex-row sm:items-center sm:justify-between">
				<div class="flex items-start gap-3.5">
					<span
						class="mt-0.5 flex h-7 w-7 shrink-0 items-center justify-center rounded-full t-sm tabular font-semibold {step5Done
							? 'bg-[var(--status-success-soft)] text-[var(--status-success)]'
							: 'bg-[var(--bg-subtle)] text-[var(--text-secondary)]'}"
					>
						{#if step5Done}
							<Icon name="check" size={15} />
						{:else}
							5
						{/if}
					</span>
					<div class="min-w-0">
						<div class="t-body font-semibold text-[var(--text-primary)]">
							Bagikan alamat LAN, token sesi, dan mulai pengawasan
						</div>
						<p class="mt-0.5 t-sm text-[var(--text-secondary)]">
							{#if step5Done}
								Sesi ujian aktif tersedia. Bagikan URL LAN atau QR Code di bawah ke siswa, lalu pantau ruangan melalui Portal Pengawas.
							{:else if !isRunning}
								Nyalakan server dan aktifkan minimal satu sesi ujian agar peserta dapat login.
							{:else}
								Aktifkan sesi ujian di Portal Admin, lalu bagikan alamat LAN dan token sesi kepada pengawas dan siswa.
							{/if}
						</p>
					</div>
				</div>
				<div class="flex shrink-0 flex-wrap gap-2">
					<Button
						variant="secondary"
						size="sm"
						disabled={!isRunning}
						onclick={() => openPortal('supervisor')}
					>
						<span>Portal Pengawas</span>
					</Button>
					<Button
						variant="secondary"
						size="sm"
						disabled={!isRunning}
						onclick={() => openPortal('student')}
					>
						<span>Portal Peserta</span>
					</Button>
				</div>
			</li>
		</ol>
	</section>

	<!-- Two-column layout: LAN Access + QR Code | Active Session Tokens & Portals -->
	<div class="grid grid-cols-1 gap-6 lg:grid-cols-12">
		<!-- LAN Access & QR Code -->
		<section
			class="flex flex-col justify-between gap-5 rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface)] p-6 shadow-[var(--shadow-card)] lg:col-span-7"
		>
			<div>
				<h3 class="font-display text-[17px] font-bold text-[var(--text-primary)]">
					Alamat akses jaringan ruang
				</h3>
				<p class="mt-1 t-sm text-[var(--text-secondary)]">
					Bagikan tautan atau pindai QR Code berikut dari perangkat siswa dan pengawas dalam jaringan Wi-Fi atau LAN yang sama.
				</p>
			</div>

			<div class="flex flex-col gap-5 sm:flex-row sm:items-center">
				<div
					class="flex h-40 w-40 shrink-0 items-center justify-center overflow-hidden rounded-xl border border-[var(--border-default)] bg-white p-2"
				>
					{#if qrLoading}
						<span class="t-sm text-[#585E69]">Memuat QR...</span>
					{:else if qrDataUrl}
						<img src={qrDataUrl} alt="QR Code alamat server LAN" class="h-full w-full object-contain" />
					{:else}
						<span class="t-sm text-[#585E69]">QR tidak tersedia</span>
					{/if}
				</div>

				<div class="flex min-w-0 flex-1 flex-col gap-3">
					{#if lanOptions.length > 1}
						<Select
							label="Antarmuka jaringan"
							options={lanOptions}
							bind:value={selectedLanIp}
							size="sm"
						/>
					{/if}

					<div>
						<div class="t-sm text-[var(--text-muted)]">Alamat URL LAN</div>
						<div
							class="mt-1 flex items-center justify-between gap-2 rounded-xl border border-[var(--border-default)] bg-[var(--bg-subtle)] px-3.5 py-2.5"
						>
							<span class="t-body tabular truncate font-semibold text-[var(--text-primary)]">
								{activeLanUrl}
							</span>
							<Button variant="secondary" size="sm" onclick={handleCopyUrl}>
								<Icon name={copiedUrl ? 'check' : 'copy'} size={15} />
								<span>{copiedUrl ? 'Tersalin' : 'Salin'}</span>
							</Button>
						</div>
					</div>
				</div>
			</div>
		</section>

		<!-- Real Exam Session Tokens & Quick Portals -->
		<section
			class="flex flex-col justify-between gap-5 rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface)] p-6 shadow-[var(--shadow-card)] lg:col-span-5"
		>
			<div>
				<h3 class="font-display text-[17px] font-bold text-[var(--text-primary)]">
					Token ujian
				</h3>
				<p class="mt-1 t-sm text-[var(--text-secondary)]">
					Angka yang sama persis dengan Dasbor Admin dan Meja Pengawas ruang.
				</p>

				{#if !readiness || readiness.sessions.length === 0}
					<div
						class="mt-4 rounded-xl border border-[var(--border-default)] bg-[var(--bg-subtle)] p-4 t-sm text-[var(--text-secondary)]"
					>
						Belum ada gelombang ujian berstatus <strong>Aktif</strong> atau <strong>Terjadwal</strong>. Buat jadwal gelombang di Portal Admin untuk menerbitkan token ujian.
					</div>
				{:else}
					<div class="mt-4 divide-y divide-[var(--border-default)] border-y border-[var(--border-default)]">
						{#each readiness.sessions as sess (sess.sessionId)}
							<div class="flex items-center justify-between gap-3 py-3">
								<div class="min-w-0">
									<div class="truncate t-body font-medium text-[var(--text-primary)]">
										{sess.examName || sess.subjectName || sess.sessionName}
									</div>
									<div class="t-dense text-[var(--text-muted)]">
										{sess.sessionName} · {sess.status === 'aktif' ? 'Aktif' : 'Terjadwal'}
										{#if sess.hasPackage === false || sess.classCount === 0}
											· <span class="text-[var(--status-warning)]">Belum lengkap</span>
										{/if}
									</div>
								</div>
								<div class="flex shrink-0 items-center gap-2">
									<span
										class="rounded-lg border border-[var(--border-default)] bg-[var(--bg-subtle)] px-2.5 py-1 t-body tabular font-bold tracking-wider text-[var(--text-primary)]"
									>
										{sess.token}
									</span>
									<Button
										variant="secondary"
										size="sm"
										onclick={() => handleCopyToken(sess.sessionId, sess.token)}
									>
										<Icon name={copiedTokenId === sess.sessionId ? 'check' : 'copy'} size={14} />
									</Button>
								</div>
							</div>
						{/each}
					</div>
				{/if}
			</div>

			<div class="flex flex-wrap items-center justify-between gap-2 border-t border-[var(--border-default)] pt-4">
				<button
					type="button"
					disabled={!isRunning}
					title="Membuka Portal Admin di browser komputer server ini"
					onclick={() => openPortal('admin')}
					class="ui-transition inline-flex items-center gap-1.5 t-sm font-medium text-[var(--accent)] disabled:cursor-not-allowed disabled:text-[var(--text-muted)] disabled:no-underline hover:underline"
				>
					<span>Portal Admin (server ini)</span>
					<Icon name="external-link" size={14} />
				</button>
				<button
					type="button"
					disabled={!isRunning}
					onclick={() => openPortal('supervisor')}
					class="ui-transition inline-flex items-center gap-1.5 t-sm font-medium text-[var(--accent)] disabled:cursor-not-allowed disabled:text-[var(--text-muted)] disabled:no-underline hover:underline"
				>
					<span>Pengawas</span>
					<Icon name="external-link" size={14} />
				</button>
				<button
					type="button"
					disabled={!isRunning}
					onclick={() => openPortal('student')}
					class="ui-transition inline-flex items-center gap-1.5 t-sm font-medium text-[var(--accent)] disabled:cursor-not-allowed disabled:text-[var(--text-muted)] disabled:no-underline hover:underline"
				>
					<span>Peserta</span>
					<Icon name="external-link" size={14} />
				</button>
			</div>
		</section>
	</div>
</div>

<ConfirmDialog
	open={confirmServerAction === 'stop'}
	title="Hentikan server ujian?"
	message={status.activeStudents > 0
		? `Saat ini ada ${status.activeStudents} peserta yang tercatat sedang aktif. Menghentikan server akan memutus seluruh komputer peserta dan pengawas di ruang ujian.`
		: 'Seluruh komputer peserta dan pengawas yang sedang tersambung ke server ini akan terputus sampai server dinyalakan kembali.'}
	confirmLabel="Ya, hentikan server"
	danger
	loading={busyAction === 'stop'}
	onconfirm={executeConfirmedServerAction}
	oncancel={() => (confirmServerAction = 'none')}
/>

<ConfirmDialog
	open={confirmServerAction === 'restart'}
	title="Mulai ulang server ujian?"
	message={status.activeStudents > 0
		? `Saat ini ada ${status.activeStudents} peserta yang tercatat sedang aktif. Koneksi peserta dan pengawas akan terputus sesaat selama server dimulai ulang.`
		: 'Koneksi seluruh komputer peserta dan pengawas yang tersambung akan terputus sesaat selama server dimulai ulang.'}
	confirmLabel="Ya, mulai ulang server"
	loading={busyAction === 'restart'}
	onconfirm={executeConfirmedServerAction}
	oncancel={() => (confirmServerAction = 'none')}
/>
