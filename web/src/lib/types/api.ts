import type { AbilityResult } from '#lib/utils/ability.js';

export interface ResultPagination {
	page: number;
	page_size: number;
	total: number;
	pending?: number;
}

export interface ApiResponse<T> {
	pagination?: ResultPagination;
	status: 'success' | 'error';
	message: string;
	data: T;
}

export type UserRole = 'superadmin' | 'admin' | 'teacher' | 'student';

export interface AuthUser {
	id: number;
	tenant_id: number;
	username?: string;
	full_name?: string;
	role: UserRole;
	ruang_id?: number;
	no_id?: string;
	nama_peserta?: string;
	kelas_id?: number;
}

export interface StaffLoginData {
	token: string;
	user: {
		id: number;
		tenant_id: number;
		username: string;
		role: 'teacher' | 'admin' | 'superadmin';
		full_name: string;
	};
}

export interface StudentLoginData {
	token: string;
	peserta_id: number;
	no_id: string;
	nama_peserta: string;
	kelas_id: number;
	ruang_id: number;
	tenant_id?: number;
	session_id?: number;
	exam_token?: string;
	user?: {
		id: number;
		tenant_id?: number;
		no_id: string;
		nama_peserta: string;
		kelas_id: number;
		ruang_id: number;
	};
}

export interface Tenant {
	id: number;
	slug: string;
	name: string;
	logo?: string;
	is_active: boolean;
	created_at?: string;
}

export interface Student {
	id: number;
	no_id: string;
	nama_peserta: string;
	kelas_id: number;
	ruang_id: number;
	jenis_kelamin?: 'L' | 'P';
	created_at: string;
}

export interface ClassRoom {
	id: number;
	nama_kelas: string;
	tingkat?: string | null;
	created_at?: string;
}

export interface ExamRoom {
	id: number;
	nama_ruang: string;
	created_at?: string;
}

export interface Subject {
	id: number;
	nama_mapel: string;
	kode_mapel: string;
	durasi_menit?: number;
	unlinked_class_count?: number;
	created_at?: string;
}

export type AnswerKeyStatus = 'full' | 'partial' | 'none';
export type ClientKeyExposure = 'embedded_in_package' | 'server_only' | 'unknown';
export type KeyExposurePolicy = 'unspecified' | 'allow_legacy_embedded' | 'forbid_client_key';

export interface PackageGradingSummary {
	total_questions: number;
	server_gradable_count: number;
	client_fallback_count: number;
	essay_count: number;
	non_gradable_types?: string[];
	/** Below the total when each student gets a random part. */
	questions_per_student?: number;
	/** Time limit typed in iSpring. */
	minutes?: number;
	/** Practice that is given question by question. */
	steps?: boolean;
	/** A test that tells how far a student can go instead of a score. */
	ability?: { staged: boolean; levels: string[] };
	/** Questions without points. */
	opinions?: number;
}

export interface SoalPackage {
	id: number;
	tenant_id: number;
	nama: string;
	package_uuid: string;
	entry_path: string;
	ispring_version?: string | null;
	total_size: number;
	checksum?: string | null;
	answer_key_status?: AnswerKeyStatus;
	client_key_exposure?: ClientKeyExposure;
	grading_summary?: PackageGradingSummary | null;
	check_errors?: number | null;
	check_warnings?: number | null;
	created_at: string;
}

/** What students see: the screen of this application or the student page of Aether Quiz Crafter. */
export type ExamScreen = 'cbt' | 'crafter';

/** Questions made with Aether Quiz Crafter; only those can use its student page. */
export const isCrafter = (pkg?: { entry_path?: string } | null): boolean => pkg?.entry_path === 'quiz.json';

export type ExamKind = 'semester' | 'ulangan' | 'tryout';

export const EXAM_KIND_LABEL: Readonly<Record<ExamKind, string>> = {
	semester: 'Ujian semester',
	ulangan: 'Ulangan harian',
	tryout: 'Tryout'
};

/** Results also come from practice, which is not among the scores unless someone chose so, and
 * from tests of ability, which never are. */
export type ResultKind = ExamKind | 'latihan' | 'kemampuan';
export const RESULT_KIND_LABEL: Readonly<Record<ResultKind, string>> = { ...EXAM_KIND_LABEL, latihan: 'Latihan', kemampuan: 'Tes kemampuan' };

