// Exchanged over removable media. The receiving server revalidates the public
// key and its hash; parsing the JSON here alone never grants trust.
export interface PublicCard {
	id: string;
	identity: string;
}
export interface Peer {
	id: string;
	name: string;
}

export function readCard(raw: string): PublicCard {
	const invalid = new Error('Pilih berkas identitas yang diunduh dari server lain.');
	let value: unknown;
	try { value = JSON.parse(raw); } catch { throw invalid; }
	if (!value || typeof value !== 'object' || Object.keys(value).length !== 2 ||
		!('id' in value) || typeof value.id !== 'string' || !/^[a-f0-9]{64}$/.test(value.id) ||
		!('identity' in value) || typeof value.identity !== 'string' || !/^aether1:[A-Za-z0-9_-]{130}$/.test(value.identity)) {
		throw invalid;
	}
	return { id: value.id, identity: value.identity };
}

export function writeCard({ id, identity }: PublicCard): string {
	return JSON.stringify({ id, identity });
}

export function displayFingerprint(id: string): string {
	return id.match(/.{1,8}/g)?.join(' ') ?? '';
}

export function canPair(localId: string, peers: Peer[], id: string, name: string): boolean {
	const key = name.trim().toLowerCase();
	return Boolean(key && localId !== id && !peers.some(p => p.id === id || p.name.trim().toLowerCase() === key));
}

type Action = 'prepare' | 'receipt' | 'activate' | 'return' | '';
type State = 'prepared' | 'assigned' | 'returned' | 'imported' | 'active' | 'sealed';
export interface Transfer {
	transfer_id: string;
	session_id: number;
	peer_id: string;
	state: State;
	action: Action;
	documents_available?: boolean;
}
export interface Directory {
	documents_ready?: boolean;
	essay_return_ready?: boolean;
	local_corrections_ready?: boolean;
	identity: Peer & PublicCard;
	peers: Peer[];
	sessions: Transfer[];
}

interface Step {
	action: Action;
	importState: 'imported' | 'assigned' | 'active' | 'returned' | null;
	label: string;
	hint: string;
}

export const incomingWave: Step = { action: '', importState: 'imported', label: 'Menerima gelombang baru',
	hint: 'Nama sekolah, kelas, ruang, dan daftar peserta harus sama. Soal dan jadwal akan ditambahkan bersama gelombang.' };

const steps: Record<State | 'new', Step> = {
	new: { action: 'prepare', importState: null, label: 'Belum dipindahkan',
		hint: 'Siapkan berkas sebelum ujian dimulai. Di server tujuan, pilih Terima gelombang baru.' },
	prepared: { action: 'prepare', importState: 'assigned', label: 'Menunggu bukti penerimaan',
		hint: 'Terima berkas ujian di server tujuan, lalu bawa bukti penerimaannya ke sini.' },
	imported: { action: 'receipt', importState: 'active', label: 'Menunggu izin pelaksanaan',
		hint: 'Kirim bukti ke server asal, lalu impor izin di sini. Jangan ubah soal, jadwal, atau peserta selama proses ini.' },
	assigned: { action: 'activate', importState: 'returned', label: 'Ujian dialihkan',
		hint: 'Ujian tidak bisa dibuka di sini. Bawa berkas izin ke server tujuan, lalu terima hasilnya di sini setelah selesai.' },
	active: { action: 'return', importState: null, label: 'Pelaksanaan di server ini',
		hint: 'Selesaikan ujian dan tunggu semua jawaban tersimpan sebelum mengembalikan hasil.' },
	sealed: { action: 'return', importState: null, label: 'Hasil dikunci',
		hint: 'Impor hasil di server asal. Simpan salinan di sini sampai penerimaan dikonfirmasi.' },
	returned: { action: '', importState: 'returned', label: 'Hasil diterima',
		hint: 'Gelombang selesai. Mengimpor berkas yang sama tidak menambah hasil baru.' }
};

// Each server issues a different token. Do not let a stale source token
// (or one that does not yet have execution permission) be copied by mistake.
export function canShareToken(state: State | undefined, status: string): boolean {
	return !state || (state === 'active' && status !== 'selesai');
}

