export type Topic = 'material' | 'tp';
export type View = 'item' | 'type' | 'group' | Topic;
export interface Breakdown {
	correct_count: number;
	partial_count: number;
	incorrect_count: number;
	empty_count: number;
	unknown_count: number;
	total_attempts: number;
	success_rate: number | null;
}

export type Difficulty = 'easy' | 'medium' | 'hard';

/** How difficult a question turned out. The server works it out, the same for every screen. */
export interface Reading {
	students: number;
	sum: number;
	/** Mean of the points in percent, on the first try. */
	share: number;
	/** Percent of the students with all points. */
	full: number;
	band?: Difficulty;
	rough?: boolean;
	extreme?: 'right' | 'wrong';
}

export interface Power {
	value: number;
	label: 'good' | 'fair' | 'weak' | 'unclear';
	check?: boolean;
	students: number;
}

export interface Decision { kept?: boolean; from?: Difficulty; to: Difficulty; students: number; share: number; by: string; at: string }

export interface ResponseItem extends Breakdown {
	soal_package_id: number;
	package_nama: string;
	mapel_id: number;
	question_id: string;
	question_text: string;
	question_type: string;
	material?: string;
	tp?: string;
	level?: string;
	indicator?: string;
	difficulty?: Difficulty | '';
	solo?: string;
	reading?: Reading;
	/** All classes together, without naming them. */
	overall?: Reading;
	power?: Power;
	rival?: string;
	suggestion?: Difficulty;
	decision?: Decision;
	can_label?: boolean;
	no_class?: 'guess' | 'routed' | 'given';
	/** How scores for this question were corrected after the exam. */
	correction?: 'key' | 'all';
	can_correct?: boolean;
	group_name: string;
	group_index: number;
	bank_position?: number;
	not_drawn_count: number | null;
	mapel_nama?: string;
	session_id?: number;
	choices?: { text: string; count: number }[] | null;
}

interface FilterOption { id: number; name: string }
export interface TPCoverage {
	soal_package_id: number;
	tp: string;
	mapped_questions: number;
	observed_questions: number;
	presentations: number;
	bank_complete: boolean;
}

/** A question without a right answer. The report counts answers and names nobody. */
export interface OpinionItem {
	soal_package_id: number;
	package_nama: string;
	question_id: string;
	question_type: string;
	question_text: string;
	choices?: string[];
	rows?: { name?: string; counts: number[]; answered: number }[];
	texts?: { text: string; count: number }[];
	more?: number;
	answered: number;
	empty: number;
}

export const opinionType = (q: OpinionItem): string =>
	q.question_type === 'likertScaleQuestion' ? 'Skala sikap' : q.question_type === 'openQuestion' ? 'Jawaban bebas' : typeLabel(q.question_type);

export interface Analysis {
	opinions?: OpinionItem[];
	/** All classes together are too much to read at once. */
	no_overall?: boolean;
	tp_coverage?: TPCoverage[];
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
	['multipleChoiceTextQuestion', 'Pilih kata'], ['dndQuestion', 'Seret ke kotak'], ['hotspotQuestion', 'Klik gambar'],
	['statementTableQuestion', 'Tabel pernyataan']
]);

export function typeLabel(type: string): string {
	return types.get(type) ?? 'Jenis lain';
}

export function groupLabel(q: ResponseItem): string {
	return q.group_index > 0 ? q.group_name || `Kelompok ${q.group_index}` : 'Tanpa kelompok';
}

export function packageLabel(q: ResponseItem, sessions?: ReadonlyMap<number, string>): string {
	const session = q.session_id && sessions?.get(q.session_id);
	if (session) return q.package_nama ? q.package_nama + ' · ' + session : session;
	return q.package_nama || q.mapel_nama || 'Tanpa paket';
}

// The denominator includes all presentations, even those with unresolved answers.
export function rateLabel(stats: Breakdown): string {
	if (stats.success_rate === null) return stats.total_attempts ? 'Tidak pasti' : 'Belum tampil';
	return stats.unknown_count ? 'benar terkonfirmasi' : 'benar';
}

export const powerLabel: Readonly<Record<Power['label'], string>> = { good: 'baik', fair: 'cukup', weak: 'kurang', unclear: 'belum jelas' };

