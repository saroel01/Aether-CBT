<script lang="ts">
 import Button from '#lib/components/ui/Button.svelte';
 import Input from '#lib/components/ui/Input.svelte';
 import SignaturePad from './SignaturePad.svelte';
 import type { Stroke, TypedSignature } from './types.js';

 // The signed-in teacher may draw or type. A colleague on the same device always draws.
 let { name, strokes = $bindable(), typed = $bindable(), drawing = $bindable(), disabled }: {
  name: string; strokes: Stroke[]; typed: TypedSignature | null; drawing: boolean; disabled: boolean;
 } = $props();
 // Titles after a comma are printed below the line already.
 let text = $state('');
 let style = $state(1);
 const styles = [1, 2, 3];

 function draw() {
  typed = null;
 }
 function type() {
  text ||= (name.split(',')[0] ?? '').trim().slice(0, 40);
  strokes = [];
  drawing = false;
  typed = { text, style };
 }
</script>

<div class="flex flex-wrap items-center justify-between gap-2">
 <h3 class="font-semibold">{name}</h3>
 <div class="flex gap-1" role="group" aria-label="Cara tanda tangan">
  <Button size="sm" variant={typed ? 'ghost' : 'secondary'} aria-pressed={!typed} {disabled} onclick={draw}>Gambar</Button>
  <Button size="sm" variant={typed ? 'secondary' : 'ghost'} aria-pressed={!!typed} {disabled} onclick={type}>Ketik</Button>
 </div>
</div>
{#if typed}
 <Input label="Ketik nama Anda" maxlength={40} {disabled} bind:value={text} oninput={type} />
 <div class="grid gap-2" role="radiogroup" aria-label="Gaya tanda tangan">
  {#each styles as n (n)}
   <button type="button" role="radio" aria-checked={style === n} aria-label={`Gaya ${n}`} {disabled} class="style"
    style:font-family={`'Tanda Tangan ${n}'`} onclick={() => { style = n; type(); }}>{text.trim() || 'Nama Anda'}</button>
  {/each}
 </div>
{:else}
 <SignaturePad label={name} heading={false} bind:strokes bind:drawing {disabled} />
{/if}

<style>
 /* White like the paper it is printed on, in both themes. */
 .style {
  min-height: 4rem;
  overflow: hidden;
  border: 1px solid var(--border-control);
  border-radius: 0.75rem;
  background: #fff;
  color: #162e52;
  font-size: 1.9rem;
  line-height: 1.5;
  padding: 0.25rem 1rem;
  white-space: nowrap;
  cursor: pointer;
 }
 .style[aria-checked='true'] {
  border-color: var(--accent);
  box-shadow: 0 0 0 2px var(--accent);
 }
</style>
