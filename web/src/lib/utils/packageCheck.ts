export interface PackageFinding {
	severity: 'error' | 'warning';
	code: string;
	message: string;
	fix?: string;
	question?: number;
	group?: string;
	group_number?: number;
	text?: string;
}

export interface PackageCheck {
	readable: boolean;
	total_questions: number;
	/** Below the total when each student gets a random part. */
	questions_per_student?: number;
	image_questions: number;
	/** Questions without points. */
	opinions?: number;
	quiz_title?: string;
	error_count: number;
	warning_count: number;
	findings: PackageFinding[];
	/** "crafter" for a quiz made in Aether Quiz Crafter. */
	source?: string;
}

interface CheckCounts { check_errors?: number | null; check_warnings?: number | null }

export function isPackageCheck(value: unknown): value is PackageCheck {
	return typeof value === 'object' && value !== null
		&& Array.isArray((value as Partial<PackageCheck>).findings)
		&& typeof (value as Partial<PackageCheck>).error_count === 'number';
}

export function checkStatus(pkg: CheckCounts): { label: string; tone: 'neutral' | 'success' | 'warning' | 'danger' } {
	if (pkg.check_errors == null) return { label: 'Belum diperiksa', tone: 'neutral' };
	if (pkg.check_errors > 0) return { label: 'Perlu diperbaiki', tone: 'danger' };
	if (pkg.check_warnings) return { label: 'Perlu dilihat', tone: 'warning' };
	return { label: 'Siap dipakai', tone: 'success' };
}

export function findingPlace(f: PackageFinding): string {
	if (!f.question && f.code === 'asset') return 'Di luar soal (misalnya sampul atau latar)';
	if (!f.question) return f.group ? 'Grup ' + f.group : 'Seluruh paket';
	return 'Soal nomor ' + f.question + (f.group && f.group_number ? ' (grup ' + f.group + ', urutan ke-' + f.group_number + ')' : '');
}

// Plain wording for a ZIP the server refused before looking at the questions.
export function zipIssue(status: number, message: string): string | undefined {
	if (status === 413 || message.includes('configured size limit')) return 'Ukuran ZIP terlalu besar. Kecilkan gambar atau video di dalam soal, lalu ekspor ulang.';
	if (message.includes('not a valid ZIP')) return 'File ZIP rusak atau tidak bisa dibuka. Buat lagi ZIP-nya dari aplikasi pembuat soal.';
	if (message.includes('must contain index.html')) return 'ZIP ini bukan soal dari Quiz Crafter atau iSpring. Untuk iSpring, pilih ZIP yang berisi seluruh folder hasil ekspor.';
	if (message.toLowerCase().includes('package')) return 'ZIP ini tidak bisa dipakai. Buat lagi ZIP-nya dari aplikasi pembuat soal.';
	return undefined;
}

const ROMAN: Record<string, number> = { VII: 7, VIII: 8, IX: 9, X: 10, XI: 11, XII: 12 };

function grades(text: string): number[] {
	const roman = [...text.matchAll(/(?<![\p{L}\d])(?:XII|XI|X|IX|VIII|VII)(?![\p{L}\d])/gu)].map(m => ROMAN[m[0]] ?? 0);
	const digits = [...text.matchAll(/(?<![\p{L}\d])1[0-2](?![\p{L}\d])/gu)].map(m => Number(m[0]));
	return [...roman, ...digits];
}

// Teachers often start from a colleague's file and forget its title. Students see the
// exam's own title, but another grade in the old one may mean that the wrong file was chosen.
export function titleOfOtherGrade(report: PackageCheck, name: string): boolean {
	const title = grades(report.quiz_title ?? '');
	const expected = grades(name);
	return title.length > 0 && expected.length > 0 && !title.some(g => expected.includes(g));
}

export type AspectState = 'error' | 'warning' | 'ok' | 'unknown';
export interface FindingGroup { severity: PackageFinding['severity']; message: string; fix?: string; places: PackageFinding[] }
export interface CheckAspect { key: string; label: string; state: AspectState; summary: string; groups: FindingGroup[] }

