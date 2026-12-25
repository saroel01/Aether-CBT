// The questions a student or teacher sees, and what an answer to each type means.
// The Go side of this format is internal/soal.

export type QuestionType =
	| 'single' | 'trueFalse' | 'multiple' | 'text' | 'number' | 'order' | 'match'
	| 'blanks' | 'select' | 'words' | 'place' | 'hotspot' | 'essay' | 'info';

export interface Media { kind: 'image' | 'audio' | 'video'; file: number; width?: number; height?: number }
export interface Item { html?: string; media?: Media[]; area?: [number, number, number, number] }
export interface Part { html?: string; gap?: number }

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
}

export interface Sheet { title: string; questions: Question[]; files: number[] }

/** Positions refer to the order on the screen; the server knows what they stand for. */
export interface Answer {
	picks?: number[];
	order?: number[];
	/** Option in every target or gap; for "place" the target of every option. -1 is empty. */
	slots?: number[];
	text?: string;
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
	if (q.type === 'match' || q.type === 'place') return q.targets?.length ?? 0;
	return (q.text ?? []).flat().filter(p => p.gap !== undefined).length;
}

export function progress(q: Question, a: Answer | undefined): Progress {
	const share = (filled: number, all: number): Progress => (filled === 0 ? 'empty' : filled < all ? 'part' : 'done');
	switch (q.type) {
		case 'info': return 'done';
		case 'single': case 'trueFalse': case 'multiple': return a?.picks?.length ? 'done' : 'empty';
		case 'text': case 'number': case 'essay': return a?.text?.trim() ? 'done' : 'empty';
		case 'order': return a?.order?.length ? 'done' : 'empty';
		case 'hotspot': return a?.points?.length ? 'done' : 'empty';
		case 'blanks': return share((a?.texts ?? []).filter(t => t.trim()).length, slotCount(q));
		case 'place': {
			// Some options may belong nowhere, so a filled target counts, not a used option.
			const used = (a?.slots ?? []).filter(s => s >= 0);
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

export function isUsed(q: Question, a: Answer | undefined, option: number): boolean {
	const slots = a?.slots ?? [];
	return q.type === 'place' ? (slots[option] ?? -1) >= 0 : slots.includes(option);
}

const filled = (list: number[] | undefined, n: number): number[] => range(n).map(i => list?.[i] ?? -1);

/** Puts an option into a target or gap; it leaves the place it was in. */
export function put(q: Question, a: Answer | undefined, slot: number, option: number): Answer {
	if (q.type === 'place') {
		const slots = filled(a?.slots, q.options?.length ?? 0);
		slots[option] = slot;
		return { slots };
	}
	const slots = filled(a?.slots, slotCount(q));
	if (q.type !== 'select') slots.forEach((o, i) => { if (o === option) slots[i] = -1; });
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
		case 'multiple': return q.limit ? `Boleh pilih lebih dari satu, paling banyak ${q.limit}` : 'Boleh pilih lebih dari satu';
		case 'order': return 'Tekan panah untuk memindahkan baris sampai urutannya benar.';
		case 'match': return 'Tekan sebuah kotak, lalu tekan pasangannya.';
		case 'words': return 'Tekan sebuah kotak, lalu tekan katanya.';
		case 'place': return q.options?.some(o => o.media?.length)
			? 'Tekan sebuah kotak, lalu tekan gambarnya. Satu kotak boleh berisi lebih dari satu.'
			: 'Tekan sebuah kotak, lalu tekan pilihannya. Satu kotak boleh berisi lebih dari satu.';
		case 'hotspot': return takesSeveral(q)
			? `Boleh tandai lebih dari satu bagian gambar${q.limit ? `, paling banyak ${q.limit}` : ''}`
			: 'Tekan bagian gambar yang menjadi jawaban Anda.';
		case 'info': return '';
	}
}

const TYPE_NAMES: Record<QuestionType, string> = {
	single: 'Pilihan ganda', trueFalse: 'Benar atau salah', multiple: 'Pilihan ganda kompleks', text: 'Isian singkat',
	number: 'Isian angka', order: 'Mengurutkan', match: 'Mencocokkan', blanks: 'Mengisi kalimat',
	select: 'Memilih kata', words: 'Menyusun kata', place: 'Menempatkan pilihan', hotspot: 'Menandai gambar',
	essay: 'Esai', info: 'Halaman bacaan'
};
export const typeName = (type: QuestionType): string => TYPE_NAMES[type];

export const pictures = (list: Media[] | undefined): Media[] => (list ?? []).filter(m => m.kind === 'image');
export const plain = (html: string | undefined): string =>
	(html ?? '').replace(/<[^>]+>/g, ' ').replace(/&nbsp;/g, ' ').replace(/&lt;/g, '<').replace(/&gt;/g, '>').replace(/&quot;|&#34;/g, '"')
		.replace(/&#39;/g, "'").replace(/&amp;/g, '&').replace(/\s+/g, ' ').trim();
export const isLong = (q: Question): boolean => plain(q.html).length > 400;

/** Picks the arrangement of question and answer that suits the content. */
export function layout(q: Question): string {
	const seen = pictures(q.media).length > 0;
	if (q.type === 'hotspot' || (q.type === 'place' && q.targets?.some(t => t.area))) return 'split wide';
	if (q.type === 'info') return '';
	if (seen) return isLong(q) || hasTray(q) ? 'split' : 'split foto';
	if (isLong(q)) return 'split';
	return isChoice(q) && q.options?.some(o => pictures(o.media).length) ? 'roomy' : '';
}

export function wordCount(text: string | undefined): string {
	const n = (text ?? '').trim().split(/\s+/).filter(Boolean).length;
	return n ? n + ' kata' : 'Belum ada tulisan';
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
