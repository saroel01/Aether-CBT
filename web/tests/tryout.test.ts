import assert from 'node:assert/strict';
import { test } from 'node:test';
import { arrange, chain, duePart, needsCopy, nextStart, overlaps, packageOptions, type PartRow, type TryoutOptions, utbkRows, withSections } from '../src/lib/utils/tryout.ts';

const row = (key: number, start: string, minutes: string, more: Partial<PartRow> = {}): PartRow =>
	({ key, session_id: 0, subject_id: key, package_id: key, start, minutes, elective: false, begun: false, ...more });

test('parts follow each other and electives share an hour', () => {
	const rows = arrange([
		row(1, '2027-01-11T07:30', '90'), row(2, '', '60'), row(3, '', '60', { elective: true }), row(4, '', '75', { elective: true }), row(5, '', '30')
	], 10);
	assert.deepEqual(rows.map((r) => r.start.slice(11)), ['07:30', '09:10', '10:20', '10:20', '11:45']);
	assert.equal(overlaps(rows, 10).size, 0);
	assert.equal(nextStart([], false, 10), null);
});

test('a part that has begun keeps its time', () => {
	const rows = arrange([row(1, '2027-01-11T07:30', '60', { begun: true, end: '2027-01-11T08:55' }), row(2, '2027-01-11T07:30', '60')], 10);
	assert.deepEqual(rows.map((r) => r.start.slice(11)), ['07:30', '08:55']);
});

test('only two electives may overlap', () => {
	const at = '2027-01-11T07:30';
	const rows = [row(1, at, '60', { elective: true }), row(2, at, '60', { elective: true }), row(3, '2027-01-11T08:35', '60'), row(4, '', '60')];
	assert.deepEqual([...overlaps(rows, 10)].map(([key, other]) => [key, other.key]), [[3, 1]]);
});

test('questions of another subject are left out and unusable ones say why', () => {
	const options: TryoutOptions = {
		classes: [{ id: 1, name: 'XII IPA 1' }, { id: 2, name: 'XII IPA 2' }], subjects: [],
		packages: [
			{ id: 10, name: 'Umum', scored: true },
			{ id: 11, name: 'Kimia A', subject_id: 3, teacher: 'Bu A', class_ids: [1], scored: true },
			{ id: 12, name: 'Kimia B', subject_id: 3, class_ids: [1, 2], scored: true },
			{ id: 13, name: 'Fisika', subject_id: 4, class_ids: [1, 2], scored: true },
			{ id: 14, name: 'Esai', scored: false }
		]
	};
	assert.deepEqual(packageOptions(options, 3, [1, 2]).map((p) => [p.value, p.disabled]), [[12, false], [10, false], [11, true], [14, true]]);
	assert.equal(packageOptions(options, 3, [1, 2])[2]!.label, 'Kimia A, Bu A, belum untuk XII IPA 2');
});

test('a section of a sequence takes the questions of any subject', () => {
	const packages = [
		{ id: 11, name: 'Matematika', subject_id: 3, class_ids: [1], scored: true },
		{ id: 12, name: 'Matematika (Penalaran Umum)', copy_of: 11, scored: true },
		{ id: 13, name: 'Umum', scored: true }
	];
	const options: TryoutOptions = { classes: [{ id: 1, name: 'XII IPA 1' }, { id: 2, name: 'XII IPA 2' }], subjects: [], packages };
	const offered = (current: number) => packageOptions(options, -1, [1, 2], true, current).map((p) => p.value);
	assert.deepEqual(offered(0), [11, 13]);
	assert.deepEqual(offered(12), [11, 12, 13]); // the copy this section already uses
	assert.deepEqual(packages.map((p) => needsCopy(p, 3, [1])), [false, false, false]);
	assert.deepEqual([needsCopy(packages[0], 4, [1]), needsCopy(packages[0], 3, [1, 2]), needsCopy(undefined, 3, [1])], [true, true, false]);
});

test('a student is led to the part that is due', () => {
	const part = (id: number, from: number, to: number) => ({ id, waktu_mulai: new Date(from).toISOString(), waktu_selesai: new Date(to).toISOString() });
	const parts = [part(3, 300, 400), part(1, 0, 100), part(2, 150, 250)];
	assert.equal(duePart(parts, (p) => p.id === 2, 160)?.id, 2);
	assert.equal(duePart(parts, () => false, 160)?.id, 3); // handed in the second, waits for the third
	assert.equal(duePart(parts, () => false, 500)?.id, 3);
	assert.equal(duePart([], () => true, 0), undefined);
});

test('the sections of the UTBK reuse the subjects a school already has', () => {
	const subjects = withSections([{ id: 7, name: 'Kimia' }, { id: 8, name: 'penalaran umum' }]);
	assert.equal(subjects.length, 8);
	let key = 0;
	const rows = utbkRows(subjects, () => ++key);
	assert.equal(rows.length, 7);
	assert.equal(rows[0]!.subject_id, 8);
	assert.ok(rows.slice(1).every((r) => r.subject_id < 0));
	assert.equal(new Set(rows.map((r) => r.subject_id)).size, 7);
});

test('parts of a sequence follow each other after the pause', () => {
	const rows = [row(1, '', '30'), row(2, '', '15'), row(3, '', ''), row(4, '', '20')];
	assert.deepEqual(chain(rows, '2027-01-11T07:30', 2).map((t) => t && `${t.start.slice(11)} ${t.end.slice(11)}`), ['07:30 08:00', '08:02 08:17', null, null]);
	const later = chain([row(1, '2027-01-11T07:30', '30', { begun: true, end: '2027-01-11T08:10' }), row(2, '', '15')], '', 1);
	assert.equal(later[1]?.start.slice(11), '08:11');
});
