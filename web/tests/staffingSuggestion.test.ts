import assert from 'node:assert/strict';
import test from 'node:test';
import { latestStaffingRequest } from '../src/lib/utils/staffingSuggestion.ts';

test('changing availability invalidates a completed or pending suggestion', () => {
	const request = latestStaffingRequest();
	const original = request.begin();
	assert.equal(request.isCurrent(original), true);
	request.invalidate();
	assert.equal(request.isCurrent(original), false);
	const revised = request.begin();
	assert.equal(request.isCurrent(original), false);
	assert.equal(request.isCurrent(revised), true);
});
