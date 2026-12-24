import assert from 'node:assert/strict';
import { readdirSync, readFileSync } from 'node:fs';
import { join } from 'node:path';
import test from 'node:test';
import { ICONS } from '../src/lib/icons.ts';

const root = join(import.meta.dirname, '../..');
const read = (path: string): string => readFileSync(join(root, path), 'utf8');

test('the web and the desktop panel draw the same icons', () => {
	assert.equal(read('desktop/frontend/src/lib/icons.ts'), read('web/src/lib/icons.ts'));
});

test('no two icons look the same and none lies unused', () => {
	assert.equal(new Set(Object.values(ICONS)).size, Object.keys(ICONS).length);
	const code = ['web/src', 'desktop/frontend/src'].flatMap(dir => readdirSync(join(root, dir), { recursive: true, encoding: 'utf8' })
		.filter(file => file.endsWith('.svelte')).map(file => read(join(dir, file)))).join('\n');
	const unused = Object.keys(ICONS).filter(name => !code.includes(`'${name}'`) && !code.includes(`"${name}"`) && !code.includes(`ICONS.${name}`));
	assert.deepEqual(unused, []);
});
