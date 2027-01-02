// The questions a student or teacher sees, and what an answer to each type means.
// The Go side of this format is internal/soal.

export type QuestionType =
	| 'single' | 'trueFalse' | 'multiple' | 'text' | 'number' | 'order' | 'match'
	| 'blanks' | 'select' | 'words' | 'place' | 'hotspot' | 'essay' | 'info' | 'table';

export interface Cue { start: number; end: number; text: string }
export interface Media {
	kind: 'image' | 'audio' | 'video';
	file: number;
	width?: number;
	height?: number;
	/** What a picture shows, in words. */
	alt?: string;
	/** The part of the picture to show, as fractions, and a turn to the right in degrees. */
	crop?: [number, number, number, number];
	turn?: number;
	/** Of a sound or video: its name, how often it may be played, whether the student may move
	 * inside it, and the part to play in seconds. */
	title?: string;
	plays?: number;
	fixed?: boolean;
	start?: number;
	end?: number;
	volume?: number;
	transcript?: string;
	cues?: Cue[];
}
/** limit is the number of options a target takes. */
export interface Item { html?: string; media?: Media[]; area?: [number, number, number, number]; limit?: number }
export interface Cell { parts: Part[]; header?: boolean; span?: number; down?: number }
export interface Part { html?: string; gap?: number; table?: Cell[][] }
/** A text that several questions are about. Folded: it was read on a page of its own before. */
export interface Passage { title?: string; html: string; media?: Media[]; folded?: boolean }

export interface Question {
	type: QuestionType;
	html: string;
	points?: number;
	media?: Media[];
	options?: Item[];
	targets?: Item[];
	text?: Part[][];
	lists?: string[][];
	limit?: number;
	/** Fewest picks that count as an answer. */
	min?: number;
	/** An option may be used more than once. */
	reuse?: boolean;
	/** Every option belongs to a target. */
	every?: boolean;
	/** A number needs its unit. */
	unit?: boolean;
	min_words?: number;
	max_words?: number;
	/** Position in the passages that come along. */
	passage?: number;
	/** Asks what a student thinks: no right answer, no points. */
	opinion?: boolean;
}

export interface Sheet { title: string; questions: Question[]; files: number[]; passages?: Passage[] }

/** Positions refer to the order on the screen; the server knows what they stand for. */
export interface Answer {
	picks?: number[];
	order?: number[];
	/** Option in every target or gap; for "place" the target of every option. -1 is empty. */
	slots?: number[];
	text?: string;
	unit?: string;
	texts?: string[];
	points?: [number, number][];
}

export type Progress = 'empty' | 'part' | 'done';

export const letter = (i: number): string => String.fromCharCode(65 + i);

/** The mark in front of an option: B and S for true and false, letters for the rest. */
export function optionMark(q: Question, i: number): string {
	const word = q.type === 'trueFalse' ? plain(optionHtml(q, q.options?.[i] ?? {})) : '';
	return word === 'Benar' ? 'B' : word === 'Salah' ? 'S' : letter(i);
}
const range = (n: number): number[] => Array.from({ length: n }, (_, i) => i);

/** Types whose options stay visible in a tray next to the places they go to. */
export const hasTray = (q: Question): boolean => q.type === 'match' || q.type === 'words' || q.type === 'place';
export const isChoice = (q: Question): boolean => q.type === 'single' || q.type === 'trueFalse' || q.type === 'multiple';

export function slotCount(q: Question): number {
	if (q.type === 'match' || q.type === 'place' || q.type === 'table') return q.targets?.length ?? 0;
	const gaps = (parts: Part[]): number => parts.reduce((n, p) => n + (p.gap === undefined ? 0 : 1) + (p.table ?? []).flat().reduce((m, c) => m + gaps(c.parts), 0), 0);
	return (q.text ?? []).reduce((n, paragraph) => n + gaps(paragraph), 0);
}

/** Everything of a question that has files: its own, those of its parts and of its passage. */
export function mediaOf(q: Question, passage?: Passage): Media[] {
	return [q.media, ...(q.options ?? []).map(o => o.media), ...(q.targets ?? []).map(t => t.media), passage?.media].flatMap(l => l ?? []);
}

/** Every file a question needs, pictures inside its texts included. */
export function filesOf(q: Question & { explanation?: Passage }, passage?: Passage): number[] {
	const inText = [...JSON.stringify([q.html, q.text, q.options, q.targets, passage?.html, q.explanation?.html]).matchAll(/data-file=\\"(\d+)\\"/g)].map(m => Number(m[1]));
	return [...new Set([...mediaOf(q, passage).map(m => m.file), ...(q.explanation?.media ?? []).map(m => m.file), ...inText])];
}

