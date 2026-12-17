import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';

test('asks which kind of package the admin is preparing before showing the generic upload form', () => {
	const page = readFileSync(new URL('../src/routes/admin/soal-packages/+page.svelte', import.meta.url), 'utf8');
	assert.match(page, />Paket guru<\/LinkButton>/);
	assert.match(page, /Paket umum<\/Button>/);
	assert.match(page, /\{#if generalUpload\}\s*<form/);
});
