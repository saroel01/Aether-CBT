import type { ToastItem } from '#lib/stores/toast.svelte.js';

export type NoticeKind = 'bad' | 'off' | 'warn' | 'good';
export interface Notice { kind: NoticeKind; text: string; /** Speaks up at once. */ urgent?: boolean }

interface State {
	/** False when the device refuses to keep the answers. */
	saved: boolean;
	toast?: ToastItem;
	online: boolean;
	/** Seconds left, or undefined while that is not known. */
	remaining?: number;
	unfinished: number;
	timeDelayed: boolean;
	reconnected: boolean;
	/** The questions come one by one, so nothing goes on without the server. */
	stepwise?: boolean;
}

/** The last minutes, in which the time stays in view. */
export const isLow = (remaining?: number): boolean => remaining !== undefined && remaining <= 300;

/** The one thing a student has to know now, the most important first. Both screens show it. */
export function examNotice({ saved, toast, online, remaining, unfinished, timeDelayed, reconnected, stepwise }: State): Notice | undefined {
	if (!saved) return { kind: 'bad', text: 'Jawaban tidak tersimpan. Jangan tutup halaman ini, panggil pengawas.', urgent: true };
	if (toast) return { kind: toast.tone === 'success' ? 'good' : toast.tone === 'info' ? 'warn' : 'bad', text: toast.message };
	if (!online) return { kind: 'off', text: stepwise ? 'Sambungan terputus. Jawaban Anda aman di perangkat ini. Soal berlanjut setelah tersambung.' : 'Sambungan terputus. Tetap kerjakan, jawaban Anda aman dan dikirim nanti.', urgent: true };
	if (isLow(remaining)) return { kind: 'warn', text: ((remaining ?? 0) <= 60 ? 'Kurang dari 1 menit, lalu jawaban Anda dikumpulkan.' : 'Waktu hampir habis.') + (stepwise ? '' : unfinished ? ` ${unfinished} soal belum selesai.` : ' Semua soal sudah dijawab.') };
	if (timeDelayed) return { kind: 'warn', text: 'Waktu belum diperbarui. Kalau terus begini, panggil pengawas.' };
	if (reconnected) return { kind: 'good', text: 'Sudah tersambung lagi.' };
	return undefined;
}
