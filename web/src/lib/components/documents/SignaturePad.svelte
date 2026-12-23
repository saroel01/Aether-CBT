<script lang="ts">
 import { onMount } from 'svelte';
 import Button from '#lib/components/ui/Button.svelte';
 import type { Stroke } from './types.js';

 let { label = 'Tanda tangan pengawas', heading = true, strokes = $bindable(), disabled, drawing = $bindable() }: {
  label?: string; heading?: boolean; strokes: Stroke[]; disabled: boolean; drawing: boolean;
 } = $props();
 let canvas: HTMLCanvasElement;
 onMount(redraw);
 let pointer: number | null = null;
 let stroke: Stroke = [];
 let tooLong = $state(false);

 function point(e: PointerEvent): [number,number] {
  const box = canvas.getBoundingClientRect();
  return [
   Math.round(Math.max(0, Math.min(1000, 1000 * (e.clientX - box.left) / box.width))),
   Math.round(Math.max(0, Math.min(300, 300 * (e.clientY - box.top) / box.height)))
  ];
 }

 function line(a: [number,number], b: [number,number]) {
  const ctx = canvas.getContext('2d');
  if (!ctx) return;
  ctx.lineWidth = 7;
  ctx.strokeStyle = '#16325a';
  ctx.lineCap = 'round';
  ctx.beginPath();
  ctx.moveTo(a[0], a[1]);
  ctx.lineTo(b[0], b[1]);
  ctx.stroke();
 }

 function redraw() {
  canvas.getContext('2d')?.clearRect(0,0,1000,300);
  for (const s of strokes) {
   for (let i=1; i<s.length; i++) line(s[i-1]!, s[i]!);
  }
 }

 function start(e: PointerEvent) {
  if (disabled || pointer !== null || e.button !== 0 || tooLong) return;
  canvas.setPointerCapture(e.pointerId);
  pointer = e.pointerId;
  drawing = true;
  stroke = [point(e)];
 }

 function move(e: PointerEvent) {
  if (pointer !== e.pointerId || disabled || tooLong) return;
  const a = stroke.at(-1)!;
  const b = point(e);
  if (a[0] === b[0] && a[1] === b[1]) return;
  if (strokes.length >= 128 || stroke.length + strokes.reduce((n,s) => n + s.length,0) >= 6000) {
   tooLong = true;
   return;
  }
  stroke.push(b);
  line(a,b);
 }

 function finish(e: PointerEvent) {
  if (pointer !== e.pointerId) return;
  if (e.type === 'pointerup') {
   move(e);
   if (stroke.length > 1) strokes = [...strokes, stroke];
  } else redraw();
  stroke = [];
  pointer = null;
  drawing = tooLong;
 }

 function clear() {
  strokes = [];
  stroke = [];
  pointer = null;
  tooLong = false;
  drawing = false;
  redraw();
 }
</script>

<div class="flex items-center justify-between gap-2">
 {#if heading}<h3 class="font-semibold">{label}</h3>{:else}<p class="text-sm text-[var(--text-secondary)]">Tulis dengan jari atau tetikus</p>{/if}
 <Button size="sm" variant="ghost" disabled={disabled || (!strokes.length && !tooLong)} onclick={clear}>Hapus</Button>
</div>
<div class="overflow-hidden rounded-xl border border-[var(--border-control)] bg-white">
 <canvas width="1000" height="300" bind:this={canvas} aria-label={label}
  class="block h-auto w-full cursor-crosshair touch-none select-none"
  onpointerdown={start} onpointermove={move} onpointerup={finish}
  onpointercancel={finish} onlostpointercapture={finish}>{label}</canvas>
</div>
{#if tooLong}
 <p role="alert">Tanda tangan terlalu panjang. Hapus dan ulangi.</p>
{/if}
