export interface PaperFormPreview {
	room: string;
	school: string;
	address: string;
	title: string;
	exam: string;
	subject: string;
	wave: string;
	schedule: string;
	registered: number;
	supervisors: string[];
	students?: PaperStudent[];
	present?: number;
	absences?: PaperStudent[];
}

export interface PaperStudent {
	id: number;
	number: string;
	name: string;
	class_name: string;
}

export function paperFormPath(kind: 'attendance' | 'report', room: number, session: number) {
	return `/exam-documents/${kind}-form?room_id=${room}&session_id=${session}`;
}

export function readPaperFormSelection(params: URLSearchParams) {
	const value = (key: string) => {
		const raw = params.get(key);
		if (raw === null) return 0;
		const id = Number(raw);
		if (!/^\d+$/.test(raw) || !Number.isSafeInteger(id) || id <= 0) {
			throw new Error('Pilihan ruang atau gelombang tidak valid.');
		}
		return id;
	};
	const room = value('room_id');
	const session = value('session_id');
	if (session && !room) throw new Error('Pilih ruang untuk gelombang ini.');
	return { room, session };
}
