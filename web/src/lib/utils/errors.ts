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

const RELOAD = 'Muat ulang halamannya, lalu pilih lagi.';
const RETRY = 'Coba lagi sebentar lagi.';

/** Messages of the server in English, by a part of their text. The first match counts, so the specific ones come first. */
const TRANSLATIONS: ReadonlyArray<readonly [string, string]> = [
	// Signing in
	['exam portal is currently closed', 'Portal ujian sedang ditutup sementara oleh admin. Hubungi pengawas ruang.'],
	['invalid exam token', 'Token ujian salah atau tidak ditemukan. Periksa kembali token di papan pengawas.'],
	['session has not started yet', 'Ujian dengan token ini belum dimulai. Tunggu petunjuk pengawas.'],
	['session has ended', 'Waktu ujian dengan token ini sudah berakhir.'],
	['session is not scheduled or active', 'Ujian dengan token ini belum dibuka.'],
	['session is not active', 'Ujian dengan token ini belum dibuka.'],
	['session is not currently active', 'Ujian ini sedang tidak dibuka.'],
	['student id not found', 'Nomor peserta tidak terdaftar. Periksa kembali kartu ujian Anda.'],
	['incorrect student password', 'Kata sandi peserta salah. Periksa kembali kartu ujian Anda.'],
	['username and password are required', 'Isi nama pengguna dan kata sandi.'],
	['session revoked or account inactive', 'Anda sudah keluar atau akun ini dinonaktifkan. Silakan masuk kembali.'],
	['invalid or expired token', 'Waktu masuk Anda sudah habis. Silakan masuk kembali.'],
	['missing authorization header', 'Silakan masuk kembali.'],
	['invalid token claims', 'Silakan masuk kembali.'],

	// Taking an exam
	['exam content session is invalid or expired', 'Soal tidak bisa dibuka lagi dari halaman ini. Kembali ke daftar ujian, lalu masuk lagi.'],
	['exam content is not available', 'Soal belum dipasang pada ujian ini. Tetap di tempat dan hubungi pengawas.'],
	['content not found', 'Soal belum dipasang pada ujian ini. Tetap di tempat dan hubungi pengawas.'],
	['exam session has already been submitted', 'Anda sudah mengumpulkan jawaban untuk ujian ini.'],
	['you are not eligible for this session', 'Nama Anda belum ada di daftar peserta ujian ini. Angkat tangan dan lapor ke pengawas.'],
	['session is locked', 'Ujian Anda sedang terkunci. Angkat tangan dan hubungi pengawas ruang.'],
	['already have an active exam session', 'Akun Anda masih aktif di perangkat lain. Minta pengawas memindahkan perangkat Anda.'],
	['students can only', 'Anda hanya bisa membuka ujian Anda sendiri. Silakan masuk kembali.'],
	['submission intake unavailable', 'Jawaban belum bisa diterima server. Jangan tutup halaman ini, jawaban dikirim ulang otomatis.'],

	// Passwords and accounts
	['new password must be at least 8 characters', 'Kata sandi baru minimal 8 karakter.'],
	['current password is incorrect', 'Kata sandi saat ini tidak sesuai.'],
	['current password is required', 'Isi kata sandi saat ini.'],
	['password must be at least 8', 'Kata sandi minimal 8 karakter.'],
	['password must be at least 6', 'Kata sandi minimal 6 karakter.'],
	['username already exists', 'Nama pengguna itu sudah dipakai. Pilih nama lain.'],
	['user not found', 'Akun tidak ditemukan. Muat ulang halamannya.'],
	["role must be 'admin'", 'Akun yang bisa dibuat di sini hanya akun admin.'],
	['name is required', 'Isi namanya.'],
	['no changes provided', 'Belum ada yang diubah.'],

	// Schedules
	['link a soal package to the exam before scheduling or activating', 'Ujian ini belum punya soal. Pilih soalnya di Daftar ujian, lalu simpan jadwalnya lagi.'],
	['link at least one class before activating', 'Pilih minimal satu kelas sebelum mengaktifkan jadwal.'],
	['active session must have at least one linked class', 'Jadwal yang aktif harus punya minimal satu kelas.'],
	['cannot unlink soal package while exam has a scheduled or active session', 'Soal tidak bisa dilepas selama ujian masih punya jadwal yang belum selesai.'],
	['exam has a scheduled or active session', 'Ujian ini masih punya jadwal yang belum selesai. Selesaikan atau nonaktifkan jadwalnya dulu.'],
	['session token overlaps another session', 'Token ini dipakai jadwal lain pada jam yang sama. Gunakan token lain.'],
	['unable to generate a non-overlapping exam token', 'Token baru belum bisa dibuat. Coba lagi.'],
	['session window invalid', 'Waktu selesai harus sesudah waktu mulai.'],
	['waktu_mulai/waktu_selesai must be', 'Isi tanggal dan jam mulai serta selesai dengan lengkap.'],
	['session validation failed', `Jadwal belum bisa diperiksa. ${RETRY}`],
	['referenced exam, class, or room not found', `Ujian, kelas, atau ruang yang dipilih sudah tidak ada. ${RELOAD}`],
	['one or more', `Ada pilihan yang sudah tidak tersedia. ${RELOAD}`],
	['referenced mapel or soal package not found', `Mata pelajaran atau soal yang dipilih sudah tidak ada. ${RELOAD}`],
	['exam session not found', 'Jadwal ujian tidak ditemukan. Mungkin sudah dihapus.'],
	['exam definition not found', 'Ujian tidak ditemukan. Mungkin sudah dihapus.'],
	['exam not found', 'Ujian tidak ditemukan. Mungkin sudah dihapus.'],
	['exam title is required', 'Isi judul ujian.'],

	// Watching a room
	['no active locked session found', 'Peserta ini sedang tidak dalam keadaan terkunci.'],
	['no active session found', 'Siswa ini sedang tidak mengerjakan ujian.'],
	['supervisor can only manage students in their assigned room', 'Pengawas hanya dapat mengelola peserta yang berada di ruang tugasnya.'],
	['only exam staff can view supervisor settings', 'Halaman ini hanya untuk pengawas dan admin.'],
	['room id required for admin', 'Pilih ruangnya dulu.'],
	['quarantined submission not found', 'Kiriman jawaban ini tidak ditemukan. Mungkin sudah diputuskan.'],

	// Questions
	['only .zip packages are accepted', 'Pilih berkas ZIP dari Quiz Crafter atau iSpring.'],
	['not a valid zip archive', 'Berkas ini bukan ZIP yang utuh. Buat lagi dari aplikasi pembuat soal, lalu unggah lagi.'],
	['must contain index.html', 'ZIP ini bukan soal dari Quiz Crafter atau iSpring. Kalau dari iSpring, ekspor ulang sebagai HTML5, lalu unggah lagi.'],
	['configured size limit', 'Ukuran berkas soal terlalu besar.'],
	['configured file-count limit', 'Isi berkas soal terlalu banyak. Kalau dari iSpring, ekspor ulang sebagai HTML5.'],
	['unsafe path', 'Berkas soal ini tidak bisa dipakai. Buat lagi dari aplikasi pembuat soal.'],
	['package is linked to an exam', 'Soal ini masih dipakai ujian. Ganti soal di ujian itu dulu.'],
	['package not found', 'Soal tidak ditemukan. Mungkin sudah dihapus.'],
	['no file uploaded', 'Pilih berkasnya dulu.'],
	["missing 'file' field", 'Pilih berkasnya dulu.'],
	['failed to read uploaded file', 'Berkas tidak bisa dibaca. Pilih lagi berkasnya.'],
	['failed to open uploaded file', 'Berkas tidak bisa dibaca. Pilih lagi berkasnya.'],

	// Lists of the school
	['no_id already exists', 'Nomor peserta itu sudah dipakai siswa lain.'],
	['no_id is required', 'Isi nomor peserta.'],
	['slug already exists', 'Kode sekolah itu sudah dipakai.'],
	['class id and subject id are required', 'Pilih kelas dan mata pelajarannya.'],
	['class or subject not found', `Kelas atau mata pelajaran yang dipilih sudah tidak ada. ${RELOAD}`],
	['mapping not found', 'Mata pelajaran itu sudah tidak terpasang di kelas ini.'],
	['class not found', 'Kelas tidak ditemukan. Mungkin sudah dihapus.'],
	['subject not found', 'Mata pelajaran tidak ditemukan. Mungkin sudah dihapus.'],
	['room not found', 'Ruang tidak ditemukan. Mungkin sudah dihapus.'],
	['student not found', 'Siswa tidak ditemukan. Mungkin sudah dihapus.'],
	['tenant not found', 'Sekolah tidak ditemukan.'],
	['tenant id is required', 'Sekolah tidak dikenali. Muat ulang halamannya.'],
	['session not found', 'Jadwal ujian tidak ditemukan. Mungkin sudah dihapus.'],
	['invalid export format', 'Pilih unduhan Excel, CSV, atau PDF.'],
	['failed to build excel', `Berkas Excel belum bisa dibuat. ${RETRY}`],
	['failed to render pdf', `Berkas PDF belum bisa dibuat. ${RETRY}`],

	// Requests
	['invalid request', 'Isian belum lengkap atau tidak sesuai. Periksa kembali formulirnya.'],
	['is required', 'Isian belum lengkap. Periksa kembali formulirnya.'],
	['api route not found', 'Halaman ini tidak cocok dengan versi server. Muat ulang halamannya.'],
	['insufficient permissions', 'Akun Anda tidak bisa membuka bagian ini.'],
	['unauthorized', 'Akun Anda tidak bisa membuka bagian ini.'],
	['access denied', 'Akun Anda tidak bisa membuka bagian ini.'],
	['forbidden', 'Akun Anda tidak bisa membuka bagian ini.']
];

