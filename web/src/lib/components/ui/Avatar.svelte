<script lang="ts">
	interface Props {
		name: string;
		size?: 'sm' | 'md';
	}

	let { name, size = 'md' }: Props = $props();

	const initials = $derived(
		name.trim().split(/\s+/).filter((part) => /^\p{L}/u.test(part)).slice(0, 2).map((part) => part.charAt(0).toUpperCase()).join('') || '?'
	);
	const tint = $derived([...name].reduce((sum, char) => sum + (char.codePointAt(0) ?? 0), 0) % 4);
</script>

<span class="avatar tint-{tint} {size}" aria-hidden="true">{initials}</span>

<style>
	.avatar { display: inline-grid; place-items: center; flex-shrink: 0; border-radius: 50%; font-weight: 600; letter-spacing: .01em; }
	.md { width: 2.25rem; height: 2.25rem; font-size: .78rem; }
	.sm { width: 1.875rem; height: 1.875rem; font-size: .7rem; }
	.tint-0 { background: #DEE7FA; color: #26427F; }
	.tint-1 { background: #DCEEF0; color: #1D5560; }
	.tint-2 { background: #E8E4F6; color: #4B3F86; }
	.tint-3 { background: #E3E8F0; color: #3A475F; }
	:global(:root[data-theme='dark']) .tint-0 { background: #22335C; color: #C0D2FA; }
	:global(:root[data-theme='dark']) .tint-1 { background: #1B3B43; color: #AFDDE4; }
	:global(:root[data-theme='dark']) .tint-2 { background: #322C57; color: #D0C8F4; }
	:global(:root[data-theme='dark']) .tint-3 { background: #2A354B; color: #C9D3E5; }
</style>
