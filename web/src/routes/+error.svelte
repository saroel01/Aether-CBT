<script lang="ts">
	import { page } from '$app/state';
	import BrandMark from '#lib/components/ui/BrandMark.svelte';
	import LinkButton from '#lib/components/ui/LinkButton.svelte';
	import ThemeToggle from '#lib/components/ui/ThemeToggle.svelte';

	const status = $derived(page.status);
	const message = $derived(
		status === 404
			? 'Alamat yang dibuka salah atau sudah tidak ada.'
			: status === 403
				? 'Halaman ini bukan untuk akun Anda.'
				: 'Muat ulang halaman ini sebentar lagi.'
	);

	const title = $derived(
		status === 404
			? 'Halaman tidak ditemukan'
			: status === 403
				? 'Akses tidak diizinkan'
				: status >= 500
					? 'Server sedang mengalami gangguan'
					: 'Terjadi kendala saat memuat halaman'
	);
</script>

<svelte:head>
	<title>{status} | Aether CBT</title>
</svelte:head>

<div class="flex min-h-dvh flex-col bg-[var(--bg-canvas)] text-[var(--text-primary)]">
	<header class="border-b border-[var(--border-default)] bg-[var(--bg-surface)]">
		<div class="mx-auto flex h-16 max-w-5xl items-center justify-between px-6">
			<a href="/" class="no-underline">
				<BrandMark size="sm" />
			</a>
			<ThemeToggle iconOnly />
		</div>
	</header>

	<main class="mx-auto flex w-full max-w-xl flex-1 flex-col justify-center px-6 py-16">
		<h1 class="font-display text-3xl font-bold tracking-tight text-[var(--text-primary)]">
			{title}
		</h1>
		<p class="t-body prose-measure mt-3 text-[var(--text-secondary)]">
			{message} Jika Anda sedang mengikuti ujian, jawaban yang sudah dikirim tetap aman tersimpan di server.
		</p>
		<div class="mt-8 flex flex-wrap items-center gap-3">
			<LinkButton href="/" variant="primary">Kembali ke beranda</LinkButton>
		</div>
	</main>
</div>