/** The same forms of a number as the server reads: 1.000,5 and 1,000.5 included. */
export const isNumber = (text: string): boolean => {
	const t = text.replace(/\s/g, '').replace('−', '-');
	const last = Math.max(t.lastIndexOf(','), t.lastIndexOf('.'));
	const whole = t.includes(',') && t.includes('.') ? t.slice(0, last).replace(/[.,]/g, '') + t.slice(last) : t;
	return /^[-+]?\d+([.,]\d+)?$/.test(whole);
};

/** What stands for every page in lists: questions are counted, pages to read are not. */
export function numbering(questions: readonly Question[]): { mark: string; name: string }[] {
	let n = 0;
	return questions.map(q => (q.type === 'info' ? { mark: 'i', name: 'Bacaan' } : { mark: String(++n), name: 'Soal ' + n }));
}
export const countQuestions = (questions: readonly Question[]): number => questions.filter(q => q.type !== 'info').length;

export function progress(q: Question, a: Answer | undefined): Progress {
	const share = (filled: number, all: number): Progress => (filled === 0 ? 'empty' : filled < all ? 'part' : 'done');
	switch (q.type) {
		case 'info': return 'done';
		case 'single': case 'trueFalse': return a?.picks?.length ? 'done' : 'empty';
		case 'multiple': return share(a?.picks?.length ?? 0, q.min ?? 1);
		case 'number': {
			const given = share([a?.text, q.unit ? a?.unit : undefined].filter(t => t?.trim()).length, q.unit ? 2 : 1);
			return given === 'done' && !isNumber(a!.text!) ? 'part' : given;
		}
		case 'text': case 'essay': return a?.text?.trim() ? 'done' : 'empty';
		case 'order': return a?.order?.length ? 'done' : 'empty';
		case 'hotspot': return share(a?.points?.length ?? 0, q.min ?? 1);
		case 'blanks': return share((a?.texts ?? []).filter(t => t.trim()).length, slotCount(q));
		case 'place': {
			// Some options may belong nowhere, so a filled target counts, not a used option.
			const used = (a?.slots ?? []).filter(s => s >= 0);
			if (q.every) return share(used.length, q.options?.length ?? 0);
			return share(new Set(used).size, Math.min(slotCount(q), q.options?.length ?? 0));
		}
		default: return share((a?.slots ?? []).filter(s => s >= 0).length, slotCount(q));
	}
}

/** Options lying in a target or gap. */
export function contents(q: Question, a: Answer | undefined, slot: number): number[] {
	const slots = a?.slots ?? [];
	if (q.type === 'place') return range(slots.length).filter(i => slots[i] === slot);
	const option = slots[slot];
	return option === undefined || option < 0 ? [] : [option];
}

/** A target that takes no more options. */
export function isTaken(q: Question, a: Answer | undefined, slot: number): boolean {
	const limit = q.type === 'place' ? (q.targets?.[slot]?.limit ?? 0) : 0;
	return limit > 0 && contents(q, a, slot).length >= limit;
}

export function isUsed(q: Question, a: Answer | undefined, option: number): boolean {
	if (q.reuse) return false;
	const slots = a?.slots ?? [];
	return q.type === 'place' ? (slots[option] ?? -1) >= 0 : slots.includes(option);
}

const filled = (list: number[] | undefined, n: number): number[] => range(n).map(i => list?.[i] ?? -1);

/** Puts an option into a target or gap. It leaves the place it was in, unless it may be used again.
 * In a target for one option it takes the place of the one before; a full larger target keeps what it has. */
export function put(q: Question, a: Answer | undefined, slot: number, option: number): Answer {
	if (q.type === 'place') {
		const slots = filled(a?.slots, q.options?.length ?? 0);
		if (slots[option] === slot) return { slots };
		if (isTaken(q, a, slot)) {
			if (q.targets![slot]!.limit! > 1) return { slots };
			slots.forEach((t, i) => { if (t === slot) slots[i] = -1; });
		}
		slots[option] = slot;
		return { slots };
	}
	const slots = filled(a?.slots, slotCount(q));
	if (q.type !== 'select' && q.type !== 'table' && !q.reuse) slots.forEach((o, i) => { if (o === option) slots[i] = -1; });
	slots[slot] = option;
	return { slots };
}

/** Takes one option out of a target or gap. */
export function takeOut(q: Question, a: Answer | undefined, slot: number, option: number): Answer {
	const at = q.type === 'place' ? option : slot;
	return { slots: (a?.slots ?? []).map((s, i) => (i === at ? -1 : s)) };
}

