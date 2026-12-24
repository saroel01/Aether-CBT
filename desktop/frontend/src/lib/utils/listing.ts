import type { ActiveParticipant } from '../types';

export type Direction = 'asc' | 'desc';
export type Compare<T> = (a: T, b: T) => number;

const words = new Intl.Collator('id', { numeric: true, sensitivity: 'base' });

/** "Ruang 2" comes before "Ruang 10", and upper case makes no difference. */
export const compareText = (a: string, b: string): number => words.compare(a, b);

/** Sorts a copy. Equal rows always fall back to the same order, so they never trade places. */
export function sortRows<T>(rows: readonly T[], compare: Compare<T>, direction: Direction, ...ties: Compare<T>[]): T[] {
	const sign = direction === 'asc' ? 1 : -1;
	return [...rows].sort((a, b) => {
		const first = sign * compare(a, b);
		if (first) return first;
		for (const tie of ties) {
			const next = tie(a, b);
			if (next) return next;
		}
		return 0;
	});
}

/**
 * Keeps the rows that somebody is looking at where they are while new data comes in: only rows
 * that are gone leave the list, and new ones join at the end.
 */
export function keepOrder(shown: readonly string[], fresh: readonly string[]): string[] {
	const present = new Set(fresh);
	const kept = shown.filter((id) => present.has(id));
	const known = new Set(kept);
	return [...kept, ...fresh.filter((id) => !known.has(id))];
}

/** One page of a list. A page that no longer exists shows the last one instead. */
export function pageOf<T>(rows: readonly T[], wanted: number, size: number) {
	const pages = Math.max(1, Math.ceil(rows.length / size));
	const page = Math.min(Math.max(0, wanted), pages - 1);
	const start = page * size;
	return { rows: rows.slice(start, start + size), page, pages, start };
}

export type StudentStatus = 'locked' | 'offline' | 'left' | 'working';

/** A student can match several of these, for example locked and disconnected. */
export function hasStatus(row: ActiveParticipant, status: StudentStatus): boolean {
	switch (status) {
		case 'locked': return row.locked;
		case 'offline': return !row.connected;
		case 'left': return row.tabSwitchCount > 0;
		case 'working': return row.connected && !row.locked;
	}
}

/** Who needs somebody first: locked, then disconnected, then left the exam screen. */
export function urgency(row: ActiveParticipant): number {
	return row.locked ? 0 : !row.connected ? 1 : row.tabSwitchCount > 0 ? 2 : 3;
}
