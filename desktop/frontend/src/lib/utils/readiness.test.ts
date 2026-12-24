import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { AdminStatus, NetworkInterface, NetworkOverview, SafetyStatus, ServerStatus } from '../types';
import { addressChange, readinessSteps } from './readiness.ts';

const status = { state: 'running', host: '', port: 3000, databaseOk: true } as ServerStatus;
const iface = (ipv4: string, dhcp = 'dhcp') => ({ name: 'wlan0', kind: 'wifi', ipv4, dhcp }) as NetworkInterface;
const network = (interfaces: NetworkInterface[], firewall: Partial<NetworkOverview['firewall']> = { open: true }) =>
	({ interfaces, firewall }) as NetworkOverview;
const admin = { hasAdmin: true } as AdminStatus;
const safety = (over: Partial<SafetyStatus> = {}) => ({
	otherDeviceSeen: false, canSleep: false, clockBehind: false, now: '2026-12-24T13:40:00+07:00',
	power: { hasBattery: false, onBattery: false, percent: 0 }, ...over
}) as SafetyStatus;
const step = (id: string, ...args: Parameters<typeof readinessSteps>) => readinessSteps(...args).find((it) => it.id === id);

test('a warning appears only while the shared address is gone', () => {
	const old = '192.168.1.10';
	assert.equal(addressChange('', status, network([iface(old)])), null);
	assert.equal(addressChange(old, status, network([iface('10.0.0.2'), iface(old)])), null);
	assert.deepEqual(addressChange(old, status, network([iface('192.168.1.23')])), { from: old, to: '192.168.1.23' });
	assert.deepEqual(addressChange(old, status, network([])), { from: old, to: '' });
	// Back on the same address: nothing left to warn about.
	assert.equal(addressChange(old, status, network([iface(old)])), null);
	assert.equal(addressChange(old, { ...status, state: 'stopped' }, network([])), null);
	assert.equal(addressChange(old, status, null), null);
	assert.equal(addressChange(old, { ...status, host: '127.0.0.1' }, network([iface('10.0.0.2')])), null);
});

test('a device that got in counts more than the firewall setting', () => {
	const lan = [iface('192.168.1.10')];
	const devices = (firewall: object, over = {}) => step('devices', status, network(lan, firewall), admin, safety(over), '192.168.1.10');
	assert.equal(devices({ blocked: true }, { otherDeviceSeen: true })?.ok, true);
	assert.equal(devices({ blocked: true, open: false })?.label, 'Perangkat lain diblokir komputer ini');
	assert.equal(devices({ open: true })?.ok, true);
	assert.equal(devices({})?.label, 'Izin perangkat lain belum pasti');
	assert.equal(step('devices', status, network([]), admin, safety({ otherDeviceSeen: true }), '')?.ok, false);
	assert.equal(step('devices', { ...status, host: '127.0.0.1' }, network(lan), admin, safety(), '')?.go, 'settings');
});

test('battery, sleep, clock and address are listed only when they say something', () => {
	const ids = (over = {}, dhcp = 'unknown') =>
		readinessSteps(status, network([iface('192.168.1.10', dhcp)]), admin, safety(over), '192.168.1.10').map((it) => `${it.id}:${it.ok}`);
	assert.deepEqual(ids(), ['server:true', 'account:true', 'devices:true', 'clock:true']);
	assert.deepEqual(ids({ power: { hasBattery: true, onBattery: true, percent: 40 }, canSleep: true, clockBehind: true }, 'dhcp').slice(3),
		['address:false', 'power:false', 'sleep:false', 'clock:false']);
	assert.deepEqual(ids({ power: { hasBattery: true, onBattery: false, percent: 90 } }, 'static').slice(3), ['address:true', 'power:true', 'clock:true']);
});
