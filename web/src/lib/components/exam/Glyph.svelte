<script module lang="ts">
	import { ICONS } from '#lib/icons.js';

	// Short names of the question sheet; the size and line come from soal.css.
	const PATHS = {
		down: ICONS['chevron-down'], up: ICONS['chevron-up'], left: ICONS['chevron-left'], right: ICONS['chevron-right'],
		flag: ICONS.flag, checks: ICONS.checks, check: ICONS.check, x: ICONS.x,
		big: ICONS.maximize, full: ICONS.fullscreen, grip: ICONS.grip, grid: ICONS.grid,
		saved: ICONS['device-check'], off: ICONS['wifi-off'], alert: ICONS['alert-circle'],
		clock: ICONS.clock, find: ICONS.search, plus: ICONS.plus, minus: ICONS.minus
	} as const;
	export type GlyphName = keyof typeof PATHS;
</script>

<script lang="ts">
	const { name }: { name: GlyphName } = $props();
</script>

<svg class="i" viewBox="0 0 16 16" aria-hidden="true"><path d={PATHS[name]} /></svg>
