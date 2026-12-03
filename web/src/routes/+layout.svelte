<script lang="ts">
	import type { Snippet } from 'svelte';
	import '../app.css';
	import ToastContainer from '#lib/components/ui/ToastContainer.svelte';

	interface Props {
		children: Snippet;
	}

	let { children }: Props = $props();
</script>

{@render children()}
<ToastContainer />