export interface Exam {
	id: number;
	tenant_id: number;
	mapel_id: number;
	soal_package_id?: number | null;
	eligible_class_ids?: number[];
	question_count?: number;
	blueprint_count?: number;
	nama: string;
	jenis?: ExamKind;
	tingkat: string;
	durasi_menit: number;
	kkm: number;
	shuffle_questions: boolean;
	shuffle_answers: boolean;
	layar?: ExamScreen;
	layar_animasi?: boolean;
	/** A student already opened the exam, so the screen stays. */
	layar_tetap?: boolean;
	/** The results of practice are among the scores. */
	masuk_nilai?: boolean;
	created_at?: string;
}

export type SessionStatus = 'draft' | 'terjadwal' | 'aktif' | 'selesai' | 'dibatalkan';

export const SESSION_STATUS_LABEL: Readonly<Record<SessionStatus, string>> = {
	draft: 'Draf',
	terjadwal: 'Terjadwal',
	aktif: 'Aktif',
	selesai: 'Selesai',
	dibatalkan: 'Dibatalkan'
};

export interface ExamSession {
	id: number;
	tenant_id: number;
	exam_id: number;
	nama: string;
	waktu_mulai: string;
	waktu_selesai: string;
	token: string;
	status: SessionStatus;
	key_exposure_policy?: KeyExposurePolicy;
	policy_unspecified?: boolean;
	answer_key_status?: AnswerKeyStatus;
	client_key_exposure?: ClientKeyExposure;
	grading_summary?: PackageGradingSummary | null;
	package_warnings?: string[];
	package_check_errors?: number;
	effective_status?: string;
	enterable?: boolean;
	exam_nama?: string;
	jenis?: ExamKind;
	/** Practice whose results are not scores. */
	latihan?: boolean;
	/** A test of ability, whose results are levels. */
	kemampuan?: boolean;
	mapel_nama?: string;
	durasi_menit?: number;
	has_package?: boolean;
	/** Questions one student gets, counted as the exam counts them. */
	question_count?: number;
	/** Practice that comes question by question, so it needs the server. */
	practice?: boolean;
	submitted?: boolean;
	kelas_ids?: number[];
	ruang_ids?: number[];
	kelas_names?: string[];
	ruang_names?: string[];
	blocking_reason?: string;
	/** Set for a makeup exam: the first session of the same sitting. */
	susulan_id?: number;
	/** The teacher who holds this quiz without an admin. */
	guru_nama?: string;
	/** The tryout this exam is a part of. */
	tryout_id?: number;
	tryout_nama?: string;
	/** The parts of the tryout follow each other, and the next one opens by itself. */
	berurutan?: boolean;
	/** Seconds until such a part opens, by the clock of the server. */
	mulai_dalam?: number;
	/** An elective: only the named students take it. */
	pilihan?: boolean;
	/** Named students of a makeup exam or an elective. */
	peserta_ids?: number[];
	created_at?: string;
}

export interface RoomSessionSummary {
	id: number;
	exam_id: number;
	nama: string;
	exam_nama: string;
	waktu_mulai: string;
	waktu_selesai: string;
	token: string;
	status: SessionStatus;
	has_package: boolean;
	/** Students in this room sit different subjects. */
	susulan?: boolean;
}

export interface SupervisorRoomStatusData {
	room_name: string;
	/** Only for a whole exam: whether the schedule names rooms. */
	has_rooms?: boolean;
	/** The part of a sequential tryout that runs now, once the one asked for is over. */
	running_part?: { id: number; name: string } | null;
	has_linked_session: boolean;
	active_sessions: RoomSessionSummary[];
	selected_session_id: number;
	students: LiveStudentStatus[];
}

export interface ExamResultRow {
	id: number;
	peserta_id: number;
	no_id: string;
	nama_peserta: string;
	kelas_id: number;
	nama_kelas: string;
	ruang_id: number;
	nama_ruang: string;
	exam_session_id?: number | null;
	session_nama: string;
	exam_nama: string;
	jenis?: ResultKind | '';
	/** In the place of every score. */
	ability?: AbilityResult;
	nama_mapel: string;
	skor: number;
	skor_maks: number;
	/** Final score out of 100; absent while an essay waits for correction. */
	nilai?: number | null;
	/** Score without the essays, only while one waits for correction. */
	nilai_sementara?: number | null;
	kkm?: number;
	tuntas?: boolean | null;
	awaiting_correction?: boolean;
	status: string;
	score_source?: ScoreSource | null;
	has_essays: boolean;
	pending_essay_count?: number;
	waktu_selesai?: string | null;
}

export type StudentLiveState = 'not_logged_in' | 'in_progress' | 'locked' | 'submitted' | 'closed_no_submission';
export type ScoreSource = 'server' | 'mixed' | 'client' | 'unmatched';

