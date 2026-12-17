import test from 'node:test';
import assert from 'node:assert/strict';
import { createDeviceIdentity } from '../src/lib/exam/deviceIdentity.ts';

test('full storage blocks a new exam, but does not change an active page device identity', () => {
	let sequence = 0;
	const storage = { getItem: () => null, setItem: () => { throw new Error('Full'); }, removeItem: () => {} };
	const device = createDeviceIdentity(() => storage, () => 'device-' + ++sequence);
	assert.equal(device.readyForStart(), false);
	assert.equal(device.get(), 'device-1');
	assert.equal(device.get(), 'device-1');
});

test('existing device identity does not bypass the storage write check', () => {
	const storage = { getItem: () => 'old-device', setItem: () => { throw new Error('Full'); }, removeItem: () => {} };
	const device = createDeviceIdentity(() => storage, () => 'new-device');
	assert.equal(device.get(), 'old-device');
	assert.equal(device.readyForStart(), false);
});

test('successful start check leaves only the durable device identity and reuses it after reload', () => {
	const values = new Map<string, string>();
	const storage = {
		getItem: (key: string) => values.get(key) ?? null,
		setItem: (key: string, value: string) => { values.set(key, value); },
		removeItem: (key: string) => { values.delete(key); }
	};
	const device = createDeviceIdentity(() => storage, () => 'test-device');
	assert.equal(device.readyForStart(), true);
	assert.deepEqual([...values.values()], ['test-device']);
	const reopened = createDeviceIdentity(() => storage, () => 'another-device');
	assert.equal(reopened.get(), 'test-device');
});
