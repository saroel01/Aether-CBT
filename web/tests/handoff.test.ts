import { describe, it } from 'node:test';
import assert from 'node:assert/strict';
import { readCard, writeCard, displayFingerprint, canPair, handoffStep, readDirectory, incomingWave, canShareToken } from '../src/lib/utils/handoff.ts';

const here = '4'.repeat(64);
const peer = { id: 'f'.repeat(64), identity: 'aether1:' + 'A'.repeat(130) };

describe('Serah terima gelombang', () => {
	it('only exchanges public identity and complete fingerprint', () => {
		const record = { ...peer, secret: 'not for export' };
		const card = writeCard(record);
		assert.deepEqual(JSON.parse(card), peer);
		assert.deepEqual(readCard(card), peer);
		assert.equal(displayFingerprint(peer.id).split(' ').join(''), peer.id);
	});
	it('rejects missing, malformed or overlong cards, arbitrary extra keys and invalid JSON', () => {
		for (const raw of ['{', 'null', '{}', JSON.stringify({ ...peer, id: 'a'.repeat(63) }),
			JSON.stringify({ ...peer, identity: peer.identity + '+' }), JSON.stringify({ ...peer, private: 'x' }),
			JSON.stringify({ ...peer, identity: 'wrong' })]) {
			assert.throws(() => readCard(raw));
		}
	});
	it('does not trust self, duplicate identities or duplicate names', () => {
		const peers = [{ id: '2'.repeat(64), name: 'VPS Utama' }];
		assert.equal(canPair(here, peers, peer.id, 'Lokal'), true);
		for (const [id, name] of [[here, 'Lokal'], ['2'.repeat(64), 'Lokal'], [peer.id, ' vps utama '], [peer.id, ' ']] as const) {
			assert.equal(canPair(here, peers, id, name), false);
		}
	});
});

describe('Gelombang lintas server', () => {
	it('does not start a new transfer for running, cancelled or completed waves', () => {
		assert.equal(handoffStep(undefined, 'draft')?.action, 'prepare');
		assert.equal(handoffStep(undefined, 'draft')?.importState, null);
		assert.equal(incomingWave.importState, 'imported');
		assert.equal(handoffStep(undefined, 'terjadwal')?.action, 'prepare');
		for (const status of ['aktif', 'selesai', 'dibatalkan']) {
			assert.equal(handoffStep(undefined, status), null);
		}
	});
	it('requests the correct file for each side, never a second admission after results', () => {
		const row = { transfer_id: 'a'.repeat(32), session_id: 1, peer_id: peer.id };
		for (const [state, action, after] of [
			['prepared', 'prepare', 'assigned'], ['imported', 'receipt', 'active'],
			['assigned', 'activate', 'returned'], ['active', 'return', null],
			['sealed', 'return', null], ['returned', '', 'returned']
		] as const) {
			const step = handoffStep({ ...row, state, action }, 'selesai');
			assert.equal(step?.action, action);
			assert.equal(step?.importState, after);
		}
		assert.equal(handoffStep({ ...row, state: 'returned', action: 'activate' }, 'selesai'), null);
		assert.equal(handoffStep({ ...row, state: 'active', action: 'return' }, 'aktif')?.action, '');
		assert.match(handoffStep({ ...row, state: 'active', action: 'return' }, 'draft')?.hint ?? '', /Aktifkan/);
		assert.equal(handoffStep({ ...row, state: 'prepared', action: '' }, 'draft'), null);
	});
	it('does not offer stale tokens on the source or an unapproved or finished destination', () => {
		assert.equal(canShareToken(undefined, 'aktif'), true);
		for (const state of ['prepared', 'imported', 'assigned', 'sealed', 'returned'] as const) {
			assert.equal(canShareToken(state, 'aktif'), false);
		}
		assert.equal(canShareToken('active', 'selesai'), false);
		assert.equal(canShareToken('active', 'draft'), true);
		assert.equal(canShareToken('active', 'aktif'), true);
	});
	it('refuses unready servers, corrupted identities and ambiguous active transfer entries', () => {
		const row = { transfer_id: 'a'.repeat(32), session_id: 1, peer_id: peer.id, state: 'prepared', action: 'prepare' };
		const directory = { ready: true, identity: { ...peer, id: here, name: 'VPS' },
			peers: [{ ...peer, name: 'Lokal' }], sessions: [row] };
		assert.equal(readDirectory(directory).sessions.length, 1);
		for (const broken of [
			null, {}, { ...directory, ready: false }, { ...directory, identity: { id: here } },
			{ ...directory, sessions: [row, row] }, { ...directory, peers: [] },
			{ ...directory, sessions: [{ ...row, state: 'unknown' }] }
		]) assert.throws(() => readDirectory(broken));
	});
});