export interface LiveStudentStatus {
	id: number;
	no_id: string;
	nama_peserta: string;
	kelas_id: number;
	nama_kelas: string;
	/** Only when a whole exam is shown instead of one room. */
	nama_ruang?: string;
	ruang_id?: number;
	placement?: 'no_room' | 'other_room';
	is_logged_in: boolean;
	login_time?: string | null;
	session_id?: number | null;
	mapel_id?: number | null;
	nama_mapel?: string | null;
	/** In the place of every score. */
	ability?: AbilityResult;
	skor?: number | null;
	skor_maks?: number | null;
	nilai?: number | null;
	/** Score without the essays, only while one waits for correction. */
	nilai_sementara?: number | null;
	pending_essay_count?: number;
	awaiting_correction?: boolean;
	hasil_status?: string | null;
	score_source?: ScoreSource | null;
	waktu_selesai?: string | null;
	tab_switches: number;
	answered_count: number;
	total_questions: number;
	/** When the server last received the answers of the running attempt. */
	answers_saved_at?: string | null;
	/** The server handed in the saved answers after the time was over. */
	auto_collected?: boolean;
	locked: boolean;
	status: StudentLiveState;
}

export interface SubmissionFailure {
	id: number;
	tenant_id: number;
	no_id: string;
	validasi: string;
	attempt_token: string;
	error_message: string;
	submitted_at: string;
	created_at: string;
}

export interface SubmissionReviewItem {
	receipt_id: string;
	peserta_id: number;
	no_id: string;
	nama?: string | null;
	session_id?: number | null;
	status: 'pending_review' | 'failed' | 'approved' | 'rejected' | 'accepted' | 'grading' | 'graded';
	quarantine_reason: string;
	last_error?: string;
	payload_sha256: string;
	submitted_at: string;
	reviewed_by_role?: string;
	review_reason?: string;
	reviewed_at?: string | null;
	retention_until?: string | null;
}

export interface ExamSettings {
	exam_title: string;
	proctor_name: string;
	footer_text: string;
	is_exam_active: boolean;
}

export interface ActiveExamInfo {
	exam_title: string;
	proctor_name: string;
	footer_text: string;
	is_exam_active: boolean;
	timezone?: string;
	/** Leaving the exam this many times locks it. */
	infraction_limit?: number;
}

export interface StartSessionData {
	attempt_id?: string;
	attempt_token: string;
	lease_epoch?: number;
	resumed?: boolean;
	claimed_transfer?: boolean;
	session_id: number;
}

export interface ForceSubmitResponseData {
	mode: 'trigger' | 'close' | 'saved';
	attempt_id?: string;
	has_server_submission?: boolean;
	receipt_id?: string;
	submission_status?: string;
	closed_status?: string;
}

export interface RemainingTimeData {
	remaining_seconds: number;
	is_active: boolean;
	locked: boolean;
	force_submit: boolean;
	infraction_count?: number;
	infraction_limit?: number;
}

export interface InfractionData {
	infraction_count: number;
	infraction_limit?: number;
	locked: boolean;
}

export type EssayGradingState = 'pending' | 'blank' | 'graded' | 'legacy';

export interface EssayGradeEvent {
	version: number;
	points: number;
	reason: string;
	actor_name: string;
	actor_role: string;
	actor_instance?: string;
	at: string;
}

export interface EssayAnswer {
	detail_id: number;
	hasil_tes_id: number;
	question_id: string;
	question_text: string;
	awarded_points: number;
	max_points: number;
	user_answer: string;
	correct_answer: string;
	grading_state?: EssayGradingState;
	grade_version?: number;
	can_grade?: boolean;
	automatic_points?: number;
	/** How the maker of the question wants it graded. */
	rubric?: string;
	last_grade?: EssayGradeEvent;
	peserta_id: number;
	no_id: string;
	nama_peserta: string;
	nama_kelas: string;
	nama_mapel: string;
	exam_nama?: string;
	session_nama?: string;
}

export interface GradeEssayResponse {
	hasil_tes_id: number;
	new_total_skor: number;
	nilai?: number | null;
	pending_essay_count?: number;
	grade_version?: number;
	grading_state?: EssayGradingState;
	status: 'correct' | 'partial' | 'incorrect';
}

export interface CSVImportRowError {
	row: number;
	no_id?: string;
	reason: string;
}

export interface CSVImportResult {
	imported: number;
	failed_count?: number;
	errors?: CSVImportRowError[];
}
