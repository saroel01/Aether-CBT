// SQLite CURRENT_TIMESTAMP returns UTC without an offset. RFC3339 and form values
// with a literal T have independent semantics and are left intact.
function parseStoredDateTime(iso: string): Date {
	const sqliteUTC = /^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}(?:\.\d+)?$/;
	return new Date(sqliteUTC.test(iso) ? iso.replace(' ', 'T') + 'Z' : iso);
}

export function formatDateTime(iso?: string | null): string {
	if (!iso) return '-';
	const d = parseStoredDateTime(iso);
	if (Number.isNaN(d.getTime())) return iso;
	return new Intl.DateTimeFormat('id-ID', {
		day: '2-digit',
		month: 'short',
		year: 'numeric',
		hour: '2-digit',
		minute: '2-digit',
		hour12: false
	}).format(d);
}

export function formatTime(iso?: string | null): string {
	if (!iso) return '-';
	const d = parseStoredDateTime(iso);
	if (Number.isNaN(d.getTime())) return '-';
	return new Intl.DateTimeFormat('id-ID', {
		hour: '2-digit',
		minute: '2-digit',
		second: '2-digit',
		hour12: false
	}).format(d);
}

export function formatBytes(bytes: number): string {
	if (!Number.isFinite(bytes) || bytes <= 0) return '0 B';
	const units = ['B', 'KB', 'MB', 'GB'];
	let value = bytes;
	let idx = 0;
	while (value >= 1024 && idx < units.length - 1) {
		value /= 1024;
		idx++;
	}
	return `${value.toFixed(idx === 0 ? 0 : 1)} ${units[idx] ?? 'B'}`;
}

export function toLocalDateTimeInput(iso?: string | null): string {
	if (!iso) return '';
	const d = parseStoredDateTime(iso);
	if (Number.isNaN(d.getTime())) return '';
	const pad = (n: number) => String(n).padStart(2, '0');
	return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

export function localInputToRFC3339(localValue: string): string {
	const d = new Date(localValue);
	if (Number.isNaN(d.getTime())) return localValue;
	return d.toISOString();
}
