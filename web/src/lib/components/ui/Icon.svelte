<script module lang="ts">
	import { ICONS, type IconName } from '#lib/icons.js';
	export type { IconName };
</script>

<script lang="ts">
	interface Props {
		name: IconName;
		size?: number;
		class?: string;
	}

	let { name, size = 18, class: className = '' }: Props = $props();
</script>

<!-- Lines stay 1.5px thick when an icon is drawn larger than its 16px grid. -->
<svg
	width={size}
	height={size}
	viewBox="0 0 16 16"
	fill="none"
	stroke="currentColor"
	stroke-width={size > 16 ? 24 / size : 1.5}
	stroke-linecap="round"
	stroke-linejoin="round"
	class={className}
	aria-hidden="true"
>
	<path d={ICONS[name]} />
</svg>
