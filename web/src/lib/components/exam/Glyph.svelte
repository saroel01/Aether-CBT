<script module lang="ts">
	// Line icons of the question sheet, on the same 24-unit grid as ui/Icon.
	const PATHS = {
		down: 'm6 9 6 6 6-6', up: 'm6 15 6-6 6 6', left: 'm15 18-6-6 6-6', right: 'm9 18 6-6-6-6',
		flag: 'M5 21V4h13l-2.5 4.5L18 13H5', checks: 'M4 4h16v16H4ZM8 12.5l3 3 5.5-6.5', check: 'm5 12.5 4.5 4.5L19 7.5', x: 'M6 6l12 12M18 6 6 18',
		big: 'M14 4h6v6M20 4l-7 7M10 20H4v-6M4 20l7-7', grip: 'M5 9h14M5 15h14',
		grid: 'M4 4h6v6H4ZM14 4h6v6h-6ZM4 14h6v6H4ZM14 14h6v6h-6Z',
		cloud: 'M7 18a4.5 4.5 0 0 1-.6-8.96A6 6 0 0 1 18 10.5a3.8 3.8 0 0 1-.5 7.5ZM9.5 13.5l2 2 3.5-3.5',
		off: 'M3 3l18 18M8.5 6.3A6 6 0 0 1 18 10.5a3.8 3.8 0 0 1 2.3 6.3M6.4 9A4.5 4.5 0 0 0 7 18h10',
		clock: 'M12 7v5l3 2M12 3a9 9 0 1 1 0 18 9 9 0 0 1 0-18Z', find: 'M11 4a7 7 0 1 1 0 14 7 7 0 0 1 0-14ZM20 20l-4-4',
		plus: 'M12 5v14M5 12h14', minus: 'M5 12h14', full: 'M4 9V4h5M20 9V4h-5M4 15v5h5M20 15v5h-5',
		alert: 'M12 8v5M12 16.5v.01M12 3a9 9 0 1 1 0 18 9 9 0 0 1 0-18Z'
	} as const;
	export type GlyphName = keyof typeof PATHS;
</script>

<script lang="ts">
	const { name }: { name: GlyphName } = $props();
</script>

<svg class="i" viewBox="0 0 24 24" aria-hidden="true"><path d={PATHS[name]} /></svg>
