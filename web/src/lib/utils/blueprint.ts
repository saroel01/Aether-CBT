export interface Tags { material: string; tp: string; indicator: string }
export interface Change extends Tags { question_id: string }
export interface BankQuestion extends Change {
	bank_position: number;
	question_text: string;
	question_type: string;
	group_name: string;
}
interface Version { revision: string; version: number }
export interface Blueprint extends Version { blueprint_locked?: boolean; questions: BankQuestion[] }
export interface PreviewRow extends Change {
	row: number;
	bank_position: number;
	question_text?: string;
	status: 'matched' | 'review' | 'unmatched';
	reason: string;
}
export interface Preview extends Version { rows: PreviewRow[] }

export const fields = [
	{ key: 'material', label: 'Materi', limit: 200 },
	{ key: 'tp', label: 'Tujuan pembelajaran', limit: 500 },
	{ key: 'indicator', label: 'Indikator', limit: 500 }
] as const;

export function hasTags(item: Partial<Tags>): boolean {
	return fields.some(({ key }) => Boolean(item[key]?.trim()));
}

function changeFor(original: BankQuestion, input: Tags, keepBlank: boolean): Change {
	const change: Change = { question_id: original.question_id, material: '', tp: '', indicator: '' };
	for (const { key } of fields) {
		change[key] = input[key]?.trim() || (keepBlank ? original[key] || '' : '');
	}
	return change;
}

export function differs(original: BankQuestion, change: Change): boolean {
	return fields.some(({ key }) => (original[key] || '') !== change[key]);
}

// Single-question edits can explicitly remove a tag. A blank in a file or
// bulk edit never erases information already entered for another question.
export function editsFor(questions: BankQuestion[], input: Tags): Change[] {
	return questions.flatMap(q => {
		const change = changeFor(q, input, questions.length > 1);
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
		const reason = row.reason || (!question ? 'Cek nomor dan paket soal.' : !editable ? 'Sudah sama.' : '');
		return { row, status, question, change, editable, selected: status === 'matched' && editable, reason };
	});
}
