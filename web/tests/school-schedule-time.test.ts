import test from 'node:test';
import assert from 'node:assert/strict';
import { formatDateTime, formatTime, localInputToRFC3339, toLocalDateTimeInput } from '../src/lib/utils/format.ts';

process.env.TZ = 'Asia/Jakarta';

test('school schedule wall time is independent of the browser zone in WIB, WITA and WIT', () => {
 for (const [zone, utc] of [['Asia/Jakarta', '01'], ['Asia/Makassar', '00'], ['Asia/Jayapura', '23']] as const) {
  const expected = `2026-12-${utc === '23' ? '17' : '18'}T${utc}:00:00.000Z`;
  assert.equal(localInputToRFC3339('2026-12-18T08:00', zone), expected);
  assert.equal(toLocalDateTimeInput(expected, zone), '2026-12-18T08:00');
 }
});

test('official time remains on its school date at the UTC and browser date boundary', () => {
 const iso = '2026-12-18T00:30:00+09:00';
 assert.equal(toLocalDateTimeInput(iso, 'Asia/Jayapura'), '2026-12-18T00:30');
 assert.equal(formatDateTime(iso, 'Asia/Jayapura'), '18 Des 2026, 00.30');
 assert.equal(formatTime(iso, 'Asia/Jayapura'), '00.30.00');
});
