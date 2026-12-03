<script lang="ts">
	import { themeState } from '../stores/theme.svelte';
	import type { ThemePreference } from '../types';
	import SegmentedControl, { type SegmentOption } from './SegmentedControl.svelte';

	interface Props {
		iconOnly?: boolean;
		fullWidth?: boolean;
		onSelect?: (pref: ThemePreference) => void;
	}

	let { iconOnly = false, fullWidth = false, onSelect }: Props = $props();

	const options: ReadonlyArray<SegmentOption<ThemePreference>> = [
		{ value: 'light', label: 'Terang', icon: 'sun' },
		{ value: 'dark', label: 'Gelap', icon: 'moon' },
		{ value: 'system', label: 'Sistem', icon: 'monitor' }
	];

	function handleChange(next: ThemePreference): void {
		themeState.set(next);
		onSelect?.(next);
	}
</script>

<SegmentedControl
	{options}
	value={themeState.preference}
	onchange={handleChange}
	ariaLabel="Pilihan tema tampilan"
	compact
	{iconOnly}
	{fullWidth}
/>
