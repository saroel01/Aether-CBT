<script lang="ts">
	import { studentLoginQrUrl } from '#lib/api/client.js';
	import { toastState } from '#lib/stores/toast.svelte.js';
	import type { RoomSessionSummary } from '#lib/types/api.js';
	import { copyText } from '#lib/utils/clipboard.js';
	import { formatDateTime, formatTime, schoolZoneLabel, toLocalDateTimeInput, type SchoolTimezone } from '#lib/utils/format.js';
	import Button from '#lib/components/ui/Button.svelte';
	import Icon from '#lib/components/ui/Icon.svelte';

	/** The token of one exam, with a full-screen view for the projector. */
	interface Props {
		session: RoomSessionSummary;
		label: string;
		zone: SchoolTimezone | null;
		disabled?: boolean;
	}

	let { session, label, zone, disabled = false }: Props = $props();

	let projecting = $state(false);
	let qrFailed = $state(false);

	function sessionTime(s: RoomSessionSummary): string {
		if (!zone) return '';
		const date = (iso: string) => toLocalDateTimeInput(iso, zone ?? undefined).slice(0, 10);
		const end = date(s.waktu_mulai) === date(s.waktu_selesai)
			? formatTime(s.waktu_selesai, zone).slice(0, 5)
			: formatDateTime(s.waktu_selesai, zone);
		return formatDateTime(s.waktu_mulai, zone) + ' – ' + end + ' ' + schoolZoneLabel(zone);
	}

	async function handleCopyToken(): Promise<void> {
		if (await copyText(session.token)) toastState.success('Token ujian disalin.');
		else toastState.warning('Token tidak dapat disalin. Catat secara manual.');
	}

	function project(dialog: HTMLDialogElement) {
		dialog.showModal();
		return { destroy() { dialog.close(); } };
	}
</script>

{#if session.token}
	<section class="token-card" aria-labelledby="token-heading">
		<div class="flex items-start justify-between gap-3">
			<div class="min-w-0">
				<h2 id="token-heading" class="quiet">Token ujian</h2>
				<p class="code tabular">{session.token}</p>
			</div>
			<button type="button" class="night-button square ui-transition pressable" disabled={disabled} onclick={handleCopyToken} aria-label="Salin token ujian" title="Salin token ujian"><Icon name="copy" size={17} /></button>
		</div>
		<p class="quiet tabular mt-3 flex items-center gap-2"><Icon name="clock" size={15} />{sessionTime(session)}</p>
		<button type="button" class="night-button ui-transition pressable mt-4 w-full" disabled={disabled} onclick={() => { qrFailed = false; projecting = true; }}>
			<Icon name="maximize" size={16} /> Tampilkan token
		</button>
	</section>
{:else}
	<p class="card t-sm p-5 text-[var(--text-muted)]">Token belum tersedia</p>
{/if}

{#if projecting}
	<dialog use:project aria-label="Proyeksi token ujian" onclose={() => (projecting = false)}>
		<div class="screen">
			<div class="flex justify-end">
				<Button variant="secondary" onclick={() => (projecting = false)}>Tutup</Button>
			</div>
			{#if session.token && !disabled}
				<div class="content">
					<div>
						<h2 class="text-xl font-semibold sm:text-3xl">{label}</h2>
						<p class="tabular my-2 text-[var(--text-secondary)]">{sessionTime(session)}</p>
						<p class="mt-5 text-lg">Token ujian</p>
						<p class="token">{session.token}</p>
					</div>
					{#if qrFailed}
						<p>Kode QR tidak tersedia. Masukkan token di halaman masuk.</p>
					{:else}
						<img src={studentLoginQrUrl(session.token)} alt="Pindai untuk masuk ujian" onerror={() => (qrFailed = true)} />
					{/if}
				</div>
			{:else}
				<h2 class="my-auto text-center text-2xl">Token ujian ini belum dapat ditampilkan.</h2>
			{/if}
		</div>
	</dialog>
{/if}

<style>
	.token-card { border-radius: .875rem; padding: 1.25rem; color: var(--night-text); background: radial-gradient(130% 120% at 0% 0%, #2B4585 0%, transparent 62%), var(--night); box-shadow: var(--shadow-card); }
	.quiet { font-size: var(--text-sm); font-weight: 500; color: #BECAE6; }
	.code { font-size: 2rem; line-height: 1.2; font-weight: 600; letter-spacing: .12em; white-space: nowrap; }
	.night-button { display: inline-flex; align-items: center; justify-content: center; gap: .5rem; min-height: 2.5rem; padding-inline: 1rem; border-radius: .5rem; font-weight: 500; background: rgb(255 255 255 / 13%); }
	.night-button:hover:not(:disabled) { background: rgb(255 255 255 / 20%); }
	.night-button:disabled { opacity: .5; }
	.night-button:focus-visible { outline-color: #9DB8F5; }
	.square { width: 2.5rem; padding: 0; }

	dialog {
		inset: 0; margin: 0; padding: 0; border: 0;
		width: 100%; height: 100dvh;
		max-width: none; max-height: none;
		background: var(--bg-surface); color: var(--text-primary);
	}
	dialog::backdrop { background: var(--bg-surface); }
	.screen { min-height: 100%; display: flex; flex-direction: column; padding: clamp(.75rem, 3vw, 2rem); }
	.content {
		display: grid;
		grid-template-columns: minmax(0, 1fr) auto;
		align-items: center;
		text-align: center;
		margin: auto 3vw;
		gap: 3vw;
		padding-block: 2rem;
		overflow-wrap: anywhere;
	}
	.token { font: 750 clamp(2.5rem, 8vw, 10rem)/1.2 var(--font-sans); letter-spacing: .06em; color: var(--accent); }
	img { width: min(38vw, 65dvh); padding: 1rem; background: white; image-rendering: pixelated; }
	@media (orientation: portrait) {
		.content { grid-template-columns: minmax(0, 1fr); gap: 3rem; justify-items: center; }
		img { width: min(76vw, 42dvh); }
	}
</style>
