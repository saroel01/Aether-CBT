// The student page of Aether Quiz Crafter; player.js is copied from there (scripts/copycrafter).
import type { Played } from '#lib/exam/files.svelte.js';
import type { Answer } from '#lib/exam/sheet.js';

export interface CrafterScreen {
	files: Record<string, { file: number; type: string; width?: number; height?: number }>;
	/** Position in the sheet of every question. */
	at: number[];
	[part: string]: unknown;
}
export interface Note { kind: 'bad' | 'off' | 'warn' | 'good'; text: string }
export interface ExamState {
	/** Seconds left, or null while that is not known. */
	left: number | null;
	note: Note | null;
	canFull: boolean;
	full: boolean;
}
/** What the server sends with every step; only the page of Crafter reads inside. */
export interface StepStart { next: number; reply: unknown }
export interface StepView extends ExamView {
	flush(): Promise<unknown>;
}
export function mountSteps(target: HTMLElement, options: {
	start: StepStart;
	student: string;
	animate: boolean;
	state: ExamState;
	sounds: { played(key: string): Played; setPlayed(key: string, played: Played): void };
	on: {
		step(event: Record<string, unknown>): Promise<{ next: number; reply: unknown }>;
		hold(event: Record<string, unknown> | null): void;
		load(files: CrafterScreen['files']): void;
		finish(): void;
		close(): void;
		full(): void;
		failed(error: unknown): void;
	};
}): StepView;
export interface ExamView {
	update(state: Partial<ExamState>): void;
	file(id: string, url: string): void;
	close(): void;
}
export function mountExam(target: HTMLElement, options: {
	screen: CrafterScreen;
	student: string;
	animate: boolean;
	start: { index: number; answers: Answer[]; unsure: boolean[] };
	/** Of a test in two parts: the one the student is in, where it begins, and the questions of both. */
	part?: { part: 1 | 2; from: number; total: number };
	state: ExamState;
	sounds: { played(key: string): Played; setPlayed(key: string, played: Played): void };
	on: {
		answer(position: number, answer: Answer): void;
		unsure(position: number): void;
		move(position: number): void;
		finish(): void;
		full(): void;
		failed(error: unknown): void;
	};
}): ExamView;
