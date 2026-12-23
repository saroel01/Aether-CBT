export interface Tags { material: string; tp: string; level?: string; indicator: string }
export interface Change extends Tags { question_id: string }
export interface BankQuestion extends Change {
	bank_position: number;
	question_text: string;
	question_type: string;
	group_name: string;
	/** What was written before the question was edited in a replacement. */
	suggestion?: Tags;
}
interface Version { revision: string; version: number }
export interface Blueprint extends Version { blueprint_locked?: boolean; viewer?: boolean; questions: BankQuestion[] }
export interface PreviewRow extends Change {
	row: number;
	bank_position: number;
	question_text?: string;
	status: 'matched' | 'review' | 'unmatched';
	reason: string;
}
export interface Preview extends Version { rows: PreviewRow[] }

export const fields = [
	{ key: 'material', label: 'Materi', limit: 200, hint: '' },
	{ key: 'tp', label: 'Tujuan pembelajaran', limit: 500, hint: '' },
	{ key: 'level', label: 'Level kognitif', limit: 20, hint: 'Tingkat berpikir yang dibutuhkan untuk menjawab soal.' },
	{ key: 'indicator', label: 'Indikator soal', limit: 500, hint: 'Kemampuan yang diuji oleh soal ini.' }
] as const;

export const levels = [
	{ value: 'L1', label: 'L1 Memahami' },
	{ value: 'L2', label: 'L2 Menerapkan' },
	{ value: 'L3', label: 'L3 Menalar' }
];

export function tagLabel(key: keyof Tags, value: string | undefined): string {
	return (key === 'level' && levels.find(l => l.value === value)?.label) || value || '';
}

const wordsOf = (text: string) => text.normalize('NFKC').toLowerCase().match(/[\p{L}\p{N}]+/gu) ?? [];

/** Whether a label repeats the question: eight words in a row, or all of a shorter question. */
export function copiesQuestion(question: string, label: string): boolean {
	const asked = wordsOf(question);
	const size = Math.min(8, asked.length);
	if (size < 4) return false;
	const written = ` ${wordsOf(label).join(' ')} `;
	for (let i = 0; i + size <= asked.length; i++) {
		if (written.includes(` ${asked.slice(i, i + size).join(' ')} `)) return true;
	}
	return false;
}

/** What to look at before the kisi-kisi leaves the teacher's hands, by question number. */
export function documentIssues(questions: BankQuestion[]): { incomplete: number[]; copied: number[] } {
	const numbers = (list: BankQuestion[]) => list.map(q => q.bank_position);
	return {
		incomplete: numbers(questions.filter(q => fields.some(({ key }) => !q[key]?.trim()))),
		copied: numbers(questions.filter(q => (['material', 'tp', 'indicator'] as const).some(key => copiesQuestion(q.question_text ?? '', q[key] ?? ''))))
	};
}

/** 1, 2, 3, 7, 8 becomes "1–3, 7, 8". */
export function numberRanges(list: number[]): string {
	const parts: string[] = [];
	for (let i = 0; i < list.length; i++) {
		let end = i;
		while (list[end + 1] === list[end]! + 1) end++;
		if (end - i > 1) {
			parts.push(`${list[i]}–${list[end]}`);
			i = end;
		} else parts.push(String(list[i]));
	}
	return parts.join(', ');
}

export function hasTags(item: Partial<Tags>): boolean {
	return fields.some(({ key }) => Boolean(item[key]?.trim()));
}

function changeFor(original: BankQuestion, input: Tags, keepBlank: boolean): Change {
	const change: Change = { question_id: original.question_id, material: '', tp: '', level: '', indicator: '' };
	for (const { key } of fields) {
		change[key] = input[key]?.trim() || (keepBlank ? original[key] || '' : '');
	}
	return change;
}

export function differs(original: BankQuestion, change: Change): boolean {
	return fields.some(({ key }) => (original[key] || '') !== (change[key] || ''));
}

// Single-question edits can explicitly remove a tag. A blank in a file or
// bulk edit never erases information already entered for another question.
export function editsFor(questions: BankQuestion[], input: Tags): Change[] {
	return questions.flatMap(q => {
		const change = changeFor(q, input, questions.length > 1);
		return differs(q, change) ? [change] : [];
	});
}

/** Fills only what is still empty with the labels from before the replacement. */
export function suggestedChanges(questions: BankQuestion[]): Change[] {
	return questions.flatMap(q => {
		if (!q.suggestion) return [];
		const change = changeFor(q, q.suggestion, true);
		for (const { key } of fields) change[key] = q[key] || change[key] || '';
		return differs(q, change) ? [change] : [];
	});
}

export function preparePreview(questions: BankQuestion[], rows: PreviewRow[]) {
	const byId = new Map(questions.map(q => [q.question_id, q]));
	const ids = new Set<string>();
	const duplicates = new Set<string>();
	for (const row of rows) {
		if (!row.question_id || row.status === 'unmatched') continue;
		if (ids.has(row.question_id)) duplicates.add(row.question_id);
		ids.add(row.question_id);
	}
	return rows.map(row => {
		const candidate = byId.get(row.question_id);
		const question = (row.status === 'matched' || row.status === 'review')
			&& candidate?.bank_position === row.bank_position && !duplicates.has(row.question_id)
			&& hasTags(row) ? candidate : undefined;
		const change = question ? changeFor(question, row, true) : row;
		const existing = question && fields.some(({ key }) => question[key] && question[key] !== change[key]);
		const status = !question ? 'unmatched' : existing ? 'review' : row.status;
		const editable = !!question && differs(question, change);
		const reason = row.reason || (!question ? 'Soal untuk baris ini tidak ditemukan.' : !editable ? 'Sudah sama.' : '');
		return { row, status, question, change, editable, selected: status === 'matched' && editable, reason };
	});
}
