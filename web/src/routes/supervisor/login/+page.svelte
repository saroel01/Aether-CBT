<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { authState } from '#lib/stores/auth.svelte.js';
	import { portalPaths } from '#lib/utils/portal.js';

	onMount(() => {
		const signedIn = authState.isAuthenticated && authState.role === 'teacher';
		void goto(signedIn ? '/teacher' : portalPaths.teacher, { replaceState: true });
	});
</script>
