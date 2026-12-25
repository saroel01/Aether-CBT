import assert from 'node:assert/strict';
import test from 'node:test';
import { leaveRule, leaveWarning } from '../src/lib/exam/leaving.ts';

test('the rule follows the limit of the server', () => {
	assert.match(leaveRule(3), /^Pada kali ke-3, ujian dikunci/);
	assert.match(leaveRule(5), /ke-5/);
	assert.match(leaveRule(1), /^Sekali keluar/);
	assert.doesNotMatch(leaveRule(0), /\d/);
});

test('the warning tells what the next time does', () => {
	assert.deepEqual(leaveWarning(1, 3), { count: '1 dari 3 kali', next: leaveRule(3) });
	assert.match(leaveWarning(2, 3).next, /^Sekali lagi/);
	assert.match(leaveWarning(3, 3).next, /akan dikunci\. Panggil pengawas/);
	assert.deepEqual(leaveWarning(2, 0), { count: '2 kali', next: leaveRule(0) });
});
