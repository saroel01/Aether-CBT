export type ErrorContext = 'student_login' | 'staff_login' | 'exam' | 'supervisor' | 'password' | 'general';

export class ApiError extends Error {
	readonly status: number;
	readonly data?: unknown;

	constructor(message: string, status: number, data?: unknown) {
		super(message);
		this.name = 'ApiError';
		this.status = status;
		this.data = data;
	}
}

function defaultMessageForStatus(status: number, context: ErrorContext): string {
	switch (status) {
		case 400:
			return 'Data yang dikirim belum lengkap atau tidak valid. Periksa kembali isian Anda.';
		case 401:
			if (context === 'student_login') {
				return 'Nomor peserta, kata sandi, atau token ujian tidak sesuai.';
			}
			if (context === 'staff_login') {
				return 'Nama pengguna atau kata sandi salah.';
			}
			return 'Sesi berakhir. Silakan masuk kembali.';
		case 403:
			return 'Anda tidak memiliki izin untuk melakukan tindakan ini.';
		case 404:
			return 'Data yang diminta tidak ditemukan.';
		case 409:
			return 'Data bertabrakan dengan catatan yang sudah ada.';
		case 422:
			return 'Permintaan belum dapat diproses karena syarat belum terpenuhi.';
		case 429:
			return 'Terlalu banyak percobaan. Tunggu sebentar lalu coba lagi.';
		default:
			if (status >= 500) {
				return 'Terjadi gangguan pada server. Hubungi proktor atau coba beberapa saat lagi.';
			}
			return 'Permintaan tidak dapat diproses. Silakan coba lagi.';
	}
}

export function translateServerError(raw: string, status = 0, context: ErrorContext = 'general'): string {
	const text = raw.trim();
	if (!text) {
		return status > 0 ? defaultMessageForStatus(status, context) : 'Terjadi kesalahan. Silakan coba lagi.';
	}

	const lower = text.toLowerCase();

	// Strip legacy generic HTTP fallback strings if ever encountered
	if (/^(permintaan|gagal mengunduh berkas|unggah) gagal \(http \d+\)$/i.test(text)) {
		return defaultMessageForStatus(status, context);
	}

	// Student & staff login errors
	if (lower.includes('exam portal is currently closed')) {
		return 'Portal ujian sedang ditutup sementara oleh admin. Hubungi pengawas ruang.';
	}
	if (lower.includes('invalid exam token')) {
		return 'Token ujian salah atau tidak ditemukan. Periksa kembali token di papan pengawas.';
	}
	if (lower.includes('session has not started yet')) {
		return 'Gelombang ujian untuk token ini belum dimulai. Tunggu instruksi pengawas.';
	}
	if (lower.includes('session has ended')) {
		return 'Waktu gelombang ujian untuk token ini sudah berakhir.';
	}
	if (lower.includes('session is not scheduled or active') || lower.includes('session is not active')) {
		return 'Gelombang ujian untuk token ini belum diaktifkan.';
	}
	if (lower.includes('student id not found')) {
		return 'Nomor peserta tidak terdaftar. Periksa kembali kartu ujian Anda.';
	}
	if (lower.includes('incorrect student password')) {
		return 'Kata sandi peserta salah. Periksa kembali kartu ujian Anda.';
	}
	if (lower.includes('invalid credentials')) {
		return context === 'student_login'
			? 'Nomor peserta atau kata sandi tidak sesuai.'
			: 'Nama pengguna atau kata sandi salah.';
	}
	if (lower.includes('supervisor accounts must log in via')) {
		return 'Akun pengawas ruang harus masuk melalui tab Pengawas.';
	}

	// Exam start & runtime errors
	if (lower.includes('exam content is not available')) {
		return 'Soal belum dipasang pada ujian ini. Tetap di tempat dan hubungi pengawas.';
	}
	if (lower.includes('exam session has already been submitted')) {
		return 'Anda sudah mengumpulkan jawaban untuk gelombang ujian ini.';
	}
	if (lower.includes('you are not eligible for this session')) {
		return 'Anda belum dimasukkan ke gelombang ujian ini. Angkat tangan dan lapor ke pengawas.';
	}
	if (lower.includes('session is locked')) {
		return 'Sesi ujian Anda sedang terkunci. Angkat tangan dan hubungi pengawas ruang.';
	}
	if (lower.includes('already have an active exam session')) {
		return 'Akun Anda masih aktif di perangkat lain. Minta pengawas memindahkan perangkat Anda.';
	}

	// Password & profile errors
	if (lower.includes('new password must be at least 8 characters')) {
		return 'Kata sandi baru minimal 8 karakter.';
	}
	if (lower.includes('current password is incorrect')) {
		return 'Kata sandi saat ini tidak sesuai.';
	}
	if (lower.includes('password must be at least 8')) {
		return 'Kata sandi minimal 8 karakter.';
	}
	if (lower.includes('password must be at least 6')) {
		return 'Kata sandi minimal 6 karakter.';
	}

	// Scheduling & validation errors
	if (lower.includes('link a soal package to the exam before scheduling or activating')) {
		return 'Tempelkan paket soal ke definisi ujian terlebih dahulu sebelum menjadwalkan atau mengaktifkan.';
	}
	if (lower.includes('link at least one class before activating') || lower.includes('active session must have at least one linked class')) {
		return 'Tautkan minimal satu kelas ke gelombang ini sebelum mengaktifkan.';
	}
	if (lower.includes('cannot unlink soal package while exam has a scheduled or active session')) {
		return 'Paket soal tidak dapat dilepas selama ujian masih memiliki gelombang terjadwal atau aktif.';
	}
	if (lower.includes('session token overlaps another session')) {
		return 'Token ujian bertabrakan dengan gelombang lain pada jam yang sama. Gunakan token lain.';
	}
	if (lower.includes('session window invalid')) {
		return 'Waktu selesai gelombang harus lebih akhir daripada waktu mulai.';
	}

	// Supervisor action errors
	if (lower.includes('no active locked session found')) {
		return 'Peserta ini sedang tidak dalam keadaan terkunci.';
	}
	if (lower.includes('supervisor can only manage students in their assigned room')) {
		return 'Pengawas hanya dapat mengelola peserta yang berada di ruang tugasnya.';
	}
	if (lower.includes('invalid request body')) {
		return 'Format data yang dikirim tidak valid. Periksa kembali isian formulir.';
	}

	// Already Indonesian or specific domain message: remove any trailing "(HTTP xxx)" if present
	return text.replace(/\s*\(HTTP\s+\d+\)\s*$/i, '').trim() || defaultMessageForStatus(status, context);
}

export function getErrorMessage(
	err: unknown,
	fallback = 'Terjadi kesalahan. Silakan coba lagi.',
	context: ErrorContext = 'general'
): string {
	if (err instanceof ApiError) {
		const translated = translateServerError(err.message, err.status, context);
		return translated || fallback;
	}
	if (err instanceof Error) {
		if (err.name === 'AbortError') {
			return 'Permintaan melebihi batas waktu. Periksa koneksi jaringan.';
		}
		if (err.message.toLowerCase().includes('failed to fetch')) {
			return 'Tidak dapat terhubung ke server ujian. Periksa jaringan ruangan.';
		}
		return translateServerError(err.message, 0, context) || fallback;
	}
	if (typeof err === 'string' && err.trim() !== '') {
		return translateServerError(err, 0, context);
	}
	return fallback;
}
