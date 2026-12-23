export type SchoolTimezone = 'Asia/Jakarta' | 'Asia/Makassar' | 'Asia/Jayapura';

const SCHOOL_OFFSETS: Record<SchoolTimezone, string> = {
 'Asia/Jakarta': '+07:00', 'Asia/Makassar': '+08:00', 'Asia/Jayapura': '+09:00'
};
const SCHOOL_ZONE_LABELS: Record<SchoolTimezone, string> = {
 'Asia/Jakarta': 'WIB', 'Asia/Makassar': 'WITA', 'Asia/Jayapura': 'WIT'
};

export const schoolZoneLabel = (zone: SchoolTimezone) => SCHOOL_ZONE_LABELS[zone];

// SQLite CURRENT_TIMESTAMP returns UTC without an offset. RFC3339 and form values
// with a literal T have independent semantics and are left intact.
function parseStoredDateTime(iso: string): Date {
	const sqliteUTC = /^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}(?:\.\d+)?$/;
	return new Date(sqliteUTC.test(iso) ? iso.replace(' ', 'T') + 'Z' : iso);
}

export function formatDateTime(iso?: string | null, timeZone?: SchoolTimezone): string {
	if (!iso) return '-';
	const d = parseStoredDateTime(iso);
	if (Number.isNaN(d.getTime())) return iso;
	return new Intl.DateTimeFormat('id-ID', {
		day: '2-digit',
		month: 'short',
		year: 'numeric',
		hour: '2-digit',
		minute: '2-digit',
		hour12: false,
		timeZone
	}).format(d);
}

export function formatTime(iso?: string | null, timeZone?: SchoolTimezone): string {
	if (!iso) return '-';
	const d = parseStoredDateTime(iso);
	if (Number.isNaN(d.getTime())) return '-';
	return new Intl.DateTimeFormat('id-ID', {
		hour: '2-digit',
		minute: '2-digit',
		second: '2-digit',
		hour12: false,
		timeZone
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

export function toLocalDateTimeInput(iso?: string | null, zone?: SchoolTimezone): string {
	if (!iso) return '';
	const d = parseStoredDateTime(iso);
	if (Number.isNaN(d.getTime())) return '';
	if (zone) {
		const parts = new Intl.DateTimeFormat('en-CA', {
			timeZone: zone, year: 'numeric', month: '2-digit', day: '2-digit',
			hour: '2-digit', minute: '2-digit', hourCycle: 'h23'
		}).formatToParts(d);
		const field = (type: string) => parts.find(p => p.type === type)?.value;
		return `${field('year')}-${field('month')}-${field('day')}T${field('hour')}:${field('minute')}`;
	}
	const pad = (n: number) => String(n).padStart(2, '0');
	return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

export function localInputToRFC3339(localValue: string, zone?: SchoolTimezone): string {
	const d = new Date(zone ? localValue + SCHOOL_OFFSETS[zone] : localValue);
	if (Number.isNaN(d.getTime())) return localValue;
	return d.toISOString();
}

const scoreNumber = new Intl.NumberFormat('id-ID', { minimumFractionDigits: 1, maximumFractionDigits: 1 });

/** A score out of 100 as the server rounded it, always with one decimal: 58,3. */
export function formatScore(score?: number | null): string {
	return typeof score === 'number' && Number.isFinite(score) ? scoreNumber.format(score) : '';
}