const READING = /^failed to (?:authorize|calculate|check|fetch|find|iterate|list|load|query|read|resolve|retrieve|seek|serve|validate|verify)\b/;
const WRITING = /^failed to \w+/;
const INVALID_ID = /^invalid (?:\w+[ _]){0,4}id\b/;

const INDONESIAN = /\b(?:anda|atau|belum|bisa|coba|dan|dapat|dengan|di|gagal|hanya|harus|ini|isi|itu|jawaban|kelas|lagi|oleh|periksa|pilih|sedang|siswa|soal|sudah|tidak|ujian|untuk|waktu|wajib|yang)\b/i;
const ENGLISH = /\b(?:a|already|and|are|by|cannot|could|error|failed|for|found|invalid|is|missing|must|no|not|of|only|or|required|the|this|to|unable|unknown|with|without|you|your)\b/i;

/** Whether nobody has written this text for the people who read it here. */
export function looksEnglish(text: string): boolean {
	return ENGLISH.test(text) && !INDONESIAN.test(text);
}

export function translateServerError(raw: string, status = 0, context: ErrorContext = 'general'): string {
	const text = raw.trim();
	const fallback = status > 0 ? defaultMessageForStatus(status, context) : 'Terjadi kesalahan. Silakan coba lagi.';
	// The last pattern strips generic HTTP fallback strings of older versions.
	if (!text || /^(permintaan|gagal mengunduh berkas|unggah) gagal \(http \d+\)$/i.test(text)) return fallback;

	const lower = text.toLowerCase();
	if (lower.includes('invalid credentials')) {
		return context === 'student_login' ? 'Nomor peserta atau kata sandi tidak sesuai.' : 'Nama pengguna atau kata sandi salah.';
	}
	const known = TRANSLATIONS.find(([part]) => lower.includes(part));
	if (known) return known[1];
	if (READING.test(lower)) return `Data belum dapat dimuat. ${RETRY}`;
	if (WRITING.test(lower)) return `Perubahan belum tersimpan. ${RETRY}`;
	if (INVALID_ID.test(lower)) return `Pilihan ini tidak dikenali. ${RELOAD}`;
	if (looksEnglish(text)) return fallback;

	// Written in Indonesian: only a trailing "(HTTP xxx)" is removed.
	return text.replace(/\s*\(HTTP\s+\d+\)\s*$/i, '').trim() || fallback;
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
