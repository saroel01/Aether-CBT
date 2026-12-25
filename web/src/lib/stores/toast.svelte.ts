export type ToastTone = 'success' | 'error' | 'warning' | 'info';

export interface ToastItem {
	id: string;
	tone: ToastTone;
	message: string;
}

class ToastState {
	items = $state<ToastItem[]>([]);
	/** True while the exam shows the messages in its own bar, clear of its buttons. */
	inline = $state(false);
	private timers = new Map<string, ReturnType<typeof setTimeout>>();

	add(tone: ToastTone, message: string, durationMs = 4200): string {
		const id = `${Date.now()}-${Math.random().toString(36).slice(2, 8)}`;
		this.items = [...this.items, { id, tone, message }];
		if (durationMs > 0) {
			const handle = setTimeout(() => {
				this.dismiss(id);
			}, durationMs);
			this.timers.set(id, handle);
		}
		return id;
	}

	dismiss(id: string): void {
		const handle = this.timers.get(id);
		if (handle) {
			clearTimeout(handle);
			this.timers.delete(id);
		}
		this.items = this.items.filter((item) => item.id !== id);
	}

	success(message: string, durationMs?: number): string {
		return this.add('success', message, durationMs);
	}

	error(message: string, durationMs?: number): string {
		return this.add('error', message, durationMs ?? 5500);
	}

	warning(message: string, durationMs?: number): string {
		return this.add('warning', message, durationMs ?? 5000);
	}

	info(message: string, durationMs?: number): string {
		return this.add('info', message, durationMs);
	}
}

export const toastState = new ToastState();
