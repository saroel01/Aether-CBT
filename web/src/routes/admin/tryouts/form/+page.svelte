<script lang="ts">
	import { page } from '$app/state';
	import TryoutForm from '#lib/components/tryout/TryoutForm.svelte';

	const id = $derived(Number(page.url.searchParams.get('id')) || 0);
</script>

<svelte:head>
	<title>{id ? 'Ubah tryout' : 'Buat tryout'} | Aether CBT</title>
</svelte:head>

{#key id}<TryoutForm {id} />{/key}
