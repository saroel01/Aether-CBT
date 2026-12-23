import { test } from 'node:test';
import assert from 'node:assert/strict';
import { checkAspects, checkStatus, checkVerdict, findingPlace, isPackageCheck, repairList, titleOfOtherGrade, zipIssue, type PackageCheck } from '../src/lib/utils/packageCheck.ts';

test('package status separates unchecked, broken, noted and ready packages', () => {
	assert.equal(checkStatus({}).label, 'Belum diperiksa');
	assert.equal(checkStatus({ check_errors: null, check_warnings: null }).label, 'Belum diperiksa');
	assert.deepEqual(checkStatus({ check_errors: 2, check_warnings: 1 }), { label: 'Perlu diperbaiki', tone: 'danger' });
	assert.deepEqual(checkStatus({ check_errors: 0, check_warnings: 3 }), { label: 'Perlu dilihat', tone: 'warning' });
	assert.deepEqual(checkStatus({ check_errors: 0, check_warnings: 0 }), { label: 'Siap dipakai', tone: 'success' });
});

test('finding place names the question, its group, or the whole package', () => {
	const base = { severity: 'error' as const, code: 'x', message: 'y' };
	assert.equal(findingPlace({ ...base, question: 12, group: 'L2 PG', group_number: 4 }), 'Soal nomor 12 (grup L2 PG, urutan ke-4)');
	assert.equal(findingPlace({ ...base, group: 'L2 PG' }), 'Grup L2 PG');
	assert.equal(findingPlace(base), 'Seluruh paket');
});

test('only a real report is treated as a refused package', () => {
	assert.equal(isPackageCheck({ findings: [], error_count: 0 }), true);
	assert.equal(isPackageCheck(undefined), false);
	assert.equal(isPackageCheck({ findings: 'x' }), false);
});

test('refused ZIP files are explained without server wording', () => {
	for (const [status, message] of [[413, ''], [400, 'Uploaded file is not a valid ZIP archive'],
		[400, 'Package must contain index.html at its root'], [400, 'Package exceeds the configured file-count limit']] as const) {
		const text = zipIssue(status, message);
		assert.ok(text);
		assert.doesNotMatch(text, /index\.html|package|server/i);
	}
	assert.equal(zipIssue(403, 'Pilih kelas aktif.'), undefined);
});

const clean: PackageCheck = { readable: true, total_questions: 3, image_questions: 2, result_sending: 'on', error_count: 0, warning_count: 0, findings: [] };
const states = (r: PackageCheck) => Object.fromEntries(checkAspects(r).map(a => [a.key, a.state]));

test('checklist groups the same problem once and puts it first', () => {
	const f = { severity: 'error' as const, code: 'asset', message: 'Gambar hilang', fix: 'Pasang ulang' };
	const report = { ...clean, error_count: 2, findings: [{ ...f, question: 1 }, { ...f, question: 3, text: 'Isi soal' }] };
	const first = checkAspects(report)[0]!;
	assert.equal(first.key, 'media');
	assert.equal(first.summary, '2 soal perlu diperbaiki');
	assert.equal(first.groups.length, 1);
	assert.equal(first.groups[0]!.places.length, 2);
	assert.match(repairList(report, 'UAS'), /Cara memperbaiki: Pasang ulang\n- Soal nomor 1\n- Soal nomor 3: Isi soal/);
});

test('checklist never marks an unchecked aspect as fine', () => {
	assert.ok(Object.values(states(clean)).every(s => s === 'ok'));
	assert.equal(states({ ...clean, result_sending: 'unknown' }).sending, 'unknown');
	const incomplete = states({ ...clean, error_count: 1, findings: [{ severity: 'error', code: 'player_file', message: 'x' }] });
	assert.deepEqual([incomplete.content, incomplete.media, incomplete.key], ['error', 'unknown', 'ok']);
	const unreadable = { ...clean, readable: false, result_sending: 'unknown' as const, warning_count: 1, findings: [{ severity: 'warning' as const, code: 'unreadable', message: 'x' }] };
	assert.deepEqual([states(unreadable).key, states(unreadable).points, states(unreadable).media], ['unknown', 'unknown', 'unknown']);
	assert.equal(checkVerdict(unreadable, false).state, 'unknown');
	assert.equal(states({ ...clean, error_count: 5, findings: [{ severity: 'error', code: 'no_key', message: 'x' }] }).points, 'unknown');
});

test('verdict tells a refused upload from a stored package', () => {
	const broken = { ...clean, error_count: 1 };
	assert.match(checkVerdict(broken, true).advice, /tidak disimpan/);
	assert.match(checkVerdict(broken, false).advice, /paket baru/);
	assert.equal(checkVerdict(clean, false).state, 'ok');
});

test('settings the app applies itself never depend on the export', () => {
	const sending = (r: PackageCheck) => checkAspects(r).find(a => a.key === 'sending')!;
	assert.equal(sending({ ...clean, managed: true, result_sending: 'off' }).summary, 'Diatur aplikasi');
	assert.equal(sending({ ...clean, managed: true, result_sending: 'unknown' }).state, 'ok');
	const unknown = { ...clean, managed: false, warning_count: 1, findings: [{ severity: 'warning' as const, code: 'settings_not_managed', message: 'x' }] };
	assert.equal(sending(unknown).state, 'warning');
});

test('a leftover title is only reported when it names another grade', () => {
	const other = (quiz_title: string, name: string) => titleOfOtherGrade({ ...clean, quiz_title }, name);
	assert.equal(other('Kimia kelas 11', 'Kimia XII'), true);
	assert.equal(other('KIMIA XI IPA', 'Kimia XII'), true);
	assert.equal(other('KIMIA XII UAS', 'Kimia XII'), false);
	assert.equal(other('Ulangan 10 XII', 'Kimia XII'), false);
	assert.equal(other('Kuis Saya', 'Kimia XII'), false);
	assert.equal(other('Kimia XI', 'Ujian akhir'), false);
	assert.equal(other('MAXIMA', 'Kimia XII'), false);
});
