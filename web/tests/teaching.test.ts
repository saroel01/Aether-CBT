import { describe, it } from 'node:test';
import assert from 'node:assert/strict';
import { blueprintReminder, buildGroups, classChoices, copyName, copyTargets, coveringPackages, currentTerm, initialClasses, mixesGrades, validYear, type Assignment, type TeacherPackage } from '../src/lib/utils/teaching.ts';

const base: Assignment = { id:1, subject_id:5, subject_name:'Kimia', teacher_id:2, teacher_name:'Ayu', class_id:11, class_name:'XI-1', academic_year:'2026/2027', semester:1 };
const other = { ...base, id:2, class_id:13, class_name:'XI-3' };
const pkg: TeacherPackage = { ...base, id:4, assignment_ids:[2], nama:'UAS Kimia', created_at:'', blueprint_locked:false };

describe('Mengajar', () => {
	it('combines only classes of one teacher, subject and term, even for identical display names', () => {
		const groups = buildGroups([base,other,{...base,id:3,teacher_id:5},{...base,id:4,subject_id:6},
			{...base,id:5,academic_year:'2027/2028'},{...base,id:6,semester:2}], [pkg]);
		assert.equal(groups.length, 5);
		const kimia = groups.find(g => g.classes.length === 2)!;
		assert.deepEqual(kimia.classes.map(c => c.id), [1,2]);
		assert.deepEqual(kimia.packages.map(p => p.classNames), ['XI-3']);
		assert.equal(groups.flatMap(g => g.packages).length, 1);
	});
	it('never infers a package connection by class name, term or teacher alone', () => {
		const [group] = buildGroups([base], [pkg, {...pkg,teacher_id:3,assignment_ids:[1]}, {...pkg,assignment_ids:[]}]);
		assert.deepEqual(group!.packages, []);
	});
	it('keeps only assigned classes in partially revoked packages', () => {
		const [group] = buildGroups([other], [{...pkg, assignment_ids:[1,2]}]);
		assert.equal(group!.packages[0]!.classNames,'XI-3');
	});
	it('copies soal to every semester of the same teacher and subject, under a free name', () => {
		const groups = buildGroups([base, { ...base, id:3, academic_year:'2027/2028' }, { ...base, id:4, teacher_id:5 }, { ...base, id:5, subject_id:6 }], [pkg]);
		assert.deepEqual(copyTargets(groups, groups.find(g => g.classes[0]!.id === 1)!).map(g => g.scope.academic_year), ['2027/2028', '2026/2027']);
		assert.equal(copyName('UAS Kimia', ['UAS Kimia']), 'UAS Kimia (salinan)');
		assert.equal(copyName('UAS Kimia (salinan)', ['UAS Kimia', 'uas kimia (salinan)']), 'UAS Kimia (salinan 2)');
	});
	it('suggests a school year with the July boundary and validates consecutive years', () => {
		assert.deepEqual(currentTerm(new Date(2027,5,30)), {academic_year:'2026/2027', semester:2});
		assert.deepEqual(currentTerm(new Date(2027,6,1)), {academic_year:'2027/2028', semester:1});
		assert.equal(validYear('2027/2028'),true);
		for (const v of ['2027','2027/2029','2027/2027','2027-2028','ab/cd']) assert.equal(validYear(v),false);
	});
	describe('soal bersama', () => {
		const ayu = { ...base, grade: 'XI' };
		const budi = { ...base, id:7, teacher_id:9, teacher_name:'Budi', class_id:15, class_name:'XI-5', grade:'XI' };
		const shared: TeacherPackage = { ...pkg, assignment_ids:[1,7], classes:[
			{ class_id:11, class_name:'XI-1', grade:'XI', teacher_id:2, teacher_name:'Ayu' },
			{ class_id:15, class_name:'XI-5', grade:'XI', teacher_id:9, teacher_name:'Budi' }] };

		it('shows one soal with its maker and with the colleague whose class uses it', () => {
			const groups = buildGroups([ayu, budi, { ...budi, id:8, subject_id:6 }, { ...budi, id:9, semester:2 }], [shared]);
			assert.deepEqual(groups.map(g => [g.scope.teacher_id, g.scope.semester, g.packages.map(p => [p.classNames, !!p.shared])]), [
				[9, 2, []], [2, 1, [['XI-1, XI-5', false]]], [9, 1, [['XI-1, XI-5', true]]], [9, 1, []]
			]);
		});
		it('offers classes of the same grade only and selects them all at first', () => {
			const [group] = buildGroups([ayu], []);
			const choices = classChoices(group!, [ayu, budi, { ...budi, id:8, class_id:16, grade:'XII' }, { ...budi, id:9, class_id:17, grade:'' }]);
			assert.deepEqual(choices.map(c => [c.id, c.own]), [[1,true],[7,false]]);
			assert.deepEqual(initialClasses(choices), [1,7]);
			const mixed = [...choices, { ...ayu, id:3, class_id:18, grade:'XII', own:true }];
			assert.deepEqual(initialClasses(mixed), []);
			assert.equal(mixesGrades(mixed), true);
			assert.equal(mixesGrades(mixed.filter(c => c.own)), false);
		});
		it('names the soal that already covers a chosen class', () => {
			const [group] = buildGroups([budi], []);
			const found = coveringPackages([shared, { ...shared, id:5, semester:2 }], group!.scope, classChoices(group!, []));
			assert.deepEqual(found.map(f => [f.pkg.id, f.classNames]), [[4, 'XI-5']]);
		});
		it('reminds only while kisi-kisi is unfinished', () => {
			assert.equal(blueprintReminder(72, 80), 'Kisi-kisi terisi 72 dari 80 soal');
			assert.equal(blueprintReminder(0, 80), 'Kisi-kisi belum diisi');
			assert.equal(blueprintReminder(80, 80) + blueprintReminder(0, 0) + blueprintReminder(undefined, 80), '');
		});
	});
});
