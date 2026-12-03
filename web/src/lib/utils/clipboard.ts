/**
 * Copies text to clipboard across both HTTPS and plain HTTP school LAN origins.
 * Falls back to a hidden textarea + execCommand('copy') when navigator.clipboard
 * is unavailable in non-secure contexts.
 */
export async function copyText(text: string): Promise<boolean> {
	if (!text) return false;
	if (typeof navigator !== 'undefined' && navigator.clipboard && window.isSecureContext) {
		try {
			await navigator.clipboard.writeText(text);
			return true;
		} catch {
			// Fall through to execCommand fallback.
		}
	}
	if (typeof document === 'undefined') return false;
	const el = document.createElement('textarea');
	el.value = text;
	el.setAttribute('readonly', '');
	el.style.position = 'fixed';
	el.style.top = '-9999px';
	el.style.opacity = '0';
	document.body.appendChild(el);
	el.select();
	el.setSelectionRange(0, el.value.length);
	let ok = false;
	try {
		ok = document.execCommand('copy');
	} catch {
		ok = false;
	}
	document.body.removeChild(el);
	return ok;
}

/**
 * Generates an unbiased cryptographically strong password using rejection sampling
 * and Fisher-Yates shuffling over crypto.getRandomValues.
 */
export function generateSecurePassword(length = 12): string {
	const upper = 'ABCDEFGHJKLMNPQRSTUVWXYZ';
	const lower = 'abcdefghijkmnopqrstuvwxyz';
	const digits = '23456789';
	const symbols = '!@#$%&*?';
	const all = upper + lower + digits + symbols;

	const randomIndex = (max: number): number => {
		const limit = Math.floor(0x100000000 / max) * max;
		const buf = new Uint32Array(1);
		let val = 0;
		do {
			crypto.getRandomValues(buf);
			val = buf[0] ?? 0;
		} while (val >= limit);
		return val % max;
	};

	const chars: string[] = [
		upper[randomIndex(upper.length)] ?? 'A',
		lower[randomIndex(lower.length)] ?? 'a',
		digits[randomIndex(digits.length)] ?? '2',
		symbols[randomIndex(symbols.length)] ?? '!'
	];

	while (chars.length < Math.max(8, length)) {
		chars.push(all[randomIndex(all.length)] ?? 'x');
	}

	for (let i = chars.length - 1; i > 0; i--) {
		const j = randomIndex(i + 1);
		const tmp = chars[i] ?? '';
		chars[i] = chars[j] ?? '';
		chars[j] = tmp;
	}
	return chars.join('');
}

export type ExamTokenMode = 'mixed' | 'letters' | 'digits';

const TOKEN_LETTERS = 'ABCDEFGHJKLMNPQRSTUVWXYZ'; // Excludes O and I
const TOKEN_DIGITS = '23456789'; // Excludes 0 and 1
const TOKEN_MIXED = TOKEN_LETTERS + TOKEN_DIGITS;

/**
 * Generates a cryptographically random, teacher-friendly exam token (6-7 chars).
 * Ambiguous characters (O, 0, I, 1) are excluded to prevent transcription errors.
 */
export function generateSessionToken(length: 6 | 7 = 6, mode: ExamTokenMode = 'mixed'): string {
	const charset = mode === 'letters' ? TOKEN_LETTERS : mode === 'digits' ? TOKEN_DIGITS : TOKEN_MIXED;
	const max = charset.length;
	const limit = Math.floor(0x100000000 / max) * max;
	const buf = new Uint32Array(1);
	let result = '';
	while (result.length < length) {
		crypto.getRandomValues(buf);
		const val = buf[0] ?? 0;
		if (val < limit) {
			result += charset[val % max] ?? 'A';
		}
	}
	return result;
}
