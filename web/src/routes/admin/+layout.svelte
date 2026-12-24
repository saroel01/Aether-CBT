<script lang="ts">
	import type { Snippet } from 'svelte';
	import { onMount } from 'svelte';
	import { goto, afterNavigate } from '$app/navigation';
	import { page } from '$app/state';
	import { apiUrl } from '#lib/api/client.js';
	import { authState } from '#lib/stores/auth.svelte.js';
	import { lockBodyScroll } from '#lib/utils/platform.js';
	import AccountMenu from '#lib/components/ui/AccountMenu.svelte';
	import BrandMark from '#lib/components/ui/BrandMark.svelte';
	import ConfirmDialog from '#lib/components/ui/ConfirmDialog.svelte';
	import Icon, { type IconName } from '#lib/components/ui/Icon.svelte';

	interface Props {
		children: Snippet;
	}

	interface NavChild {
		href: string;
		label: string;
		superadminOnly?: boolean;
	}

	interface NavSection {
		label: string;
		icon: IconName;
		items: NavChild[];
	}

	let { children }: Props = $props();

	let drawer = $state<HTMLDialogElement>();
	let mobileNavOpen = $state(false);
	let showLogoutConfirm = $state(false);
	let serverOffline = $state(false);
	let date = $state(new Date());
	const calendar = new Intl.DateTimeFormat('id-ID', { weekday: 'long', day: 'numeric', month: 'long', year: 'numeric' });

	const pathname = $derived(page.url.pathname);
	const navPath = $derived(['/admin/supervisor-schedule', '/admin/staffing/attendance'].includes(pathname) ? '/admin/staffing'
		: pathname.startsWith('/admin/tryouts/') ? '/admin/tryouts' : pathname);
	const isPrintRoute = $derived(pathname.includes('/print-'));
	const isAdminSession = $derived(
		authState.isAuthenticated && (authState.role === 'admin' || authState.role === 'superadmin')
	);
	const isSuperadmin = $derived(authState.role === 'superadmin');

	// The first item is where the section opens.
	const sections: ReadonlyArray<NavSection> = [
		{ label: 'Beranda', icon: 'home', items: [{ href: '/admin', label: 'Beranda' }] },
		{
			label: 'Ujian', icon: 'calendar',
			items: [
				{ href: '/admin/exam-sessions', label: 'Jadwal ujian' },
				{ href: '/admin/tryouts', label: 'Tryout' },
				{ href: '/admin/makeup', label: 'Ujian susulan' },
				{ href: '/admin/exams', label: 'Daftar ujian' },
				{ href: '/admin/soal-packages', label: 'Soal' },
				{ href: '/admin/documents', label: 'Dokumen ujian' }
			]
		},
		{ label: 'Siswa', icon: 'users', items: [{ href: '/admin/students', label: 'Siswa' }] },
		{
			label: 'Guru', icon: 'book',
			items: [
				{ href: '/admin/teaching', label: 'Tugas mengajar' },
				{ href: '/admin/staffing', label: 'Jadwal pengawas' }
			]
		},
		{
			label: 'Nilai', icon: 'bar-chart',
			items: [
				{ href: '/admin/results', label: 'Rekap nilai' },
				{ href: '/admin/results/essays', label: 'Koreksi esai' },
				{ href: '/admin/results/analysis', label: 'Analisis soal' }
			]
		},
		{
			label: 'Sekolah', icon: 'school',
			items: [
				{ href: '/admin/school-profile', label: 'Profil sekolah' },
				{ href: '/admin/mapel', label: 'Mata pelajaran' },
				{ href: '/admin/classes', label: 'Kelas' },
				{ href: '/admin/rooms', label: 'Ruang' },
				{ href: '/admin/settings', label: 'Pengaturan' },
				{ href: '/admin/tenants', label: 'Daftar sekolah', superadminOnly: true }
			]
		}
	];

	const visibleSections = $derived(sections.map((section) => ({
		...section,
		items: section.items.filter((item) => !item.superadminOnly || isSuperadmin)
	})));
	const currentSection = $derived(visibleSections.find((section) => section.items.some((item) => item.href === navPath)));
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
		<a href="/admin" class="rounded-lg" onclick={() => (mobileNavOpen = false)}><BrandMark onNight /></a>
		{#if mobile}
			<button type="button" class="close" aria-label="Tutup menu" onclick={() => (mobileNavOpen = false)}>
				<Icon name="x" size={20} />
			</button>
		{/if}
	</div>
	<nav aria-label="Menu utama" class="min-h-0 flex-1 overflow-y-auto px-3 py-3">
		{#each visibleSections as section (section.label)}
			{@const open = currentSection?.label === section.label}
			{@const single = section.items.length === 1}
			<a href={section.items[0]?.href} class="route" class:open
				aria-current={single && open ? 'page' : undefined} onclick={() => (mobileNavOpen = false)}>
				<Icon name={section.icon} size={18} />
				{section.label}
				{#if !single}<Icon name="chevron-down" size={15} class={'ml-auto opacity-60 ' + (open ? '' : '-rotate-90')} />{/if}
			</a>
			{#if open && !single}
				<div class="children" role="group" aria-label={section.label}>
					{#each section.items as item (item.href)}
						<a href={item.href} class="child" aria-current={navPath === item.href ? 'page' : undefined}
							onclick={() => (mobileNavOpen = false)}>{item.label}</a>
					{/each}
				</div>
			{/if}
		{/each}
	</nav>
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
		<aside class="no-print sticky top-0 hidden h-dvh w-60 shrink-0 flex-col bg-[var(--night)] lg:flex">
			{@render navigation(false)}
		</aside>
		<dialog bind:this={drawer} aria-label="Menu navigasi" onclose={() => (mobileNavOpen = false)}
			onclick={(event) => { if (event.target === drawer) mobileNavOpen = false; }}>
			<div class="flex h-full flex-col">{@render navigation(true)}</div>
		</dialog>
		<div class="min-w-0 flex-1">
			<header class="no-print sticky top-0 z-20 border-b border-[var(--border-default)] bg-[var(--bg-surface)]">
				<div class="mx-auto flex h-14 max-w-[82rem] items-center justify-between gap-2 px-3 sm:px-8">
					<div class="flex items-center gap-2 lg:hidden">
						<button type="button" class="icon-action" aria-label="Buka menu navigasi" aria-expanded={mobileNavOpen}
							onclick={() => (mobileNavOpen = true)}><Icon name="menu" size={21} /></button>
						<BrandMark size="sm" />
					</div>
					<span class="t-sm hidden text-[var(--text-muted)] lg:inline">{calendar.format(date)}</span>
					<AccountMenu name={displayName}
						actions={[{ label: 'Pengaturan akun', icon: 'settings', onselect: () => void goto('/admin/settings') }]}
						onlogout={() => (showLogoutConfirm = true)} />
				</div>
			</header>
			{#if serverOffline}
				<div role="status" class="no-print flex items-center gap-2 bg-[var(--status-danger-soft)] px-6 py-2.5 text-[var(--status-danger)]">
					<Icon name="wifi-off" size={16} />
					<p class="t-sm font-medium">Koneksi ke server terputus. Mencoba menghubungkan kembali.</p>
				</div>
			{/if}
			<main id="admin-content" tabindex="-1" class="mx-auto max-w-[82rem] px-4 py-6 sm:px-8 sm:py-8">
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
		color: var(--night-text);
		background: var(--night);
	}
	dialog::backdrop { background: rgb(8 26 43 / 55%); }
	.icon-action, .close { display: grid; place-items: center; width: 2.75rem; height: 2.75rem; border-radius: .5rem; color: var(--text-secondary); }
	.close { color: var(--night-muted); }
	.icon-action:hover { background: var(--bg-subtle); }
	.route, .child { display: flex; align-items: center; border-radius: .5rem; font-size: .875rem; font-weight: 500; color: var(--night-muted); transition: color var(--dur-fast) var(--ease-out), background-color var(--dur-fast) var(--ease-out); }
	.route { gap: .75rem; min-height: 2.5rem; padding: .375rem .75rem; margin-bottom: .125rem; }
	.child { min-height: 2.125rem; padding: .25rem .75rem; }
	.children { display: grid; gap: .125rem; margin: .125rem 0 .625rem 1.3rem; padding-left: .8rem; border-left: 1px solid var(--night-line); }
	.route:hover, .child:hover { color: var(--night-text); background: rgb(255 255 255 / 5%); }
	.route.open { color: #fff; font-weight: 600; }
	.route[aria-current], .child[aria-current] { color: #fff; font-weight: 600; background: rgb(255 255 255 / 11%); }
	aside a:focus-visible, dialog a:focus-visible, .close:focus-visible { outline-color: #9DB8F5; outline-offset: -2px; }
	@media (pointer: coarse) { .route, .child { min-height: 2.75rem; } }
	main { scroll-margin-top: 4rem; overflow-wrap: anywhere; }
	main :global(button), main :global(a), main :global(input) { scroll-margin-block-start: 5rem; }
	main :global(form), main :global(section), main :global(form > div) { min-width: 0; }
	main :global(label:has(input[type=file]:focus-visible)) { outline: 2px solid var(--accent); outline-offset: 2px; }
	@media (max-height: 25rem) { header { position: static; } }
	@media (max-width: 40rem) {
		main :global(form.p-5), main :global(form.p-6) { padding: 1rem; }
	}
</style>
