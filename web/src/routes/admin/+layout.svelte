<script lang="ts">
	import type { Snippet } from 'svelte';
	import { onMount } from 'svelte';
	import { goto, afterNavigate } from '$app/navigation';
	import { page } from '$app/state';
	import { apiUrl } from '#lib/api/client.js';
	import { authState } from '#lib/stores/auth.svelte.js';
	import { lockBodyScroll } from '#lib/utils/platform.js';
	import BrandMark from '#lib/components/ui/BrandMark.svelte';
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

	let drawer = $state<HTMLDialogElement>();
	let mobileNavOpen = $state(false);
	let showLogoutConfirm = $state(false);
	let serverOffline = $state(false);
	let date = $state(new Date());
	const calendar = new Intl.DateTimeFormat('id-ID', { weekday: 'long', day: 'numeric', month: 'long', year: 'numeric' });

	const pathname = $derived(page.url.pathname);
	const navPath = $derived(['/admin/supervisor-schedule', '/admin/staffing/attendance'].includes(pathname) ? '/admin/staffing' : pathname);
	const isPrintRoute = $derived(pathname.includes('/print-'));
	const isAdminSession = $derived(
		authState.isAuthenticated && (authState.role === 'admin' || authState.role === 'superadmin')
	);
	const isSuperadmin = $derived(authState.role === 'superadmin');

	const navGroups: NavGroup[] = [
		{
			title: '',
			items: [{ href: '/admin', label: 'Dasbor', icon: 'monitor' }]
		},
		{
			title: 'Data sekolah',
			items: [
				{ href: '/admin/school-profile', label: 'Profil sekolah', icon: 'building' },
				{ href: '/admin/mapel', label: 'Mata pelajaran', icon: 'book' },
				{ href: '/admin/classes', label: 'Kelas dan kurikulum', icon: 'layers' },
				{ href: '/admin/rooms', label: 'Ruang ujian', icon: 'building' },
				{ href: '/admin/students', label: 'Peserta ujian', icon: 'users' }
			]
		},
		{
			title: 'Persiapan',
			items: [
				{ href: '/admin/teaching', label: 'Tugas mengajar', icon: 'book' },
				{ href: '/admin/soal-packages', label: 'Paket soal', icon: 'archive' },
				{ href: '/admin/exams', label: 'Daftar ujian', icon: 'file-text' }
			]
		},
		{
			title: 'Pelaksanaan',
			items: [
				{ href: '/admin/exam-sessions', label: 'Jadwal dan gelombang', icon: 'calendar' },
				{ href: '/admin/staffing', label: 'Jadwal pengawas', icon: 'users' },
				{ href: '/admin/documents', label: 'Dokumen ujian', icon: 'file-text' }
			]
		},
		{
			title: 'Penilaian',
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
				{ href: '/admin/tenants', label: 'Daftar sekolah', icon: 'globe', superadminOnly: true }
			]
		}
	];

	const visibleGroups = $derived(navGroups.map((group) => ({
		...group,
		items: group.items.filter((item) => !item.superadminOnly || isSuperadmin)
	})));
	const currentGroup = $derived(visibleGroups.find((group) => group.items.some((item) => item.href === navPath)));
	const restricted = $derived(!isAdminSession || (pathname === '/admin/tenants' && !isSuperadmin));
	const displayName = $derived(authState.user?.full_name || authState.user?.username || 'Administrator');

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
		if (restricted && pathname !== '/admin') {
			void goto('/admin', { replaceState: true });
		}
	});

	$effect(() => {
		if (!mobileNavOpen || !drawer) return;
		drawer.showModal();
		const unlock = lockBodyScroll();
		return () => {
			drawer?.close();
			unlock();
		};
	});

	afterNavigate(() => { mobileNavOpen = false; });

	onMount(() => {
		const desktop = window.matchMedia('(min-width: 64rem)');
		const closeOnResize = () => {
			if (desktop.matches) mobileNavOpen = false;
		};
		desktop.addEventListener('change', closeOnResize);
		void checkHealth();
		const timer = setInterval(() => {
			if (!document.hidden && isAdminSession) {
				date = new Date();
				void checkHealth();
			}
		}, 30_000);
		return () => {
			clearInterval(timer);
			desktop.removeEventListener('change', closeOnResize);
		};
	});
</script>

