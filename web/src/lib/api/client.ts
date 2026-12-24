import { goto } from '$app/navigation';
import { authState } from '#lib/stores/auth.svelte.js';
import { teacherLoginFor } from '#lib/utils/portal.js';
import type { ApiResponse } from '#lib/types/api.js';
import { ApiError, translateServerError } from '#lib/utils/errors.js';

const RAW_BASE = (import.meta.env.VITE_API_BASE as string | undefined) ?? '';
const API_BASE = RAW_BASE.trim() !== '' ? RAW_BASE.replace(/\/+$/, '') : '/api';
const DEFAULT_TENANT_ID = (import.meta.env.VITE_TENANT_ID as string | undefined) ?? '1';
const DEFAULT_TIMEOUT_MS = 15_000;

function extractErrorMessage(payload: unknown, status: number): string {
	if (typeof payload === 'object' && payload !== null) {
		const record = payload as { error?: unknown; message?: unknown };
		if (typeof record.error === 'string' && record.error.trim() !== '') {
			return record.error.trim();
		}
		if (typeof record.message === 'string' && record.message.trim() !== '') {
			return record.message.trim();
		}
	}
	if (typeof payload === 'string' && payload.trim() !== '') {
		return payload.trim();
	}
	return translateServerError('', status);
}

export function apiUrl(path: string): string {
	const clean = path.startsWith('/') ? path : `/${path}`;
	return `${API_BASE}${clean}`;
}

function buildHeaders(isFormData = false): Record<string, string> {
	const headers: Record<string, string> = {};
	if (!isFormData) {
		headers['Content-Type'] = 'application/json';
	}
	const token = authState.token;
	if (token) {
		headers['Authorization'] = `Bearer ${token}`;
	}
	if (authState.staffingId) headers['X-Staffing-ID'] = String(authState.staffingId);
	const tid = authState.user?.tenant_id ? String(authState.user.tenant_id) : DEFAULT_TENANT_ID;
	if (tid) {
		headers['X-Tenant-ID'] = tid;
	}
	return headers;
}

function qrCodeUrl(text: string): string {
	return apiUrl(`/qrcode?text=${encodeURIComponent(text)}`);
}

export function studentLoginQrUrl(token: string, noId?: string): string {
	const origin = typeof window !== 'undefined' ? window.location.origin : '';
	const params = new URLSearchParams({ token });
	if (noId) params.set('no_id', noId);
	return qrCodeUrl(`${origin}/?${params.toString()}`);
}

export function studentCardQrUrl(noId: string): string {
	const origin = typeof window !== 'undefined' ? window.location.origin : '';
	const params = new URLSearchParams({ no_id: noId });
	return qrCodeUrl(`${origin}/?${params.toString()}`);
}

function redirectOnUnauthorized(): void {
	const teacher = authState.role === 'teacher';
	authState.logout();
	if (typeof window === 'undefined') return;
	const p = window.location.pathname;
	if (teacher || p.startsWith('/teacher') || p.startsWith('/supervisor')) {
		void goto(teacherLoginFor(p + window.location.search), { replaceState: true });
	} else if (p.startsWith('/student') && p !== '/student/login' && p !== '/student/results') {
		void goto('/student/login', { replaceState: true });
	} else if (p.startsWith('/admin') && p !== '/admin') {
		void goto('/admin', { replaceState: true });
	}
}

interface RequestOptions {
	method?: 'GET' | 'POST' | 'PUT' | 'DELETE';
	body?: unknown;
	raw401?: boolean;
	timeoutMs?: number;
}

export async function apiRequest<T>(path: string, options: RequestOptions = {}): Promise<ApiResponse<T>> {
	const { method = 'GET', body, raw401 = false, timeoutMs = DEFAULT_TIMEOUT_MS } = options;
	const isFormData = typeof FormData !== 'undefined' && body instanceof FormData;

	const controller = new AbortController();
	const timer = setTimeout(() => controller.abort(), timeoutMs);

	let serializedBody: BodyInit | undefined;
	if (body !== undefined) {
		serializedBody = isFormData ? (body as FormData) : JSON.stringify(body);
	}

	try {
		const res = await fetch(apiUrl(path), {
			method,
			headers: buildHeaders(isFormData),
			body: serializedBody,
			signal: controller.signal
		});

		if (res.status === 401 && !raw401) {
			redirectOnUnauthorized();
			throw new ApiError('Sesi berakhir. Silakan masuk kembali.', 401);
		}

		const contentType = res.headers.get('content-type') ?? '';
		const isJson = contentType.includes('application/json');
		const payload: unknown = isJson ? await res.json().catch(() => null) : await res.text().catch(() => '');

		if (!res.ok) {
			const errorData =
				typeof payload === 'object' && payload !== null && 'data' in payload
					? (payload as { data?: unknown }).data
					: undefined;
			throw new ApiError(extractErrorMessage(payload, res.status), res.status, errorData);
		}

		if (isJson && typeof payload === 'object' && payload !== null && 'data' in payload) {
			return payload as ApiResponse<T>;
		}
		return {
			status: 'success',
			message: 'OK',
			data: payload as T
		};
	} finally {
		clearTimeout(timer);
	}
}

