export type ThemePreference = 'light' | 'dark' | 'system';
export type ResolvedTheme = 'light' | 'dark';

const STORAGE_KEY = 'aether_theme';

function readStoredPreference(): ThemePreference {
	if (typeof window === 'undefined') return 'system';
	try {
		const raw = localStorage.getItem(STORAGE_KEY);
		if (raw === 'light' || raw === 'dark' || raw === 'system') return raw;
	} catch {
		// Ignore storage restrictions.
	}
	return 'system';
}

function getSystemTheme(): ResolvedTheme {
	if (typeof window === 'undefined' || !window.matchMedia) return 'light';
	return window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light';
}

function applyToDocument(resolved: ResolvedTheme): void {
	if (typeof document === 'undefined') return;
	document.documentElement.dataset.theme = resolved;
	document.documentElement.style.colorScheme = resolved;
}

class ThemeState {
	preference = $state<ThemePreference>(readStoredPreference());
	system = $state<ResolvedTheme>(getSystemTheme());
	resolved = $derived<ResolvedTheme>(this.preference === 'system' ? this.system : this.preference);

	constructor() {
		if (typeof window !== 'undefined' && window.matchMedia) {
			const mq = window.matchMedia('(prefers-color-scheme: dark)');
			const onChange = (e: MediaQueryListEvent) => {
				this.system = e.matches ? 'dark' : 'light';
				if (this.preference === 'system') {
					applyToDocument(this.system);
				}
			};
			mq.addEventListener('change', onChange);
			applyToDocument(this.preference === 'system' ? this.system : this.preference);
		}
	}

	set(pref: ThemePreference): void {
		this.preference = pref;
		try {
			localStorage.setItem(STORAGE_KEY, pref);
		} catch {
			// Ignore storage restrictions.
		}
		applyToDocument(pref === 'system' ? this.system : pref);
	}
}

export const themeState = new ThemeState();
