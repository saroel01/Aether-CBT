import type { EssayGradingState } from '../types/api.js';

export function essayGradeLabel(state: EssayGradingState | undefined): string {
	switch (state) {
		case 'pending': return 'Perlu dikoreksi';
		case 'blank': return 'Tidak dijawab';
		case 'graded': return 'Sudah dikoreksi';
		case 'legacy': return 'Riwayat koreksi tidak tersedia';
		default: return '';
	}
}

export function needsGradeReason(state: EssayGradingState | undefined, version: number | undefined): boolean {
	return state === 'blank' || state === 'graded' || state === 'legacy' || (version ?? 0) > 0;
}

export function draftEssayPoints(state: EssayGradingState | undefined, points: number): string {
	return state === 'pending' || state === 'blank' ? '' : String(points);
}

export function isPendingEssayCount(value: unknown): value is number {
	return typeof value === 'number' && Number.isSafeInteger(value) && value > 0;
}