{#snippet navigation(mobile: boolean)}
	<div class="flex h-16 shrink-0 items-center justify-between px-5">
		<a href="/admin" onclick={() => (mobileNavOpen = false)}><BrandMark /></a>
		{#if mobile}
			<button type="button" class="icon-action" aria-label="Tutup menu" onclick={() => (mobileNavOpen = false)}>
				<Icon name="x" size={21} />
			</button>
		{/if}
	</div>
	<nav aria-label="Navigasi administrator" class="min-h-0 flex-1 overflow-y-auto px-3 pb-5">
		{#each visibleGroups as group (group.title)}
			{#if group.title}
				<h2 class="nav-title">{group.title}</h2>
			{/if}
			{#each group.items as item (item.href)}
				<a href={item.href} aria-current={navPath === item.href ? 'page' : undefined}
					onclick={() => (mobileNavOpen = false)} class="route ui-transition">
					<Icon name={item.icon} size={17} />
					{item.label}
				</a>
			{/each}
		{/each}
	</nav>
	<div class="flex shrink-0 items-center gap-3 border-t border-[var(--border-default)] px-4 py-3">
		<a href="/admin/settings" class="flex min-w-0 flex-1 items-center gap-3" onclick={() => (mobileNavOpen = false)}>
			<span class="grid size-9 shrink-0 place-items-center rounded-lg bg-[var(--bg-subtle)] font-semibold" aria-hidden="true">{displayName.slice(0, 1).toUpperCase()}</span>
			<div class="min-w-0">
				<p class="t-sm truncate font-semibold">{displayName}</p>
				<p class="t-sm text-[var(--text-muted)]">{isSuperadmin ? 'Superadmin' : 'Admin sekolah'}</p>
			</div>
		</a>
		<button type="button" title="Keluar" aria-label="Keluar" class="icon-action" onclick={() => {
			mobileNavOpen = false;
			showLogoutConfirm = true;
		}}><Icon name="logout" /></button>
	</div>
{/snippet}

{#if restricted}
	{#if pathname === '/admin'}
		{@render children()}
	{/if}
{:else if isPrintRoute}
	{@render children()}
{:else}
	<a class="skip" href="#admin-content">Ke isi halaman</a>
	<div class="flex min-h-dvh text-[var(--text-primary)]">
		<aside class="no-print sticky top-0 hidden h-dvh w-64 shrink-0 flex-col border-r border-[var(--border-default)] bg-[var(--bg-surface)] lg:flex">
			{@render navigation(false)}
		</aside>
		<dialog bind:this={drawer} aria-label="Menu navigasi" onclose={() => (mobileNavOpen = false)}
			onclick={(event) => { if (event.target === drawer) mobileNavOpen = false; }}>
			<div class="flex h-full flex-col">{@render navigation(true)}</div>
		</dialog>
		<div class="min-w-0 flex-1">
			<header class="no-print sticky top-0 z-20 border-b border-[var(--border-default)] bg-[var(--bg-surface)]">
				<div class="mx-auto flex h-16 max-w-[86rem] items-center justify-between gap-2 px-3 sm:px-8">
					<div class="flex items-center gap-2 lg:hidden">
						<button type="button" class="icon-action" aria-label="Buka menu navigasi" aria-expanded={mobileNavOpen}
							onclick={() => (mobileNavOpen = true)}><Icon name="menu" size={21} /></button>
						<BrandMark size="sm" />
					</div>
					<div class="t-sm hidden items-center gap-3 text-[var(--text-muted)] lg:flex">
						<a class="hover:underline" href="/admin">Administrasi</a>
						<span aria-hidden="true">/</span>
						<span class="font-medium text-[var(--text-primary)]">{currentGroup?.title || 'Dasbor'}</span>
					</div>
					<div class="flex items-center gap-5">
						<span class="t-sm hidden text-[var(--text-secondary)] md:inline">{calendar.format(date)}</span>
						<ThemeToggle iconOnly />
					</div>
				</div>
			</header>
			{#if serverOffline}
				<div role="status" class="no-print flex items-center gap-2 bg-[var(--status-danger-soft)] px-6 py-2.5 text-[var(--status-danger)]">
					<Icon name="wifi-off" size={16} />
					<p class="t-sm font-medium">Koneksi ke server terputus. Mencoba menghubungkan kembali.</p>
				</div>
			{/if}
			<main id="admin-content" tabindex="-1" class="mx-auto max-w-[86rem] px-4 py-6 sm:px-8 sm:py-8">
				{@render children()}
			</main>
		</div>
	</div>
	<ConfirmDialog bind:open={showLogoutConfirm} title="Keluar dari panel administrasi?"
		message="Anda perlu masuk lagi untuk mengelola ujian." confirmLabel="Keluar" variant="primary" onconfirm={handleLogout} />
{/if}

<style>
	.skip { position: fixed; z-index: 80; left: 1rem; top: -6rem; padding: .75rem; background: var(--bg-surface); }
	.skip:focus { top: 1rem; }
	dialog {
		position: fixed;
		inset: 0 auto 0 0;
		margin: 0;
		width: min(20rem, 92vw);
		height: 100dvh;
		max-height: none;
		border: 0;
		color: var(--text-primary);
		background: var(--bg-surface);
	}
	dialog::backdrop { background: rgb(8 26 43 / 55%); }
	.nav-title {
		padding: 1.1rem .8rem .3rem;
		color: var(--text-muted);
		font: 620 .72rem/1.4 var(--font-sans);
		letter-spacing: .075em;
		text-transform: uppercase;
	}
	.icon-action, .route {
		display: flex;
		align-items: center;
		border-radius: .48rem;
		color: var(--text-secondary);
	}
	.route { gap: .75rem; padding: .5rem .8rem; min-height: 2.55rem; font-size: .875rem; font-weight: 500; }
	.icon-action { justify-content: center; width: 2.65rem; height: 2.65rem; }
	.icon-action:hover, .route:hover { background: var(--bg-subtle); }
	.route[aria-current] { background: var(--accent-soft); color: var(--accent); font-weight: 650; }
	.route[aria-current]::after { content: ''; margin-left: auto; height: 1rem; width: 3px; background: currentColor; border-radius: 2px; }
	main { scroll-margin-top: 4rem; overflow-wrap: anywhere; }
	main :global(button), main :global(a), main :global(input) { scroll-margin-block-start: 5rem; }
	main :global(form), main :global(section), main :global(form > div) { min-width: 0; }
	main :global(label:has(input[type=file]:focus-visible)) { outline: 2px solid var(--accent); outline-offset: 2px; }
	@media (max-height: 25rem) { header { position: static; } }
	@media (max-width: 40rem) {
		main :global(form.p-5), main :global(form.p-6) { padding: 1rem; }
	}
</style>
