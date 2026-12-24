<script lang="ts">
	import { authState } from '#lib/stores/auth.svelte.js';
	import LoginPortal from '#lib/components/domain/LoginPortal.svelte';
	import StudentResults from '#lib/components/results/StudentResults.svelte';

	const student = $derived(authState.isAuthenticated && authState.role === 'student');
</script>

<svelte:head>
	<title>Hasil Tryout | Aether CBT</title>
</svelte:head>

{#if student}<StudentResults />{:else}<LoginPortal initialRole="results" />{/if}