const ASPECTS = [
	{ key: 'content', label: 'Isi ZIP', codes: ['player_file', 'unreadable', 'no_questions', 'survey_only', 'type_unknown', 'text_object', 'gaps', 'drag_shapes', 'drag_empty', 'slide_extra', 'page_only'] },
	{ key: 'key', label: 'Kunci jawaban', codes: ['no_key', 'option_empty', 'option_repeated', 'answers_copied'] },
	{ key: 'points', label: 'Nilai soal', codes: ['no_points', 'points_per_answer', 'essay_points', 'not_scored', 'penalty'] },
	{ key: 'media', label: 'Gambar, audio, dan video', codes: ['asset', 'asset_unknown', 'hotspot_picture'] },
	{ key: 'draw', label: 'Jumlah soal acak', codes: ['draw_exceeds_pool', 'draw_points_differ', 'quiz_draw'] }
];

const RANK: Record<AspectState, number> = { error: 0, warning: 1, unknown: 2, ok: 3 };

// The report as a teacher's checklist: what was checked, and per kind of problem one
// explanation with the questions it applies to. Problems come first.
export function checkAspects(report: PackageCheck): CheckAspect[] {
	const truncated = report.error_count + report.warning_count > report.findings.length;
	const incomplete = report.findings.some(f => f.code === 'player_file');
	const notChecked = (key: string) => (!report.readable && key !== 'content')
		|| (key === 'media' && incomplete);

	return ASPECTS.map(({ key, label, codes }): CheckAspect => {
		const found = report.findings.filter(f => codes.includes(f.code));
		const groups = new Map<string, FindingGroup>();
		for (const f of found) {
			const id = f.code + f.message + (f.fix ?? '');
			const group = groups.get(id) ?? { severity: f.severity, message: f.message, fix: f.fix, places: [] };
			group.places.push(f);
			groups.set(id, group);
		}
		const state: AspectState = found.some(f => f.severity === 'error') ? 'error'
			: found.length ? 'warning'
			: notChecked(key) || truncated ? 'unknown' : 'ok';
		const questions = new Set(found.filter(f => f.question).map(f => f.question)).size;
		const amount = questions ? questions + ' soal ' : key === 'draw' ? found.length + ' grup ' : '';
		const summary = state === 'error' ? amount + 'perlu diperbaiki'
			: state === 'warning' ? amount + 'sebaiknya dilihat'
			: state === 'unknown' ? 'belum bisa diperiksa'
			: key === 'media' ? (report.image_questions ? report.image_questions + ' soal bergambar, lengkap' : 'tidak ada masalah')
			: 'tidak ada masalah';
		return { key, label, state, summary: summary.charAt(0).toUpperCase() + summary.slice(1), groups: [...groups.values()] };
	}).sort((a, b) => RANK[a.state] - RANK[b.state]);
}

export interface Verdict { state: AspectState; title: string; advice: string }

export function checkVerdict(report: PackageCheck, refused: boolean): Verdict {
	const maker = report.source === 'crafter' ? 'Quiz Crafter' : 'iSpring';
	if (report.error_count) return refused
		? { state: 'error', title: 'Soal belum bisa dipakai', advice: `Soal tidak disimpan. Perbaiki yang bertanda merah di ${maker}, ekspor ulang, lalu unggah lagi.` }
		: { state: 'error', title: 'Jangan dipakai untuk ujian dulu', advice: `Perbaiki yang bertanda merah di ${maker}, ekspor ulang, lalu unggah sebagai paket baru.` };
	if (!report.readable) return { state: 'unknown', title: 'Isi soal belum bisa diperiksa', advice: 'Soal tersimpan, tetapi coba dulu sendiri sebelum dipakai untuk ujian.' };
	if (report.warning_count) return { state: 'warning', title: 'Bisa dipakai, tetapi ada yang sebaiknya dilihat', advice: 'Soal sudah tersimpan. Lihat catatan bertanda kuning di bawah ini.' };
	return { state: 'ok', title: 'Soal siap dipakai', advice: 'Tidak ada yang perlu diperbaiki.' };
}

// A plain-text to-do list to take along to the computer that has iSpring.
export function repairList(report: PackageCheck, name: string): string {
	const lines = ['Daftar perbaikan soal: ' + name];
	for (const group of checkAspects(report).flatMap(a => a.groups)) {
		lines.push('', group.message);
		if (group.fix) lines.push('Cara memperbaiki: ' + group.fix);
		for (const place of group.places) lines.push('- ' + findingPlace(place) + (place.text ? ': ' + place.text : ''));
	}
	return lines.join('\n');
}
