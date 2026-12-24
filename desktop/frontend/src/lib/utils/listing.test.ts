import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { ActiveParticipant } from '../types';
import { compareText, hasStatus, keepOrder, pageOf, sortRows, urgency } from './listing.ts';

const student = (noId: string, over: Partial<ActiveParticipant> = {}) =>
	({ noId, connected: true, locked: false, tabSwitchCount: 0, ...over }) as ActiveParticipant;

test('room and address numbers sort as numbers', () => {
	assert.deepEqual(['Ruang 10', 'ruang 2', 'Ruang 1'].sort(compareText), ['Ruang 1', 'ruang 2', 'Ruang 10']);
	assert.deepEqual(['192.168.1.20', '192.168.1.3', '10.0.0.200'].sort(compareText), ['10.0.0.200', '192.168.1.3', '192.168.1.20']);
});

test('equal rows keep one order in both directions', () => {
	const rows = [student('3'), student('1', { locked: true }), student('2')];
	const byId = (a: ActiveParticipant, b: ActiveParticipant) => compareText(a.noId, b.noId);
	const ids = (direction: 'asc' | 'desc', input = rows) =>
		sortRows(input, (a, b) => urgency(a) - urgency(b), direction, byId).map((row) => row.noId).join('');
	assert.equal(ids('asc'), '123');
	assert.equal(ids('desc'), '231');
	assert.equal(ids('asc', [...rows].reverse()), '123');
	assert.equal(rows[0]?.noId, '3');
});

test('new data never moves the rows on screen', () => {
	// b now belongs elsewhere, c handed in, e is new.
	assert.deepEqual(keepOrder(['a', 'b', 'c', 'd'], ['b', 'a', 'e', 'd']), ['a', 'b', 'd', 'e']);
	assert.deepEqual(keepOrder([], ['x', 'y']), ['x', 'y']);
	assert.deepEqual(keepOrder(['x', 'y'], []), []);
});

test('a page stays put, and falls back when the list gets shorter', () => {
	const rows = Array.from({ length: 45 }, (_, i) => i);
	assert.deepEqual(pageOf(rows, 1, 20), { rows: rows.slice(20, 40), page: 1, pages: 3, start: 20 });
	assert.equal(pageOf(rows, 2, 20).rows.length, 5);
	assert.equal(pageOf(rows.slice(0, 21), 9, 20).page, 1);
	assert.deepEqual(pageOf([], 3, 20), { rows: [], page: 0, pages: 1, start: 0 });
});

test('a student who is locked and gone is found under both', () => {
	const row = student('1', { locked: true, connected: false, tabSwitchCount: 3 });
	assert.deepEqual((['locked', 'offline', 'left', 'working'] as const).filter((it) => hasStatus(row, it)), ['locked', 'offline', 'left']);
	assert.equal(urgency(row), 0);
	assert.ok(hasStatus(student('2'), 'working'));
});
