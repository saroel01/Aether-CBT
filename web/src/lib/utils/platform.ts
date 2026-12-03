export function isMacOS(): boolean {
	if (typeof navigator === 'undefined') return false;
	const ua = navigator.userAgent || '';
	const platform = (navigator as { userAgentData?: { platform?: string } }).userAgentData?.platform ?? navigator.platform ?? '';
	return /Mac|iPhone|iPad|iPod/i.test(platform) || /Macintosh/i.test(ua);
}

export function isIOSDevice(): boolean {
	if (typeof navigator === 'undefined') return false;
	const ua = navigator.userAgent || '';
	return /iPhone|iPad|iPod/i.test(ua) || (navigator.platform === 'MacIntel' && navigator.maxTouchPoints > 1);
}

export function supportsFullscreen(): boolean {
	if (typeof document === 'undefined') return false;
	if (isIOSDevice() && /iPhone/i.test(navigator.userAgent)) {
		return false;
	}
	const el = document.documentElement as HTMLElement & {
		webkitRequestFullscreen?: () => Promise<void> | void;
	};
	return Boolean(document.fullscreenEnabled || el.requestFullscreen || el.webkitRequestFullscreen);
}

export async function toggleFullscreen(): Promise<boolean> {
	if (typeof document === 'undefined' || !supportsFullscreen()) return false;
	const doc = document as Document & {
		webkitFullscreenElement?: Element | null;
		webkitExitFullscreen?: () => Promise<void> | void;
	};
	const el = document.documentElement as HTMLElement & {
		webkitRequestFullscreen?: () => Promise<void> | void;
	};

	try {
		if (doc.fullscreenElement || doc.webkitFullscreenElement) {
			if (doc.exitFullscreen) await doc.exitFullscreen();
			else if (doc.webkitExitFullscreen) await doc.webkitExitFullscreen();
			return false;
		}
		if (el.requestFullscreen) await el.requestFullscreen();
		else if (el.webkitRequestFullscreen) await el.webkitRequestFullscreen();
		return true;
	} catch {
		return false;
	}
}

export function printShortcutLabel(): string {
	return isMacOS() ? 'Cmd+P' : 'Ctrl+P';
}

export function prefersReducedMotion(): boolean {
	if (typeof window === 'undefined' || !window.matchMedia) return false;
	return window.matchMedia('(prefers-reduced-motion: reduce)').matches;
}

/**
 * Ref-counted scroll lock so stacked modals/drawers never clear body overflow
 * prematurely when one overlay closes while another remains open.
 */
let scrollLockCount = 0;
export function lockBodyScroll(): () => void {
	if (typeof document === 'undefined') return () => {};
	scrollLockCount++;
	if (scrollLockCount === 1) {
		document.body.style.overflow = 'hidden';
	}
	let released = false;
	return () => {
		if (released) return;
		released = true;
		scrollLockCount = Math.max(0, scrollLockCount - 1);
		if (scrollLockCount === 0) {
			document.body.style.overflow = '';
		}
	};
}
