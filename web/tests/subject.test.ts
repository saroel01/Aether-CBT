import assert from 'node:assert/strict';
import test from 'node:test';
import { subjectHue, subjectShort } from '../src/lib/utils/subject.ts';

test('a subject keeps its colour across class levels and exam names', () => {
	assert.equal(subjectHue('Matematika XII'), subjectHue('UAS Matematika XI'));
	assert.equal(subjectHue('Tata Boga XI'), subjectHue('Tata Boga XII'));
});

test('subjects commonly held in the same week have different colours', () => {
	const names = ['Matematika', 'Bahasa Indonesia', 'Bahasa Inggris', 'Fisika', 'Kimia', 'Biologi', 'Sejarah', 'Geografi', 'Ekonomi', 'Sosiologi'];
	assert.equal(new Set(names.map(subjectHue)).size, names.length);
});

test('short names tell the language subjects apart', () => {
	assert.equal(subjectShort('Bahasa Indonesia'), 'Ind');
	assert.equal(subjectShort('Bahasa Inggris XII'), 'Ing');
	assert.equal(subjectShort('UAS Kimia XII'), 'Kim');
	assert.equal(subjectShort('Pengetahuan dan Pemahaman Umum'), 'PPU');
	assert.equal(subjectShort(''), '?');
});
