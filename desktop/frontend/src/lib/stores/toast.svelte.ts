export type ToastKind = 'info' | 'success' | 'warning' | 'error';

export interface ToastItem {
	id: number;
	kind: ToastKind;
	message: string;
}

class ToastState {
	items = $state<ToastItem[]>([]);
	private nextId = 1;

	push(message: string, kind: ToastKind = 'info', durationMs = 4000): void {
		const id = this.nextId++;
		this.items = [...this.items, { id, kind, message }];
		if (durationMs > 0) {
			setTimeout(() => {
				this.dismiss(id);
			}, durationMs);
		}
	}

	success(message: string): void {
		this.push(message, 'success', 3800);
	}

	error(message: string): void {
		this.push(message, 'error', 5500);
	}

	warning(message: string): void {
		this.push(message, 'warning', 4800);
	}

	dismiss(id: number): void {
		this.items = this.items.filter((item) => item.id !== id);
	}
}

export const toastState = new ToastState();
