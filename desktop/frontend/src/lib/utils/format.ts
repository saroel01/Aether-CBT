export function formatUptime(totalSeconds: number): string {
	if (!Number.isFinite(totalSeconds) || totalSeconds <= 0) {
		return '0 detik';
	}
	const hrs = Math.floor(totalSeconds / 3600);
	const mins = Math.floor((totalSeconds % 3600) / 60);
	const secs = Math.floor(totalSeconds % 60);
	if (hrs > 0) {
		return `${hrs}j ${String(mins).padStart(2, '0')}m ${String(secs).padStart(2, '0')}d`;
	}
	if (mins > 0) {
		return `${mins}m ${String(secs).padStart(2, '0')}d`;
	}
	return `${secs} detik`;
}

export function formatBytes(bytes: number): string {
	if (!Number.isFinite(bytes) || bytes <= 0) return '0 B';
	const kb = 1024;
	const mb = kb * 1024;
	const gb = mb * 1024;
	if (bytes >= gb) return `${(bytes / gb).toFixed(1)} GB`;
	if (bytes >= mb) return `${(bytes / mb).toFixed(1)} MB`;
	if (bytes >= kb) return `${(bytes / kb).toFixed(1)} KB`;
	return `${bytes} B`;
}

export function formatRelativeSeconds(unixSec: number): string {
	if (!unixSec) return '-';
	const diff = Math.max(0, Math.floor(Date.now() / 1000) - unixSec);
	if (diff < 5) return 'Baru saja';
	if (diff < 60) return `${diff} dtk lalu`;
	const mins = Math.floor(diff / 60);
	return `${mins} mnt lalu`;
}

export function getErrorMessage(err: unknown, fallback = 'Terjadi kesalahan yang tidak terduga.'): string {
	if (typeof err === 'string' && err.trim() !== '') return err;
	if (err instanceof Error && err.message.trim() !== '') return err.message;
	return fallback;
}

export async function copyToClipboard(text: string): Promise<boolean> {
	try {
		if (navigator.clipboard && navigator.clipboard.writeText) {
			await navigator.clipboard.writeText(text);
			return true;
		}
	} catch {
		// Fall back to textarea copy below.
	}
	try {
		const el = document.createElement('textarea');
		el.value = text;
		el.style.position = 'fixed';
		el.style.opacity = '0';
		document.body.appendChild(el);
		el.select();
		const ok = document.execCommand('copy');
		document.body.removeChild(el);
		return ok;
	} catch {
		return false;
	}
}