export function pick(q: Question, a: Answer | undefined, option: number): Answer {
	if (q.type !== 'multiple') return { picks: [option] };
	const picks = a?.picks ?? [];
	if (picks.includes(option)) return { picks: picks.filter(p => p !== option) };
	return isFull(q, a) ? { picks } : { picks: [...picks, option] };
}

/** True when a question that takes a limited number of picks has them all. */
export const isFull = (q: Question, a: Answer | undefined): boolean =>
	q.type === 'multiple' && !!q.limit && (a?.picks?.length ?? 0) >= q.limit;

/** Questions that take several answers look different from those that take one. */
export const takesSeveral = (q: Question): boolean => q.type === 'multiple' || (q.type === 'hotspot' && q.limit !== 1);

/** How many options are ticked. Never says how many are right. */
export function pickedText(q: Question, a: Answer | undefined): string {
	return q.type === 'hotspot' ? `${a?.points?.length ?? 0} ditandai` : `${a?.picks?.length ?? 0} dipilih`;
}

/** Marks a point on the picture; pressing an existing mark removes it. */
export function mark(q: Question, a: Answer | undefined, point: [number, number], width: number, height: number): Answer {
	const points = a?.points ?? [];
	if (point.some(v => !(v >= 0 && v <= 1))) return { points };
	const near = points.findIndex(p => Math.hypot((p[0] - point[0]) * width, (p[1] - point[1]) * height) < 18);
	if (near >= 0) return { points: points.filter((_, i) => i !== near) };
	const next: [number, number] = [Number(point[0].toFixed(4)), Number(point[1].toFixed(4))];
	const kept = q.limit && points.length >= q.limit ? points.slice(points.length - q.limit + 1) : points;
	return { points: [...kept, next] };
}

export const currentOrder = (q: Question, a: Answer | undefined): number[] =>
	a?.order?.length ? a.order : range(q.options?.length ?? 0);

export function howTo(q: Question): string {
	switch (q.type) {
		// Where the options or the empty field say it all, a line of help on every question is only noise.
		case 'single': case 'trueFalse': case 'text': case 'number': case 'blanks': case 'select': case 'essay': return '';
		case 'multiple':
			if (q.min && q.min === q.limit) return `Pilih ${q.min} jawaban`;
			if (q.min) return q.limit ? `Pilih ${q.min} sampai ${q.limit} jawaban` : `Pilih paling sedikit ${q.min} jawaban`;
			return q.limit ? `Boleh pilih lebih dari satu, paling banyak ${q.limit}` : 'Boleh pilih lebih dari satu';
		case 'table': return 'Pilih satu jawaban untuk setiap pernyataan.';
		case 'order': return 'Tekan panah untuk memindahkan baris sampai urutannya benar.';
		case 'match': return 'Tekan sebuah kotak, lalu tekan pasangannya.' + (q.reuse ? ' Pilihan boleh dipakai lebih dari sekali.' : '');
		case 'words': return 'Tekan sebuah kotak, lalu tekan katanya.' + (q.reuse ? ' Kata boleh dipakai lebih dari sekali.' : '');
		case 'place': return `Tekan sebuah kotak, lalu tekan ${q.options?.some(o => o.media?.length) ? 'gambarnya' : 'pilihannya'}.`
			+ (q.targets?.some(t => t.limit !== 1) ? ' Satu kotak boleh berisi lebih dari satu.' : '');
		case 'hotspot': return q.min && q.min > 1 && q.min === q.limit ? `Tandai ${q.min} bagian gambar` : takesSeveral(q)
			? `Boleh tandai lebih dari satu bagian gambar${q.limit ? `, paling banyak ${q.limit}` : ''}`
			: 'Tekan bagian gambar yang menjadi jawaban Anda.';
		case 'info': return '';
	}
}

const TYPE_NAMES: Record<QuestionType, string> = {
	single: 'Pilihan ganda', trueFalse: 'Benar atau salah', multiple: 'Pilihan ganda kompleks', text: 'Isian singkat',
	number: 'Isian angka', order: 'Mengurutkan', match: 'Mencocokkan', blanks: 'Mengisi kalimat',
	select: 'Memilih kata', words: 'Menyusun kata', place: 'Menempatkan pilihan', hotspot: 'Menandai gambar',
	essay: 'Esai', info: 'Halaman bacaan', table: 'Tabel pernyataan'
};
export const typeName = (q: Pick<Question, 'type' | 'opinion'>): string => q.opinion && q.type === 'table' ? 'Skala sikap' : TYPE_NAMES[q.type];

