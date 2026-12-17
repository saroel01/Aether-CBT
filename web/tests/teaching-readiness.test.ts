import { test } from 'node:test';
import assert from 'node:assert/strict';
import * as teaching from '../src/lib/utils/teaching.ts';

test('unreadable question bank is distinct from a missing optional blueprint', () => {
	const readiness = Reflect.get(teaching, 'questionReadiness');
	assert.equal(typeof readiness, 'function', 'Readiness summary must handle packages with no blueprint');
	assert.equal(readiness(0, 0), 'unavailable');
	assert.equal(readiness(12, 0), 'readable');
	assert.equal(readiness(12, 2), 'mapped');
});
