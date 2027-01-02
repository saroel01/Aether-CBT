/** The result of a test of ability, in the words of the server. It is never a score. */
export interface AbilityResult {
	title: string;
	known: boolean;
	lines: string[];
	/** The level of the questions given in Part 2. */
	second?: string;
	/** Easiest first. */
	levels: AbilityLevel[];
	topics?: AbilityLevel[];
	hint?: string;
}

export interface AbilityLevel {
	name: string;
	right: number;
	of: number;
	/** The level the student reached. */
	here?: boolean;
	note?: string;
}

/** How many students got how far, easiest first, for the teacher of a class. */
export function abilitySpread(results: AbilityResult[]): { label: string; count: number }[] {
	const names = [...new Set(results.flatMap((r) => r.levels.map((l) => l.name)))];
	const reached = (name: string) => results.filter((r) => r.levels.some((l) => l.here && l.name === name)).length;
	const below = results.filter((r) => r.known && !r.levels.some((l) => l.here)).length;
	const unknown = results.filter((r) => !r.known).length;
	return [
		...(below ? [{ label: 'Masih berlatih', count: below }] : []),
		...names.map((name) => ({ label: `Sampai ${name}`, count: reached(name) })),
		...(unknown ? [{ label: 'Belum bisa ditentukan', count: unknown }] : [])
	];
}

export const levelText = (l: AbilityLevel): string => l.of ? `${l.right} dari ${l.of} benar` : 'belum diuji';