export const pictures = (list: Media[] | undefined): Media[] => (list ?? []).filter(m => m.kind === 'image');
export const plain = (html: string | undefined): string =>
	(html ?? '').replace(/<math\b[^>]*aria-label="([^"]*)"[^>]*>.*?<\/math>/gs, ' $1 ').replace(/<img\b[^>]*\salt="([^"]+)"[^>]*>/g, ' $1 ').replace(/<[^>]+>/g, ' ').replace(/&nbsp;/g, ' ').replace(/&lt;/g, '<').replace(/&gt;/g, '>').replace(/&quot;|&#34;/g, '"')
		.replace(/&#39;/g, "'").replace(/&amp;/g, '&').replace(/\s+/g, ' ').trim();
export const isLong = (q: Question): boolean => plain(q.html).length > 400;

/** Picks the arrangement of question and answer that suits the content. */
export function layout(q: Question, passage?: Passage): string {
	const seen = pictures(q.media).length > 0;
	if (q.type === 'hotspot' || (q.type === 'place' && q.targets?.some(t => t.area))) return 'split wide';
	if (q.type === 'info') return '';
	if (passage && !passage.folded) return 'split';
	if (seen) return isLong(q) || hasTray(q) ? 'split' : 'split foto';
	if (isLong(q)) return 'split';
	return isChoice(q) && q.options?.some(o => pictures(o.media).length) ? 'roomy' : '';
}

export function wordCount(text: string | undefined, q?: Question): string {
	const n = (text ?? '').trim().split(/\s+/).filter(Boolean).length;
	const { min_words: min, max_words: max } = q ?? {};
	const asked = min && max ? `${min} sampai ${max} kata` : min ? `paling sedikit ${min} kata` : max ? `paling banyak ${max} kata` : '';
	return (n ? n + ' kata' : 'Belum ada tulisan') + (asked ? `, diminta ${asked}` : '');
}

/** How a picture that is cropped or turned is drawn: the size of what is seen, and the move of
 * the whole picture under it. Undefined when the picture is shown as it is. */
export function cropped(m: Media): { width: number; height: number; move: string; x: number; y: number } | undefined {
	if ((!m.crop && !m.turn) || !m.width || !m.height) return undefined;
	const [x, y, w, h] = m.crop ?? [0, 0, 1, 1];
	const width = w * m.width;
	const height = h * m.height;
	const move = m.turn === 90 ? `translate(${height} 0) rotate(90)` : m.turn === 180 ? `translate(${width} ${height}) rotate(180)`
		: m.turn === 270 ? `translate(0 ${width}) rotate(270)` : '';
	const lies = m.turn === 90 || m.turn === 270;
	return { width: lies ? height : width, height: lies ? width : height, move, x: -x * m.width, y: -y * m.height };
}

/** Shows true and false in Indonesian, whatever language the quiz was made in. */
export function optionHtml(q: Question, item: Item): string {
	const text = item.html ?? '';
	if (q.type !== 'trueFalse') return text;
	const word = plain(text).toLowerCase();
	return word === 'true' ? 'Benar' : word === 'false' ? 'Salah' : text;
}

/** Replaces the file numbers of pictures inside a text by their addresses. */
export const withFiles = (html: string | undefined, url: (file: number) => string): string =>
	(html ?? '').replace(/<img data-file="(\d+)"/g, (_, n: string) => {
		const address = url(Number(n));
		return address ? `<img data-file="${n}" src="${address}"` : `<img data-file="${n}"`;
	});

const ARABIC = '\u0600-\u06FF\u0750-\u077F\u08A0-\u08FF\uFB50-\uFDFF\uFE70-\uFEFC';
const ARABIC_RUN = new RegExp(`[${ARABIC}](?:[${ARABIC}\\s\\u200c-\\u200f()]*[${ARABIC}])?`, 'g');

/** Text of a teacher, made ready to read: a wide table scrolls by itself, Arabic is larger and
 * runs from right to left. */
export const readable = (html: string | undefined, url: (file: number) => string): string =>
	withFiles(html, url)
		.replace(/<table\b/gi, '<div class="gulir"><table').replace(/<\/table>/gi, '</table></div>')
		.replace(/<p(?=[\s>])(?![^>]*\sdir=)/gi, '<p dir="auto"')
		.split(/(<[^>]+>)/).map(part => (part.startsWith('<') ? part : part.replace(ARABIC_RUN, '<span class="arab" lang="ar" dir="rtl">$&</span>'))).join('');
