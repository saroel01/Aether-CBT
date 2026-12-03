<script lang="ts">
	import type { Snippet } from 'svelte';
	import { onDestroy, onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { apiUrl } from '#lib/api/client.js';
	import { authState } from '#lib/stores/auth.svelte.js';
	import { lockBodyScroll } from '#lib/utils/platform.js';
	import BrandMark from '#lib/components/ui/BrandMark.svelte';
	import Button from '#lib/components/ui/Button.svelte';
	import ConfirmDialog from '#lib/components/ui/ConfirmDialog.svelte';
	import Icon, { type IconName } from '#lib/components/ui/Icon.svelte';
	import ThemeToggle from '#lib/components/ui/ThemeToggle.svelte';

	interface Props {
		children: Snippet;
	}

	interface NavItem {
		href: string;
		label: string;
		icon: IconName;
		superadminOnly?: boolean;
	}

	interface NavGroup {
		title: string;
		items: NavItem[];
	}

	let { children }: Props = $props();

	let mobileNavOpen = $state(false);
	let showLogoutConfirm = $state(false);
	let serverOffline = $state(false);
	let healthTimer: ReturnType<typeof setInterval> | null = null;

	const pathname = $derived(page.url.pathname);
	const isPrintRoute = $derived(pathname.includes('/print-'));
	const isAdminSession = $derived(
		authState.isAuthenticated && (authState.role === 'admin' || authState.role === 'superadmin')
	);
	const isSuperadmin = $derived(authState.role === 'superadmin');

	const navGroups: NavGroup[] = [
		{
			title: 'Ringkasan',
			items: [{ href: '/admin', label: 'Dasbor', icon: 'monitor' }]
		},
		{
			title: 'Master data',
			items: [
				{ href: '/admin/mapel', label: 'Mata pelajaran', icon: 'book' },
				{ href: '/admin/classes', label: 'Kelas dan kurikulum', icon: 'layers' },
				{ href: '/admin/rooms', label: 'Ruang dan pengawas', icon: 'building' },
				{ href: '/admin/students', label: 'Peserta ujian', icon: 'users' }
			]
		},
		{
			title: 'Operasional ujian',
			items: [
				{ href: '/admin/soal-packages', label: 'Paket soal', icon: 'archive' },
				{ href: '/admin/exams', label: 'Definisi ujian', icon: 'file-text' },
				{ href: '/admin/exam-sessions', label: 'Jadwal dan gelombang', icon: 'calendar' }
			]
		},
		{
			title: 'Hasil dan penilaian',
			items: [
				{ href: '/admin/results', label: 'Hasil ujian', icon: 'file-text' },
				{ href: '/admin/results/essays', label: 'Koreksi esai', icon: 'edit' },
				{ href: '/admin/results/analysis', label: 'Analisis butir soal', icon: 'bar-chart' }
			]
		},
		{
			title: 'Sistem',
			items: [
				{ href: '/admin/settings', label: 'Pengaturan dan akun', icon: 'settings' },
				{ href: '/admin/tenants', label: 'Manajemen tenant', icon: 'globe', superadminOnly: true }
			]
		}
	];

	function isActive(href: string): boolean {
		if (href === '/admin' || href === '/admin/results') return pathname === href;
		return pathname === href || pathname.startsWith(`${href}/`);
	}

	async function checkHealth(): Promise<void> {
		try {
			const res = await fetch(apiUrl('/health'), { cache: 'no-store' });
			serverOffline = !res.ok;
		} catch {
			serverOffline = true;
		}
	}

	async function handleLogout(): Promise<void> {
		showLogoutConfirm = false;
		authState.logout();
		await goto('/admin', { replaceState: true });
	}

	$effect(() => {
		if (!isAdminSession && pathname !== '/admin') {
			void goto('/admin', { replaceState: true });
		}
	});

	$effect(() => {
		if (!mobileNavOpen) return;
		const unlock = lockBodyScroll();
		return () => unlock();
	});

	onMount(() => {
		void checkHealth();
		healthTimer = setInterval(() => {
			if (!document.hidden && isAdminSession) {
				void checkHealth();
			}
		}, 30_000);
	});

	onDestroy(() => {
		if (healthTimer) clearInterval(healthTimer);
	});
</script>

{#if isPrintRoute}
	<!-- Print routes render outside flex shell so Firefox/Safari never clip multi-page printouts -->
	{@render children()}
{:else if !isAdminSession}
	{@render children()}
{:else}
	<div class="flex min-h-dvh bg-[var(--bg-canvas)] text-[var(--text-primary)]">
		<!-- Desktop Sidebar -->
		<aside class="no-print hidden w-64 shrink-0 flex-col border-r border-[var(--border-default)] bg-[var(--bg-surface)] lg:flex">
			<div class="flex h-16 items-center border-b border-[var(--border-default)] px-5">
				<a href="/admin" class="no-underline">
					<BrandMark size="sm" />
				</a>
			</div>

			<nav aria-label="Navigasi administrator" class="flex-1 overflow-y-auto px-3 py-4">
				{#each navGroups as group (group.title)}
					{@const visibleItems = group.items.filter((i) => !i.superadminOnly || isSuperadmin)}
					{#if visibleItems.length > 0}
						<div class="mb-5">
							<p class="t-sm px-3 pb-1.5 font-medium text-[var(--text-muted)]">{group.title}</p>
							<div class="flex flex-col gap-0.5">
								{#each visibleItems as item (item.href)}
									{@const active = isActive(item.href)}
									<a
										href={item.href}
										class="ui-transition flex items-center gap-2.5 rounded-lg px-3 py-2 t-sm font-medium no-underline {active
											? 'bg-[var(--accent-soft)] text-[var(--accent)]'
											: 'text-[var(--text-secondary)] hover:bg-[var(--bg-subtle)] hover:text-[var(--text-primary)]'}"
									>
										<Icon name={item.icon} size={17} />
										<span>{item.label}</span>
									</a>
								{/each}
							</div>
						</div>
					{/if}
				{/each}
			</nav>

			<div class="border-t border-[var(--border-default)] p-4">
				<p class="t-sm truncate font-medium text-[var(--text-primary)]">
					{authState.user?.full_name || authState.user?.username || 'Administrator'}
				</p>
				<p class="t-sm text-[var(--text-muted)]">
					{isSuperadmin ? 'Superadmin' : 'Admin sekolah'}
				</p>
				<div class="mt-3">
					<Button variant="secondary" size="sm" fullWidth onclick={() => (showLogoutConfirm = true)}>
						<Icon name="logout" size={15} />
						<span>Keluar</span>
					</Button>
				</div>
			</div>
		</aside>

		<!-- Mobile Drawer -->
		{#if mobileNavOpen}
			<div class="no-print fixed inset-0 z-50 flex lg:hidden" role="dialog" aria-modal="true" aria-label="Menu navigasi">
				<button
					type="button"
					tabindex="-1"
					aria-label="Tutup menu"
					onclick={() => (mobileNavOpen = false)}
					class="fixed inset-0 bg-black/50"
				></button>
				<aside class="relative z-10 flex w-72 max-w-[85vw] flex-col bg-[var(--bg-surface)] shadow-[var(--shadow-overlay)]">
					<div class="flex h-16 items-center justify-between border-b border-[var(--border-default)] px-5">
						<BrandMark size="sm" />
						<button
							type="button"
							aria-label="Tutup menu"
							onclick={() => (mobileNavOpen = false)}
							class="inline-flex h-8 w-8 items-center justify-center rounded-md text-[var(--text-muted)] hover:bg-[var(--bg-subtle)]"
						>
							<Icon name="x" size={18} />
						</button>
					</div>
					<nav class="flex-1 overflow-y-auto px-3 py-4">
						{#each navGroups as group (group.title)}
							{@const visibleItems = group.items.filter((i) => !i.superadminOnly || isSuperadmin)}
							{#if visibleItems.length > 0}
								<div class="mb-5">
									<p class="t-sm px-3 pb-1.5 font-medium text-[var(--text-muted)]">{group.title}</p>
									<div class="flex flex-col gap-0.5">
										{#each visibleItems as item (item.href)}
											{@const active = isActive(item.href)}
											<a
												href={item.href}
												onclick={() => (mobileNavOpen = false)}
												class="ui-transition flex items-center gap-2.5 rounded-lg px-3 py-2 t-sm font-medium no-underline {active
													? 'bg-[var(--accent-soft)] text-[var(--accent)]'
													: 'text-[var(--text-secondary)] hover:bg-[var(--bg-subtle)] hover:text-[var(--text-primary)]'}"
											>
												<Icon name={item.icon} size={17} />
												<span>{item.label}</span>
											</a>
										{/each}
									</div>
								</div>
							{/if}
						{/each}
					</nav>
					<div class="border-t border-[var(--border-default)] p-4">
						<Button variant="secondary" size="sm" fullWidth onclick={() => { mobileNavOpen = false; showLogoutConfirm = true; }}>
							<Icon name="logout" size={15} />
							<span>Keluar</span>
						</Button>
					</div>
				</aside>
			</div>
		{/if}

		<!-- Main content shell -->
		<div class="flex min-w-0 flex-1 flex-col">
			<header class="no-print sticky top-0 z-20 flex h-16 items-center justify-between gap-4 border-b border-[var(--border-default)] bg-[var(--bg-surface)] px-4 sm:px-8">
				<div class="flex items-center gap-3">
					<button
						type="button"
						aria-label="Buka menu navigasi"
						onclick={() => (mobileNavOpen = true)}
						class="inline-flex h-9 w-9 items-center justify-center rounded-lg border border-[var(--border-default)] text-[var(--text-primary)] lg:hidden"
					>
						<Icon name="menu" size={18} />
					</button>
					<div class="lg:hidden">
						<BrandMark size="sm" />
					</div>
					<span class="t-sm hidden text-[var(--text-muted)] lg:inline">
						Panel administrasi
					</span>
				</div>

				<div class="flex items-center gap-3">
					<div class="sm:hidden">
						<ThemeToggle iconOnly />
					</div>
					<div class="hidden sm:block">
						<ThemeToggle />
					</div>
				</div>
			</header>

			{#if serverOffline}
				<div class="no-print flex items-center gap-2.5 border-b border-[var(--status-danger)]/35 bg-[var(--status-danger-soft)] px-6 py-2.5 text-[var(--status-danger)]">
					<Icon name="wifi-off" size={16} />
					<p class="t-sm font-medium">Koneksi ke server Aether CBT terputus. Memeriksa ulang secara berkala.</p>
				</div>
			{/if}

			<main class="mx-auto w-full max-w-6xl flex-1 px-4 py-6 sm:px-8 sm:py-8">
				{@render children()}
			</main>
		</div>
	</div>

	<ConfirmDialog
		bind:open={showLogoutConfirm}
		title="Keluar dari panel administrasi?"
		message="Sesi masuk Anda akan diakhiri pada perangkat ini."
		confirmLabel="Keluar"
		variant="primary"
		onconfirm={handleLogout}
	/>
{/if}
