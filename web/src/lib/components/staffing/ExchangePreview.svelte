<script lang="ts">
 import { dutyDate, dutyTime, dutyTitle } from '#lib/types/staffing.js';
 import { schoolZoneLabel, type SchoolTimezone } from '#lib/utils/format.js';
 import type { ChangeSlot } from '#lib/utils/staffingChanges.js';

 let { source, target, requester, recipient, zone, outcome = 'pending' }: {
  source: ChangeSlot;
  target: ChangeSlot;
  requester: string;
  recipient: string;
  zone: SchoolTimezone;
  outcome?: 'pending' | 'applied' | 'not-applied';
 } = $props();
</script>

{#snippet schedule(slot: ChangeSlot)}
 {@const times = {start_at: slot.start_time, end_at: slot.end_time}}
 <strong class="t-sm font-medium">{slot.room_name} · {dutyTitle({subject: slot.subject, exam_name: slot.exam_name, wave: slot.session_name})}</strong>
 <span class="t-sm text-[var(--text-secondary)]">{dutyDate(times, zone)} · {dutyTime(times, zone)} {schoolZoneLabel(zone)}</span>
{/snippet}

<dl aria-label="Jadwal sebelum dan sesudah pertukaran" class="divide-y divide-[var(--border-default)] rounded-lg border border-[var(--border-default)]">
 {#each [{name: requester, from: source, to: target}, {name: recipient, from: target, to: source}] as item}
  <div class="grid gap-related p-compact">
   <dt class="t-sm font-semibold">{item.name}</dt>
   <dd class="grid grid-cols-1 gap-field sm:grid-cols-2">
    <div class="grid content-start gap-label">
     <span class="t-sm text-[var(--text-secondary)]">Sebelum</span>
     {@render schedule(item.from)}
    </div>
    <div class="grid content-start gap-label border-s-2 border-[var(--accent)] ps-related">
     <span class="t-sm font-semibold text-[var(--accent)]">{outcome === 'applied' ? 'Sesudah' : outcome === 'not-applied' ? 'Usulan' : 'Jika disetujui'}</span>
     {@render schedule(item.to)}
    </div>
   </dd>
  </div>
 {/each}
</dl>
