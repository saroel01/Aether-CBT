<script lang="ts">
 import DocumentHub from '#lib/components/documents/DocumentHub.svelte';
 import ThemeToggle from '#lib/components/ui/ThemeToggle.svelte';
 import BrandMark from '#lib/components/ui/BrandMark.svelte';
</script>

<header class="border-b border-[var(--border-default)] bg-[var(--bg-surface)]">
 <div class="mx-auto flex min-h-16 max-w-6xl items-center justify-between px-4 sm:px-8">
  <BrandMark size="sm" />
  <ThemeToggle iconOnly />
 </div>
</header>
<main class="mx-auto max-w-6xl px-4 py-5 sm:px-8 sm:py-8">
 <DocumentHub supervisor />
</main>
