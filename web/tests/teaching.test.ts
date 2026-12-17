import { describe, it } from 'node:test';
import assert from 'node:assert/strict';
import { buildGroups, currentTerm, validYear, type Assignment, type TeacherPackage } from '../src/lib/utils/teaching.ts';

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
	it('suggests a school year with the July boundary and validates consecutive years', () => {
		assert.deepEqual(currentTerm(new Date(2027,5,30)), {academic_year:'2026/2027', semester:2});
		assert.deepEqual(currentTerm(new Date(2027,6,1)), {academic_year:'2027/2028', semester:1});
		assert.equal(validYear('2027/2028'),true);
		for (const v of ['2027','2027/2029','2027/2027','2027-2028','ab/cd']) assert.equal(validYear(v),false);
	});
});