/** Why a question has numbers but no class. */
export function noClassReason(q: ResponseItem): string {
	switch (q.no_class) {
		case 'guess': return 'Tidak digolongkan karena mudah ditebak.';
		case 'routed': return 'Tidak digolongkan karena hanya siswa tertentu yang diarahkan ke soal ini.';
		case 'given': return 'Tidak digolongkan karena semua siswa diberi nilai penuh.';
	}
	return q.reading && !q.reading.band ? 'Digolongkan mulai 20 siswa.' : '';
}

/** What deserves a look at the question itself. */
export function warningsFor(q: ResponseItem): string[] {
	const out: string[] = [];
	const extreme = (q.overall ?? q.reading)?.extreme;
	if (q.power?.check) {
		out.push('Periksa kunci. ' + (q.rival ? `Siswa yang nilainya tinggi lebih banyak memilih “${q.rival}”.` : 'Siswa yang nilainya tinggi justru sering salah di soal ini.'));
	} else if (extreme === 'wrong') out.push('Hampir semua salah. Periksa soal dan kuncinya.');
	if (extreme === 'right') out.push('Hampir semua benar. Periksa apakah soalnya terlalu mudah atau jawabannya terlihat.');
	return out;
}

/** The mean over several questions, weighted by the students who got each. */
export function meanShare(items: ResponseItem[]): number | null {
	let sum = 0, students = 0;
	for (const { reading } of items) {
		if (reading) { sum += reading.sum; students += reading.students; }
	}
	return students ? 100 * sum / students : null;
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
		const key = view === 'material' || view === 'tp'
			? JSON.stringify([q.soal_package_id, q[view]?.trim() || null])
			: view === 'type' ? q.question_type : q.soal_package_id && q.group_index
			? `pkg:${q.soal_package_id}:${q.group_index}`
			: `legacy:${q.soal_package_id}:${q.mapel_id}:${q.session_id ?? 0}:${q.group_index}`;
		const bucket = buckets.get(key);
		if (bucket) bucket.push(q);
		else buckets.set(key, [q]);
	}
	return Array.from(buckets.values(), bucket => {
		const first = bucket[0]!;
		return {
			label: view === 'material' || view === 'tp'
				? first[view]?.trim() || (view === 'material' ? 'Tanpa materi' : 'Tanpa tujuan pembelajaran')
				: view === 'type' ? typeLabel(first.question_type) : groupLabel(first),
			subtitle: view === 'type' ? '' : packageLabel(first, view === 'group' ? sessions : undefined),
			stats: breakdown(bucket),
			items: bucket
		};
	});
}

export function coverageFor(items: ResponseItem[], field: Topic) {
	const mapped = items.filter(q => q[field]?.trim());
	return { linked: mapped.length, shown: mapped.filter(q => q.total_attempts > 0).length };
}

// These are prompts for review, not estimates of mastery. Partial answers,
// blanks and unresolved records are not treated as explicit mistakes.
export function evidenceFor(items: ResponseItem[], view: Topic) {
	const shown = items.filter(q => q.total_attempts > 0);
	const eligible = shown.filter(q => q.total_attempts >= 10 && !q.unknown_count);
	const flagged = eligible.filter(q => q.incorrect_count * 2 > q.total_attempts);
	if (!eligible.length) {
		return {
			label: 'Data belum cukup',
			reason: shown.some(q => q.unknown_count)
				? 'Ada hasil yang belum pasti, atau soal dikerjakan kurang dari 10 siswa.'
				: 'Tunggu sampai ada soal yang dikerjakan 10 siswa.'
		};
	}
	if (!flagged.length) return null;
	if (new Set(flagged.map(q => q.question_id)).size >= 2 &&
		flagged.length === shown.length && shown.every(q => q[view]?.trim() && q.soal_package_id === shown[0]!.soal_package_id)) {
		return {
			label: view === 'material' ? 'Bahas ulang materi' : 'Bahas ulang tujuan pembelajaran',
			reason: `Lebih dari separuh jawaban salah pada ${flagged.length} dari ${shown.length} soal yang tampil, masing-masing minimal 10 kali.`
		};
	}
	return {
		label: 'Periksa soal',
		reason: `${flagged.length} dari ${shown.length} soal yang tampil mencatat lebih dari 50% salah dan tampil minimal 10 kali.`
	};
}
