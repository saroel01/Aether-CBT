import { describe, it } from 'node:test';
import assert from 'node:assert/strict';
import { formatDateTime, formatTime, localInputToRFC3339, toLocalDateTimeInput } from '../src/lib/utils/format.ts';

describe('timestamps from SQLite and exam schedules', () => {
	it('treats legacy SQLite UTC as the same instant as RFC3339', () => {
		const legacy = '2026-12-14 09:15:24.123';
		const utc = '2026-12-14T09:15:24.123Z';
		assert.equal(formatDateTime(legacy), formatDateTime(utc));
		assert.equal(formatTime(legacy), formatTime(utc));
		assert.equal(toLocalDateTimeInput(legacy), toLocalDateTimeInput(utc));
	});

	it('keeps input in the local timezone and respects explicit offsets', () => {
		const local = '2026-12-14T16:15';
		assert.equal(toLocalDateTimeInput(local), local);
		assert.equal(localInputToRFC3339(local), new Date(local).toISOString());
		assert.equal(formatDateTime('2026-12-14T16:15:24+07:00'), formatDateTime('2026-12-14T09:15:24Z'));
	});
});