export function handoffStep(row: Transfer | undefined, status: string): Step | null {
	if (!row) return status === 'draft' || status === 'terjadwal' ? steps.new : null;
	const step = steps[row.state];
	if (!step || row.action !== step.action) return null;
	if (row.state !== 'active') return step;
	if (status === 'selesai') return { ...step, hint: 'Kembalikan hasil ke server asal setelah semua jawaban tersimpan.' };
	return { ...step, action: '', hint: status === 'aktif' ? step.hint :
		'Tutup dialog, lalu pilih Aktifkan di daftar gelombang. Bagikan token dari server ini kepada peserta.' };
}

/** Document delivery never grants exam authority or imports scores. */
export function handoffDocuments(ready: boolean | undefined, state: State | undefined, status: string) {
	if (ready !== true || !state) return null;
	if (state === 'assigned' || state === 'returned') return 'import' as const;
	if (state === 'sealed' || state === 'active') return status === 'selesai' ? 'export' as const : 'wait' as const;
	return null;
}

export interface ArchivedHandoffDocument {
	id: number;
	room: string;
	kind: string;
	version: number;
	attendance_version: number;
	signer: string;
	submitted_by: string;
	signed_at?: string;
}

export function readArchivedDocuments(value: unknown): ArchivedHandoffDocument[] {
	const unreadable = new Error('Daftar dokumen belum dapat dibaca. Segarkan lalu coba lagi.');
	if (!Array.isArray(value)) throw unreadable;
	const ids = new Set<number>();
	for (const row of value) {
		if (!row || !Number.isSafeInteger(row.id) || row.id <= 0 || ids.has(row.id) ||
			typeof row.room !== 'string' || (row.kind !== 'attendance' && row.kind !== 'report') ||
			!Number.isSafeInteger(row.version) || row.version <= 0 ||
			!Number.isSafeInteger(row.attendance_version) || row.attendance_version < (row.kind === 'report' ? 0 : 1) ||
			typeof row.signer !== 'string' || typeof row.submitted_by !== 'string' || (row.signed_at && typeof row.signed_at !== 'string')) throw unreadable;
		ids.add(row.id);
	}
	return value;
}

export function handoffDocumentLabel(kind: string) {
	if (kind === 'attendance' || kind === 'absensi') return 'Daftar hadir';
	if (kind === 'report' || kind === 'berita_acara') return 'Berita acara';
	return 'Dokumen ujian';
}

export function latestAttendanceVersions(docs: ArchivedHandoffDocument[]) {
	const versions = new Map<string, number>();
	for (const doc of docs) {
		if (doc.kind === 'attendance') versions.set(doc.room, Math.max(versions.get(doc.room) ?? 0, doc.version));
	}
	return versions;
}

export function staleReportAttendanceVersion(doc: ArchivedHandoffDocument, latest: ReadonlyMap<string, number>) {
	const version = latest.get(doc.room);
	return doc.kind === 'report' && version !== undefined && doc.attendance_version > 0 && doc.attendance_version < version ? version : null;
}

export function readDirectory(raw: unknown): Directory {
	const error = new Error('Status perpindahan belum dapat dipastikan. Muat ulang sebelum melanjutkan.');
	if (!raw || typeof raw !== 'object' || !('ready' in raw) || raw.ready !== true) throw error;
	const data = raw as unknown as Directory;
	if (!data.identity || typeof data.identity.name !== 'string' || !Array.isArray(data.peers) ||
		!Array.isArray(data.sessions)) throw error;
	readCard(writeCard(data.identity));
	const ids = new Set<string>();
	for (const peer of data.peers) {
		if (!peer || typeof peer.id !== 'string' || !/^[a-f0-9]{64}$/.test(peer.id) ||
			typeof peer.name !== 'string' || !peer.name.trim() || ids.has(peer.id) ||
			peer.id === data.identity.id) throw error;
		ids.add(peer.id);
	}
	const seen = new Set<number>();
	for (const row of data.sessions) {
		if (!row || typeof row.transfer_id !== 'string' || !/^[a-f0-9]{32}$/.test(row.transfer_id) ||
			!ids.has(row.peer_id) || !Number.isSafeInteger(row.session_id) || row.session_id <= 0 ||
			seen.has(row.session_id) || !Object.hasOwn(steps, row.state) || String(row.state) === 'new' ||
			typeof row.action !== 'string' || !handoffStep(row, 'selesai')) throw error;
		seen.add(row.session_id);
	}
	return data;
}
