<script lang="ts">
	import { onDestroy } from 'svelte';
	import type { Media } from '#lib/exam/sheet.js';
	import type { QuestionFiles } from '#lib/exam/files.svelte.js';
	import Glyph from './Glyph.svelte';

	interface Props {
		media: Media;
		files: QuestionFiles;
		/** Tells this recording from the same file in another question. */
		place: string;
		/** Limits do not count on the teacher's screen. */
		free?: boolean;
	}
	const { media: m, files, place, free = false }: Props = $props();

	const word = $derived(m.kind === 'audio' ? 'suara' : 'video');
	const url = $derived(files.url(m.file));
	const from = $derived(m.start ?? 0);
	/** The browser's own controls cannot count plays, keep a student in place or play a part. */
	const own = $derived(!!m.plays || !!m.fixed || !!m.start || !!m.end);
	const key = $derived(place + ':' + m.file);
	const played = $derived(files.played(key));
	const left = $derived(m.plays && !free ? Math.max(0, m.plays - played.times) : undefined);

	let el = $state<HTMLMediaElement>();
	let now = $state(0);
	let length = $state(0);
	let running = $state(false);
	let refused = $state(false);
	const to = $derived(m.end || length);
	const spent = $derived(left === 0 && played.at === 0 && !running);
	const cue = $derived(m.cues?.find(c => now >= c.start && now < c.end)?.text);
	const clock = (s: number): string => `${Math.floor(Math.max(0, s) / 60)}:${String(Math.floor(Math.max(0, s)) % 60).padStart(2, '0')}`;

	function ready(): void {
		if (!el) return;
		length = Number.isFinite(el.duration) ? el.duration : 0;
		el.volume = Math.min(1, (m.volume ?? 100) / 100);
		if (own) el.currentTime = now = !free && played.at > from ? played.at : from;
	}
	async function toggle(): Promise<void> {
		if (!el) return;
		if (running) { el.pause(); return; }
		const fresh = now <= from + 0.05;
		if (spent && !free) return;
		// Only one recording at a time.
		for (const other of document.querySelectorAll<HTMLMediaElement>('.soal audio,.soal video')) if (other !== el) other.pause();
		refused = false;
		try {
			await el.play();
			if (fresh && !free) files.setPlayed(key, { times: played.times + 1, at: from + 0.1 });
		} catch { refused = true; }
	}
	let kept = 0;
	function tick(): void {
		if (!el) return;
		now = el.currentTime;
		if (!own) return;
		if (m.end && now >= m.end) { done(); return; }
		if (!free && running && Math.abs(now - kept) > 1) { kept = now; files.setPlayed(key, { times: files.played(key).times, at: now }); }
	}
	function done(): void {
		if (!own || !el) return;
		el.pause();
		el.currentTime = now = from;
		if (!free) files.setPlayed(key, { times: files.played(key).times, at: 0 });
	}
	function seek(e: Event): void {
		const at = Number((e.currentTarget as HTMLInputElement).value);
		// Going back to the start would be another play.
		if (el) el.currentTime = now = Math.max(at, from + 0.1);
	}
	onDestroy(() => {
		if (own && !free && running) files.setPlayed(key, { times: files.played(key).times, at: now });
	});
</script>

{#snippet player()}
	{#if m.kind === 'audio'}
		<audio class={own ? '' : 'play'} bind:this={el} controls={!own} controlslist="nodownload noplaybackrate" preload="metadata" src={url} aria-label={m.title || 'Rekaman suara'}
			onloadedmetadata={ready} ontimeupdate={tick} onplay={() => running = true} onpause={() => running = false} onended={done}></audio>
	{:else}
		<!-- svelte-ignore a11y_media_has_caption -->
		<video class="play" bind:this={el} controls={!own} controlslist="nodownload" playsinline disablepictureinpicture preload="metadata" src={url} aria-label={m.title || 'Video'}
			onloadedmetadata={ready} ontimeupdate={tick} onplay={() => running = true} onpause={() => running = false} onended={done}></video>
	{/if}
{/snippet}

<div class="rekam">
	{#if m.title}<p class="judul">{m.title}</p>{/if}
	{#if url}
		{@render player()}
		{#if own}
			<div class="kendali">
				<button type="button" class="btn ic" disabled={spent} aria-label={running ? `Jeda ${word}` : `Putar ${word}`} onclick={toggle}>
					<svg class="i" viewBox="0 0 24 24" aria-hidden="true">{#if running}<path d="M8 5v14M16 5v14" stroke-width="3" />{:else}<path d="M8 5.5v13l10.5-6.5z" fill="currentColor" />{/if}</svg>
				</button>
				<input type="range" min={from} max={Math.max(from + 0.1, to)} step="0.1" value={now} disabled={m.fixed && !free || spent} aria-label="Posisi {word}" aria-valuetext={clock(now - from)} oninput={seek} />
				<span class="num">{clock(now - from)} / {clock(to - from)}</span>
			</div>
			{#if left !== undefined}
				<p class="sisa" aria-live="polite">{spent ? `Sudah diputar ${m.plays} kali.` : left === 0 ? 'Ini putaran terakhir.' : played.times ? `Bisa diputar ${left} kali lagi.` : `Bisa diputar ${left} kali.`}</p>
			{:else if m.plays}<p class="sisa">Siswa bisa memutarnya {m.plays} kali.</p>{/if}
		{/if}
		{#if refused}<p class="sisa" role="alert">{m.kind === 'audio' ? 'Suara' : 'Video'} belum bisa diputar. Tekan sekali lagi.</p>{/if}
	{:else if files.failed(m.file)}<button type="button" class="lost" onclick={() => files.load(m.file)}>{m.kind === 'audio' ? 'Suara' : 'Video'} belum termuat. Muat lagi</button>
	{:else}<span class="wait play" class:film={m.kind === 'video'} role="status" aria-label="Memuat {word}"></span>{/if}
	{#if m.cues?.length}<p class="takarir" aria-live="off">{cue ?? '\u00a0'}</p>{/if}
	{#if m.transcript}<details class="bacaan"><summary><Glyph name="down" />Transkrip {word}</summary><p class="naskah">{m.transcript}</p></details>{/if}
</div>
