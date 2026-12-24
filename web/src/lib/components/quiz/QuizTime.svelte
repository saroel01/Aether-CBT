<script lang="ts">
	import { ENTRY_SLACK, MAX_MINUTES, MIN_MINUTES, quizEnd, readMinutes } from '#lib/utils/quiz.js';
	import { formatDateTime, formatTime, localInputToRFC3339, schoolZoneLabel, toLocalDateTimeInput, type SchoolTimezone } from '#lib/utils/format.js';
	import Input from '#lib/components/ui/Input.svelte';
	import SegmentedControl from '#lib/components/ui/SegmentedControl.svelte';

	/** When a quiz starts and how long each student works. */
	interface Props {
		zone: SchoolTimezone;
		minutes: string;
		/** RFC 3339, or empty to start right away. Undefined while the form is incomplete. */
		start: string | undefined;
		disabled?: boolean;
	}

	let { zone, minutes = $bindable(), start = $bindable(), disabled = false }: Props = $props();

	let when = $state<'now' | 'later'>('now');
	let at = $state('');
	let now = $state(Date.now());

	const length = $derived(readMinutes(minutes));
	const from = $derived(when === 'now' ? now : at ? Date.parse(localInputToRFC3339(at, zone)) : NaN);
	const end = $derived(quizEnd(from, length));
	const today = $derived(toLocalDateTimeInput(new Date(now).toISOString(), zone).slice(0, 10));
	const closing = $derived.by(() => {
		if (!end) return '';
		const iso = end.toISOString();
		const text = toLocalDateTimeInput(iso, zone).slice(0, 10) === today ? 'pukul ' + formatTime(iso, zone).slice(0, 5) : formatDateTime(iso, zone);
		return `${text} ${schoolZoneLabel(zone)}`;
	});

	$effect(() => {
		start = when === 'now' ? '' : at ? localInputToRFC3339(at, zone) : undefined;
	});
	$effect(() => {
		const timer = setInterval(() => (now = Date.now()), 20_000);
		return () => clearInterval(timer);
	});
</script>

<fieldset class="grid min-w-0 gap-field" {disabled}>
	<div class="grid justify-items-start gap-[var(--field-label-gap)]">
		<span class="t-sm font-medium text-[var(--text-secondary)]">Mulai</span>
		<SegmentedControl ariaLabel="Waktu mulai" bind:value={when} options={[{ value: 'now', label: 'Sekarang' }, { value: 'later', label: 'Atur jadwal' }]} />
	</div>
	<div class="fields" class:two={when === 'later'}>
		{#if when === 'later'}
			<Input label={`Tanggal dan jam (${schoolZoneLabel(zone)})`} type="datetime-local" min={toLocalDateTimeInput(new Date(now).toISOString(), zone)} bind:value={at} required />
		{/if}
		<Input label="Lama mengerjakan (menit)" type="text" inputmode="numeric" maxlength={3} bind:value={minutes} required
			error={minutes && length === null ? `Isi antara ${MIN_MINUTES} dan ${MAX_MINUTES} menit.` : ''} />
	</div>
	{#if closing}
		<p class="t-sm text-[var(--text-secondary)]">
			Setiap siswa mendapat {length} menit sejak mulai mengerjakan. Ditutup <strong class="font-semibold text-[var(--text-primary)]">{closing}</strong>, sudah termasuk {ENTRY_SLACK} menit untuk siswa yang terlambat masuk.
		</p>
	{/if}
</fieldset>

<style>
	fieldset { grid-template-columns: minmax(0, 1fr); }
	.fields { display: grid; gap: var(--spacing-field); grid-template-columns: minmax(0, 1fr); }
	@media (min-width: 34rem) { .two { grid-template-columns: minmax(0, 1.2fr) minmax(0, 1fr); } }
</style>
