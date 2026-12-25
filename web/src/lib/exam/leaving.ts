/** What students read about leaving the exam. The server sets how often it is allowed; an
 * unknown limit (0) names no number rather than a wrong one. */
export function leaveRule(limit: number): string {
	const end = 'ujian dikunci sampai pengawas membukanya.';
	if (limit <= 0) return `Kalau terus terulang, ${end}`;
	return limit === 1 ? `Sekali keluar, ${end}` : `Pada kali ke-${limit}, ${end}`;
}

/** The warning after leaving: how often so far, and what the next time does. */
export function leaveWarning(count: number, limit: number): { count: string; next: string } {
	const times = limit > 0 ? `${count} dari ${limit} kali` : `${count} kali`;
	if (limit > 0 && count >= limit) return { count: times, next: 'Ujian akan dikunci. Panggil pengawas.' };
	if (limit > 0 && count === limit - 1) return { count: times, next: 'Sekali lagi, ujian dikunci sampai pengawas membukanya.' };
	return { count: times, next: leaveRule(limit) };
}
