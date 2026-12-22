<script lang="ts">
	import { subjectHue, subjectShort } from '#lib/utils/subject.js';

	let { name }: { name: string } = $props();
</script>

<span class="subject-tint mark" style:--hue={subjectHue(name)} aria-hidden="true">{subjectShort(name)}</span>

<style>
	.mark { display: inline-grid; place-items: center; flex-shrink: 0; width: 2.375rem; height: 2.375rem; border-radius: .625rem; font-size: .75rem; font-weight: 600; letter-spacing: -.01em; }
</style>
