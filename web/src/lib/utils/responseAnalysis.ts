import type { ItemDifficultyAnalysis } from '#lib/types/api.js';

export type View = 'item' | 'type' | 'group';
export interface Breakdown {
	correct_count: number;
	partial_count: number;
	incorrect_count: number;
	empty_count: number;
	unknown_count: number;
	total_attempts: number;
	success_rate: number | null;
}

export interface ResponseItem extends Omit<ItemDifficultyAnalysis, 'difficulty_classification' | 'success_rate'>, Breakdown {
	group_name: string;
	group_index: number;
	bank_position?: number;
	not_drawn_count: number | null;
	mapel_nama?: string;
	session_id?: number;
	choices?: { text: string; count: number }[] | null;
}

interface FilterOption { id: number; name: string }
export interface Analysis {
	packages: FilterOption[];
	sessions: FilterOption[];
	classes: FilterOption[];
	items: ResponseItem[];
}

export const outcomes = [
	{ key: 'correct_count', label: 'Benar', color: 'var(--accent)' },
	{ key: 'partial_count', label: 'Benar sebagian', color: 'var(--status-warning)' },
	{ key: 'incorrect_count', label: 'Salah', color: 'var(--status-danger)' },
	{ key: 'empty_count', label: 'Tidak dijawab', color: 'var(--text-muted)' },
	{ key: 'unknown_count', label: 'Tidak pasti', color: 'var(--border-strong)' }
] as const;

const types = new Map([
	['multipleChoiceQuestion', 'Pilihan ganda'], ['multipleResponseQuestion', 'Pilihan ganda kompleks'],
	['trueFalseQuestion', 'Benar atau salah'], ['matchingQuestion', 'Menjodohkan'],
	['sequenceQuestion', 'Mengurutkan'], ['wordBankQuestion', 'Seret kata'],
	['essayQuestion', 'Esai'], ['numericQuestion', 'Angka'], ['typeInQuestion', 'Isian singkat'],
	['fillInTheBlankQuestion', 'Melengkapi kalimat'], ['fillInTheBlankQuestionEx', 'Melengkapi kalimat'],
	['multipleChoiceTextQuestion', 'Pilih kata'], ['dndQuestion', 'Seret dan lepas']
]);

export function typeLabel(type: string): string {
	return types.get(type) ?? 'Jenis lain';
}

export function groupLabel(q: ResponseItem): string {
	return q.group_index > 0 ? q.group_name || `Grup ${q.group_index}` : 'Tanpa grup';
}

export function packageLabel(q: ResponseItem, sessions?: ReadonlyMap<number, string>): string {
	const session = q.session_id && sessions?.get(q.session_id);
	if (session) return q.package_nama ? q.package_nama + ' · ' + session : session;
	return q.package_nama || q.mapel_nama || 'Tanpa paket';
}

export function classify(rate: number | null): string {
	if (rate === null) return '';
	if (rate > 85) return 'Sangat mudah';
	if (rate >= 70) return 'Mudah';
	if (rate >= 50) return 'Sedang';
	if (rate >= 30) return 'Sukar';
	return 'Sangat sukar';
}

// Count presentations, not students. Never average per-item percentages: draws differ.
export function breakdown(items: ResponseItem[]): Breakdown {
	const counts: Breakdown = {
		correct_count: 0, partial_count: 0, incorrect_count: 0,
		empty_count: 0, unknown_count: 0, total_attempts: 0, success_rate: null
	};
	for (const item of items) {
		for (const { key } of outcomes) counts[key] += item[key];
		counts.total_attempts += item.total_attempts;
	}
	if (counts.total_attempts > counts.unknown_count) {
		counts.success_rate = counts.correct_count * 100 / counts.total_attempts;
	}
	return counts;
}

export interface AnalysisRow {
	label: string;
	subtitle: string;
	stats: Breakdown;
	items: ResponseItem[];
}

export function rowsFor(items: ResponseItem[], view: View, sessions?: ReadonlyMap<number, string>): AnalysisRow[] {
	if (view === 'item') {
		// iSpring sometimes exports identical instructions for several WordBank items.
		// The order shown to each student may differ from the verified package order.
		const prompts = new Map<string, number>();
		for (const q of items) {
			const text = q.question_text.trim();
			prompts.set(text, (prompts.get(text) ?? 0) + 1);
		}
		return items.map(q => ({
			label: q.question_text || 'Pertanyaan tanpa teks',
			subtitle: q.bank_position && (!q.question_text.trim() || (prompts.get(q.question_text.trim()) ?? 0) > 1)
				? `Butir ${q.bank_position} di paket · ${typeLabel(q.question_type)}`
				: typeLabel(q.question_type),
			items: [q],
			stats: q
		}));
	}

	const buckets = new Map<string, ResponseItem[]>();
	for (const q of items) {
		const key = view === 'type' ? q.question_type : q.soal_package_id && q.group_index
			? `pkg:${q.soal_package_id}:${q.group_index}`
			: `legacy:${q.soal_package_id}:${q.mapel_id}:${q.session_id ?? 0}:${q.group_index}`;
		const bucket = buckets.get(key);
		if (bucket) bucket.push(q);
		else buckets.set(key, [q]);
	}
	return Array.from(buckets.values(), bucket => {
		const first = bucket[0]!;
		return {
			label: view === 'type' ? typeLabel(first.question_type) : groupLabel(first),
			subtitle: view === 'type' ? '' : packageLabel(first, sessions),
			stats: breakdown(bucket),
			items: bucket
		};
	});
}

// Older servers return just a list, without the split between partial/blank/wrong.
export function legacyAnalysis(list: ItemDifficultyAnalysis[]): Analysis {
	const packages = new Map<number, string>();
	const items = list.map(q => {
		if (q.soal_package_id > 0) packages.set(q.soal_package_id, q.package_nama || 'Tanpa nama');
		return {
			...q, partial_count: 0, incorrect_count: 0, empty_count: 0,
			unknown_count: q.total_attempts - q.correct_count,
			not_drawn_count: null, group_name: '', group_index: 0,
			success_rate: q.correct_count > 0 ? q.success_rate : null
		};
	});
	return { packages: Array.from(packages, ([id, name]) => ({ id, name })), sessions: [], classes: [], items };
}
