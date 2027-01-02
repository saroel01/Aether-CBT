import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import { fromPositions, toPositions } from '../src/lib/crafter/answers.mjs';

// Written by the code that grades (internal/crafter/screen_test.go).
const pairs = JSON.parse(readFileSync(new URL('./crafter-answers.json', import.meta.url), 'utf8'));
const sorted = (v: unknown) => (Array.isArray(v) ? [...v].sort() : v);

test('the page of Quiz Crafter and the sheet of this application hold the same answer', () => {
	const types = new Set<string>();
	for (const { question, sheet, crafter: graded } of pairs) {
		types.add(question.type);
		const crafter = question.type === 'essay' ? { text: sheet.text } : graded; // a teacher marks essays
		const there = fromPositions(question, sheet);
		const want = { ...crafter };
		// The order in which boxes were ticked says nothing.
		if (question.type === 'multipleResponse') { want.ids = sorted(want.ids); there.ids = sorted(there.ids); }
		// Units and numbers are typed text; the server tidies them when it grades.
		if (question.type === 'numeric') want.text = sheet.text;
		assert.deepEqual(there, want, question.type);
		const back = toPositions(question, crafter);
		if (question.type === 'hotspot') {
			assert.equal(back.points.length, sheet.points.length);
			back.points.forEach((p: number[], i: number) => p.forEach((v, n) => assert.ok(Math.abs(v - sheet.points[i][n]) < 0.0003, 'point')));
			continue;
		}
		if (question.type === 'numeric') { assert.equal(back.unit ?? '', sheet.unit ?? ''); continue; }
		if (back.picks) back.picks.sort((a: number, b: number) => a - b);
		assert.deepEqual(back, sheet, question.type);
	}
	assert.equal(types.size, 15);
});
