/** Common school subjects keep one familiar colour everywhere; the class level never changes it. */
const HUES: ReadonlyArray<readonly [RegExp, number]> = [
	[/matematika|\bmtk\b/, 262],
	[/indonesia/, 12],
	[/inggris/, 305],
	[/fisika/, 232],
	[/kimia/, 195],
	[/biologi/, 150],
	[/sejarah/, 48],
	[/geografi/, 125],
	[/ekonomi|akuntansi/, 85],
	[/sosiologi|antropologi/, 338],
	[/agama|pai\b|akidah|fikih|qur/, 170],
	[/pancasila|kewarganegaraan|ppkn|pkn/, 28],
	[/informatika|\btik\b|komputer/, 215],
	[/seni|prakarya|budaya/, 322],
	[/jasmani|olahraga|pjok/, 105],
	[/arab|jepang|jerman|mandarin|prancis|korea/, 283]
];

/** Colour angle for a subject. Unknown names still get the same angle every time. */
export function subjectHue(name: string): number {
	const plain = name.toLowerCase();
	const known = HUES.find(([pattern]) => pattern.test(plain));
	if (known) return known[1];
	const stem = plain.replace(/\b(x|xi|xii|vii|viii|ix|\d+)\b/g, '').trim();
	const hash = [...stem].reduce((sum, char) => (sum * 31 + (char.codePointAt(0) ?? 0)) % 9973, 7);
	return HUES[hash % HUES.length]?.[1] ?? 262;
}

/** The sections of the UTBK go by the abbreviations students know. */
const SECTIONS: Readonly<Record<string, string>> = {
	'penalaran umum': 'PU', 'pengetahuan dan pemahaman umum': 'PPU', 'pemahaman bacaan dan menulis': 'PBM', 'pengetahuan kuantitatif': 'PK',
	'literasi ilmu pengetahuan': 'LIP', 'literasi bahasa indonesia': 'LBI', 'literasi bahasa inggris': 'LBE', 'penalaran matematika': 'PM'
};

/** Three letters that tell subjects apart: "Bahasa Inggris" becomes "Ing". */
export function subjectShort(name: string): string {
	const section = SECTIONS[name.trim().toLowerCase()];
	if (section) return section;
	const words = name.replace(/^(uas|uts|pas|pts|ujian|penilaian akhir semester)\s+/i, '').trim().split(/\s+/);
	const generic = /^(bahasa|pendidikan|ilmu|seni)$/i;
	const word = words.find((part) => !generic.test(part)) ?? words[0] ?? '';
	return word.slice(0, 1).toUpperCase() + word.slice(1, 3).toLowerCase() || '?';
}

export const MAKEUP_NAME = 'Ujian susulan';

/** What a duty is marked with. A makeup room holds several subjects, so none of them may stand for it. */
export function dutySubject(row: { exam_name: string; subject: string }): string {
	return row.exam_name === MAKEUP_NAME ? MAKEUP_NAME : row.subject || row.exam_name;
}