/** Pictures need the sign-in header, so an <img> cannot load them by address. */
export async function apiPicture(path: string, signal: AbortSignal): Promise<string> {
	const res = await fetch(apiUrl(path), { headers: buildHeaders(true), signal });
	if (!res.ok) throw new ApiError('Gambar tidak dapat dimuat.', res.status);
	return URL.createObjectURL(await res.blob());
}

export async function apiDownloadBlob(path: string, fallbackFilename: string,
	options?: { body?: unknown; contentType: string }): Promise<void> {
	const post = options?.body !== undefined;
	const res = await fetch(apiUrl(path), {
		method: post ? 'POST' : 'GET',
		headers: buildHeaders(!post),
		body: post ? JSON.stringify(options?.body) : undefined,
		signal: post ? AbortSignal.timeout(120_000) : undefined
	});
	if (res.status === 401) {
		redirectOnUnauthorized();
		throw new ApiError('Sesi berakhir. Silakan masuk kembali.', 401);
	}
	if (!res.ok) {
		let parsed: unknown = null;
		try {
			parsed = await res.json();
		} catch {
			parsed = null;
		}
		throw new ApiError(extractErrorMessage(parsed, res.status), res.status);
	}

	const disposition = res.headers.get('content-disposition') ?? '';
	const named = /filename\*=UTF-8''([^;]+)/i.exec(disposition);
	const match = /filename="?([^";]+)"?/i.exec(disposition);
	const filename = (named && decodeURIComponent(named[1]!)) ?? match?.[1] ?? fallbackFilename;

	if (options && res.headers.get('content-type')?.split(';')[0]?.trim() !== options.contentType) {
		throw new ApiError('Server tidak mengirim berkas yang diminta. Periksa status sebelum mengulang.', 502);
	}
	const blob = await res.blob();
	if (options && !blob.size) throw new ApiError('Berkas yang diterima kosong. Periksa status sebelum mengulang.', 502);
	saveBlob(blob, filename);
}

export function saveBlob(blob: Blob, filename: string): void {
	const objectUrl = URL.createObjectURL(blob);
	try {
		const anchor = document.createElement('a');
		anchor.href = objectUrl;
		anchor.download = filename;
		document.body.appendChild(anchor);
		anchor.click();
		document.body.removeChild(anchor);
	} finally {
		setTimeout(() => URL.revokeObjectURL(objectUrl), 1000);
	}
}

export function apiUploadWithProgress<T>(
	path: string,
	formData: FormData,
	onProgress?: (percent: number) => void,
	options: { signal?: AbortSignal; idleMs?: number } = {}
): Promise<ApiResponse<T>> {
	return new Promise((resolve, reject) => {
		const xhr = new XMLHttpRequest();
		xhr.open('POST', apiUrl(path), true);

		const headers = buildHeaders(true);
		for (const [k, v] of Object.entries(headers)) xhr.setRequestHeader(k, v);

		let timer: ReturnType<typeof setTimeout> | undefined;
		let finished = false;
		let loaded = 0;
		function finish(fn: () => void) {
			if (finished) return;
			finished = true;
			clearTimeout(timer);
			options.signal?.removeEventListener('abort', cancel);
			fn();
		}
		function cancel() {
			finish(() => reject(new ApiError('Unggahan dibatalkan.', 0)));
			xhr.abort();
		}
		function armDeadline() {
			if (!options.idleMs) return;
			clearTimeout(timer);
			timer = setTimeout(() => {
				finish(() => reject(new ApiError('Tidak ada kemajuan unggah atau jawaban server.', 408)));
				xhr.abort();
			}, options.idleMs);
		}

		xhr.upload.onprogress = (ev) => {
			if (ev.loaded > loaded) {
				loaded = ev.loaded;
				armDeadline();
			}
			if (ev.lengthComputable && onProgress && !finished) {
				onProgress(Math.round((ev.loaded / ev.total) * 100));
			}
		};

		xhr.onload = () => finish(() => {
			if (xhr.status === 401) {
				redirectOnUnauthorized();
				reject(new ApiError('Sesi berakhir. Silakan masuk kembali.', 401));
				return;
			}
			let parsed: unknown = null;
			try {
				parsed = JSON.parse(xhr.responseText);
			} catch {
				parsed = null;
			}
			if (xhr.status >= 200 && xhr.status < 300) {
				if (parsed && typeof parsed === 'object' && 'data' in parsed) {
					resolve(parsed as ApiResponse<T>);
				} else {
					resolve({ status: 'success', message: 'OK', data: parsed as T });
				}
				return;
			}
			const errorData = parsed && typeof parsed === 'object' && 'data' in parsed ? (parsed as { data?: unknown }).data : undefined;
			reject(new ApiError(extractErrorMessage(parsed, xhr.status), xhr.status, errorData));
		});

		xhr.onerror = () => finish(() => reject(new ApiError('Koneksi terputus saat mengunggah berkas.', 0)));
		xhr.onabort = () => finish(() => reject(new ApiError('Unggahan dibatalkan.', 0)));
		xhr.ontimeout = () => finish(() => reject(new ApiError('Waktu unggah habis.', 408)));
		if (options.signal?.aborted) { cancel(); return; }
		options.signal?.addEventListener('abort', cancel, { once: true });
		armDeadline();
		xhr.send(formData);
	});
}
