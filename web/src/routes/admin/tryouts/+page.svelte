<script lang="ts">
	import { page } from '$app/state';
	import TryoutList from '#lib/components/tryout/TryoutList.svelte';
	import TryoutPage from '#lib/components/tryout/TryoutPage.svelte';

	const id = $derived(Number(page.url.searchParams.get('id')) || 0);
</script>

<svelte:head>
	<title>Tryout | Aether CBT</title>
</svelte:head>

{#if id}{#key id}<TryoutPage {id} />{/key}{:else}<TryoutList />{/if}
