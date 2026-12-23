<script lang="ts">
	import { themeState, type ThemePreference } from '#lib/stores/theme.svelte.js';
	import SegmentedControl, { type SegmentOption } from './SegmentedControl.svelte';

	interface Props {
		iconOnly?: boolean;
	}

	let { iconOnly = false }: Props = $props();

	const options: ReadonlyArray<SegmentOption<ThemePreference>> = [
		{ value: 'light', label: 'Terang', icon: 'sun' },
		{ value: 'dark', label: 'Gelap', icon: 'moon' },
		{ value: 'system', label: 'Ikuti perangkat', icon: 'monitor' }
	];
</script>

<SegmentedControl
	{options}
	value={themeState.preference}
	onchange={(next) => themeState.set(next)}
	ariaLabel="Pilihan tema tampilan"
	compact
	{iconOnly}
/>
