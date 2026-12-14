import type { AuthUser, UserRole } from '#lib/types/api.js';

const SESSION_KEY = 'aether_session_v2';
const STAFF_KEY = 'aether_staff_room';
const ATTEMPT_KEY = 'aether_exam_attempt_v2';
const DEVICE_ID_KEY = 'aether_device_id_v1';

export interface StoredSession {
	token: string;
	user: AuthUser;
	examToken?: string;
}

export interface StoredAttempt {
	sessionId: number;
	attemptId?: string;
	attemptToken: string;
	leaseEpoch?: number;
	examLabel: string;
	pesertaId: number;
	pesertaNoId: string;
}

function isRecord(value: unknown): value is Record<string, unknown> {
	return typeof value === 'object' && value !== null;
}

function isValidRole(value: unknown): value is UserRole {
	return value === 'superadmin' || value === 'admin' || value === 'teacher' || value === 'supervisor' || value === 'student';
}

function readSession(): StoredSession | null {
	if (typeof window === 'undefined') return null;
	try {
		const raw = localStorage.getItem(SESSION_KEY);
		if (!raw) return null;
		const parsed: unknown = JSON.parse(raw);
		if (!isRecord(parsed) || typeof parsed.token !== 'string' || !isRecord(parsed.user)) {
			return null;
		}
		const u = parsed.user;
		if (typeof u.id !== 'number' || typeof u.tenant_id !== 'number' || !isValidRole(u.role)) {
			return null;
		}
		return parsed as unknown as StoredSession;
	} catch {
		return null;
	}
}

function readAttempt(): StoredAttempt | null {
	if (typeof window === 'undefined') return null;
	try {
		const raw = localStorage.getItem(ATTEMPT_KEY);
		if (!raw) return null;
		const parsed: unknown = JSON.parse(raw);
		if (
			!isRecord(parsed) ||
			typeof parsed.sessionId !== 'number' ||
			typeof parsed.attemptToken !== 'string' ||
			typeof parsed.pesertaId !== 'number'
		) {
			return null;
		}
		return parsed as unknown as StoredAttempt;
	} catch {
		return null;
	}
}

class AuthState {
	session = $state<StoredSession | null>(readSession());
	attempt = $state<StoredAttempt | null>(readAttempt());

	token = $derived(this.session?.token ?? null);
	user = $derived(this.session?.user ?? null);
	role = $derived(this.session?.user.role ?? null);
	tenantId = $derived(this.session?.user.tenant_id ?? 1);
	examToken = $derived(this.session?.examToken ?? '');
	isAuthenticated = $derived(Boolean(this.session?.token && this.session?.user));

	private roomFallback = 0;
	get staffingId(): number {
		if (this.role !== 'teacher' || typeof window === 'undefined') return 0;
		try { return Number(sessionStorage.getItem(STAFF_KEY)); }
		catch { return this.roomFallback; }
	}

	setStaffing(id: number): void {
		if (typeof window === 'undefined') return;
		this.roomFallback = id;
		try {
			if (id > 0) sessionStorage.setItem(STAFF_KEY, String(id));
			else sessionStorage.removeItem(STAFF_KEY);
		} catch { /* The current tab still works without session storage. */ }
	}

	setSession(token: string, user: AuthUser, examToken?: string): void {
		const next: StoredSession = examToken ? { token, user, examToken } : { token, user };
		this.setStaffing(0);
		this.session = next;
		if (typeof window !== 'undefined') {
			try {
				localStorage.setItem(SESSION_KEY, JSON.stringify(next));
			} catch {
				// Ignore storage errors.
			}
		}
	}

	getDeviceId(): string {
		if (typeof window === 'undefined') return '';
		try {
			const existing = localStorage.getItem(DEVICE_ID_KEY);
			if (existing && existing.trim().length >= 8) {
				return existing.trim();
			}
		} catch {
			// Fall through to ephemeral ID if storage is blocked.
		}
		const generated =
			typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function'
				? `dev_${crypto.randomUUID()}`
				: `dev_${Date.now().toString(36)}_${Math.random().toString(36).slice(2, 12)}`;
		try {
			localStorage.setItem(DEVICE_ID_KEY, generated);
		} catch {
			// Ignore storage errors.
		}
		return generated;
	}

	setAttempt(attempt: StoredAttempt): void {
		this.attempt = attempt;
		if (typeof window !== 'undefined') {
			try {
				localStorage.setItem(ATTEMPT_KEY, JSON.stringify(attempt));
			} catch {
				// Ignore storage errors.
			}
		}
	}

	clearAttempt(): void {
		this.attempt = null;
		if (typeof window !== 'undefined') {
			try {
				localStorage.removeItem(ATTEMPT_KEY);
			} catch {
				// Ignore storage errors.
			}
		}
	}

	logout(): void {
		this.setStaffing(0);
		this.session = null;
		this.attempt = null;
		if (typeof window !== 'undefined') {
			try {
				localStorage.removeItem(SESSION_KEY);
				localStorage.removeItem(ATTEMPT_KEY);
			} catch {
				// Ignore storage errors.
			}
		}
	}
}

export const authState = new AuthState();
