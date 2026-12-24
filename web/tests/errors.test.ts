import assert from 'node:assert/strict';
import { readdirSync, readFileSync } from 'node:fs';
import { join } from 'node:path';
import test from 'node:test';
import { getErrorMessage, looksEnglish, translateServerError, ApiError } from '../src/lib/utils/errors.ts';

function goFiles(dir: string): string[] {
	return readdirSync(dir, { withFileTypes: true }).flatMap((entry) => {
		const path = join(dir, entry.name);
		if (entry.isDirectory()) return entry.name === 'dist' || entry.name === 'testdata' ? [] : goFiles(path);
		return path.endsWith('.go') && !path.endsWith('_test.go') ? [path] : [];
	});
}

test('no message of the server reaches people in English', () => {
	const literals = [/ErrorResponse\(c, [^,"]+, "((?:[^"\\]|\\.)+)"/g, /"error":\s*"((?:[^"\\]|\\.)+)"/g, /fiber\.NewError\([^,"]+, "((?:[^"\\]|\\.)+)"/g];
	const messages = new Set<string>();
	for (const file of goFiles(join(import.meta.dirname, '../../internal'))) {
		const source = readFileSync(file, 'utf8');
		for (const pattern of literals) for (const match of source.matchAll(pattern)) messages.add(match[1]!.replaceAll('\\"', '"'));
	}
	assert.ok(messages.size > 300, `only ${messages.size} messages found`);
	const english = [...messages].filter((message) => looksEnglish(message));
	assert.ok(english.length > 100);
	const general = translateServerError('', 418);
	for (const message of messages) {
		const shown = translateServerError(message, 418);
		assert.ok(!looksEnglish(shown), `${message} -> ${shown}`);
		// 418 has no meaning of its own, so the general text shows that a translation is missing.
		assert.notEqual(shown, general, `no translation for: ${message}`);
	}
});

test('server messages say what to do in plain words', () => {
	const cases: [string, string][] = [
		['Link a soal package to the exam before scheduling or activating', 'Ujian ini belum punya soal. Pilih soalnya di Daftar ujian, lalu simpan jadwalnya lagi.'],
		['Failed to load exam results', 'Data belum dapat dimuat. Coba lagi sebentar lagi.'],
		['Failed to update class', 'Perubahan belum tersimpan. Coba lagi sebentar lagi.'],
		['Invalid student ID', 'Pilihan ini tidak dikenali. Muat ulang halamannya, lalu pilih lagi.'],
		['Kelas XI-1 dipakai jadwal lain (HTTP 409)', 'Kelas XI-1 dipakai jadwal lain']
	];
	for (const [raw, shown] of cases) assert.equal(translateServerError(raw, 400), shown);
	assert.equal(getErrorMessage(new ApiError('something new went wrong for the room', 409)), 'Data bertabrakan dengan catatan yang sudah ada.');
	assert.equal(getErrorMessage(new ApiError('Invalid credentials', 401), '', 'student_login'), 'Nomor peserta atau kata sandi tidak sesuai.');
});
