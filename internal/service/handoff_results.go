package service

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/saroel01/aether-cbt/internal/handoff"
	"github.com/saroel01/aether-cbt/internal/ispring"
	"github.com/saroel01/aether-cbt/internal/submission"
)

// WaveResults is only for a paired, encrypted return. It has one entry per
// frozen roster row, including students without a recorded attempt. No local
// account IDs, device identifiers, login credentials or authentication tokens.
type WaveResults struct {
	// Missing is the historical wire format. Keep its JSON unchanged so
	// previously sealed handoffs remain idempotent across upgrades.
	Version                             int `json:"version,omitempty"`
	TransferID, SnapshotDigest, KeyHash string
	Entries                             []WaveResult
}

type WaveResult struct {
	Number          string
	State           string
	Submission      *WaveSubmission
	DeviceTransfers []WaveDeviceTransfer `json:"device_transfers,omitempty"`
}

// The exact XML preserves structured answers. The detail digest commits to all
// ordered stored rows; a different projection on either host aborts transfer.
type WaveSubmission struct {
	ReceiptID, PayloadSHA256, DetailXML, DetailsDigest, ScoreSource string
	SubmittedAt, GradedAt                                           time.Time
	Score, MaxScore                                                 float64
	Essays                                                          []WaveEssay       `json:"essays,omitempty"`
	Corrections                                                     []EssayGradeEvent `json:"corrections,omitempty"`
	FinalScore                                                      *float64          `json:"final_score,omitempty"`
}

// WaveEssay records the original correction state; a blank is not an
// awarded zero, and pending uses the untouched automatic/manual baseline.
type WaveEssay struct {
	QuestionID string `json:"question_id"`
	State      string `json:"state"`
}

const (
	waveResultsEssayVersion          = 2
	waveResultsDeviceTransferVersion = 3
)

const maxWaveEssayRevisions = 10000

func waveResultAuthor(ctx context.Context, tx *sql.Tx, tenantID int64) (string, error) {
	var secret []byte
	if err := tx.QueryRowContext(ctx, "SELECT secret FROM exam_handoff_identity WHERE tenant_id=?", tenantID).Scan(&secret); err != nil {
		return "", err
	}
	key, err := handoff.PublicKey(secret)
	if err != nil {
		return "", err
	}
	return handoff.Fingerprint(key)
}

func essayType(label string) bool {
	return strings.EqualFold(label, "essay") || strings.EqualFold(label, "essayQuestion")
}

func waveResultsVersion(key *ispring.AnswerKey) int {
	for _, q := range key.Questions {
		if essayType(q.Type) {
			return waveResultsEssayVersion
		}
	}
	return 0
}

var receiptPattern = regexp.MustCompile(`^rcpt_[0-9a-f]{32}$`)

func (r *WaveResults) Digest() (string, error) {
	if r == nil {
		return "", ErrHandoffConflict
	}
	raw, err := json.Marshal(r)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

var unsupportedEvidence = fmt.Errorf("%w: masih ada kiriman, riwayat, atau dokumen yang belum dapat dipindahkan", ErrHandoffConflict)

// The caller verifies the authenticated media + snapshot digest in the same
// transaction and drains any filesystem workers before invoking these helpers.
func resultContext(ctx context.Context, tx *sql.Tx, h Handoff, ids SnapshotLocalIDs) (WaveSnapshot, *ispring.AnswerKey, error) {
	wave, local, err := ReadWaveSnapshot(ctx, tx, h.TenantID, h.SessionID)
	if err != nil {
		return wave, nil, err
	}
	// Compare every ID map and the package locator, not only the student map.
	if !h.valid() || !reflect.DeepEqual(ids, local) || len(ids.Students) != len(wave.Students) {
		return wave, nil, ErrHandoffConflict
	}
	var raw string
	var blocked string
	// Legacy jobs lack a reliable wave foreign key. Limit their guard to
	// students in this roster rather than blocking unrelated school activity.
	err = tx.QueryRowContext(ctx, `WITH roster AS (
        SELECT p.no_id FROM peserta p
        JOIN exam_session_kelas k ON k.kelas_id=p.kelas_id AND k.session_id=?2
        JOIN exam_session_ruang r ON r.ruang_id=p.ruang_id AND r.session_id=?2
        WHERE p.tenant_id=?1 AND p.deleted_at IS NULL
    )
    SELECT answer_key,CASE
    WHEN EXISTS (SELECT 1 FROM cek_login WHERE tenant_id=?1 AND session_id=?2)
        THEN 'masih ada peserta yang sedang ujian'
    WHEN EXISTS (SELECT 1 FROM signed_exam_documents WHERE tenant_id=?1 AND session_id=?2)
        AND NOT EXISTS (SELECT 1 FROM exam_handoff_document_plan p
            JOIN exam_handoff x ON x.id=p.handoff_id
            WHERE p.handoff_id=?4 AND x.tenant_id=?1 AND x.session_id=?2)
        THEN 'dokumen bertanda tangan belum dapat dipindahkan bersama hasil'
    WHEN EXISTS (SELECT 1 FROM submission_review_audit WHERE tenant_id=?1 AND session_id=?2
        AND (entity_type<>'cek_login' OR action<>'device_transfer' OR peserta_id NOT IN (SELECT p.id FROM peserta p WHERE p.tenant_id=?1 AND p.no_id IN roster)))
        THEN 'gelombang dengan riwayat peninjauan belum didukung'
    WHEN EXISTS (SELECT 1 FROM submission_queue WHERE tenant_id=?1 AND status<>'completed' AND no_id IN roster)
      OR EXISTS (SELECT 1 FROM failed_submissions WHERE tenant_id=?1 AND no_id IN roster)
      OR EXISTS (SELECT 1 FROM submission_failure WHERE tenant_id=?1 AND validasi=(?1 || '_' || no_id || '_' || ?2))
        THEN 'periksa kiriman peserta yang tertunda atau gagal'
    ELSE '' END FROM soal_package WHERE tenant_id=?1 AND id=?3`, h.TenantID, h.SessionID, ids.Package, h.ID).Scan(&raw, &blocked)
	if err != nil {
		return wave, nil, err
	}
	if blocked != "" {
		return wave, nil, fmt.Errorf("%w: %s", ErrHandoffConflict, blocked)
	}
	var key ispring.AnswerKey
	if err = json.Unmarshal([]byte(raw), &key); err != nil || key.Status != wave.PackageAssurance || submission.PayloadHash(raw) != wave.KeyHash {
		return wave, nil, ErrHandoffConflict
	}
	return wave, &key, nil
}

// Verification never corrects a score. If the package, grading rules or any
// answer no longer reproduce the original evidence, reject the entire wave.
func (s *WaveSubmission) verify(key *ispring.AnswerKey) ([]submission.DetailRow, []WaveEssay, string, error) {
	if s == nil || !receiptPattern.MatchString(s.ReceiptID) || len(s.DetailXML) > 2<<20 ||
		!utf8.ValidString(s.DetailXML) || submission.PayloadHash(s.DetailXML) != s.PayloadSHA256 ||
		s.SubmittedAt.IsZero() || s.GradedAt.IsZero() {
		return nil, nil, "", ErrHandoffConflict
	}
	report, err := ispring.ParseDetailedResults(s.DetailXML)
	if err != nil || len(report.Questions) == 0 || (!report.Native && len(report.Questions) > len(key.Questions)) {
		return nil, nil, "", ErrHandoffConflict
	}
	grade := ispring.Grade(key, report)
	if grade.Source != s.ScoreSource || (grade.Source != ispring.ScoreSourceServer && grade.Source != ispring.ScoreSourceMixed) ||
		grade.Score != s.Score || grade.MaxScore != s.MaxScore || s.MaxScore <= 0 ||
		len(grade.Questions) != len(report.Questions) {
		return nil, nil, "", ErrHandoffConflict
	}
	items := make([]submission.DetailRow, len(grade.Questions))
	var essays []WaveEssay
	essayKeys := make(map[string]ispring.KeyQuestion)
	for _, q := range key.Questions {
		if essayType(q.Type) {
			if _, exists := essayKeys[q.ID]; q.ID == "" || exists {
				return nil, nil, "", ErrHandoffConflict
			}
			essayKeys[q.ID] = q
		}
	}
	for i, q := range grade.Questions {
		k, isEssay := essayKeys[q.ID]
		if !isEssay && essayType(q.Type) && report.Native && q.MaxPoints == 0 {
			// Kept for the teacher to read; it was never part of the score.
		} else if isEssay != essayType(q.Type) {
			return nil, nil, "", ErrHandoffConflict
		}
		if isEssay {
			if k.Gradable || k.Points <= 0 || k.Points != q.MaxPoints {
				return nil, nil, "", fmt.Errorf("%w: batas nilai esai tidak sesuai paket", ErrHandoffConflict)
			}
			status := strings.ToLower(strings.TrimSpace(q.Status))
			// Match the grading queue states without guessing from points.
			// An essay already marked by iSpring as correct is ambiguous.
			isBlankStatus := slices.Contains([]string{"unanswered", "notanswered", "notattempted", "skipped"}, status)
			switch {
			case q.AnswerState == ispring.AnswerStateAnswered && strings.TrimSpace(q.UserAnswer) != "" &&
				(status == "answered" || status == "pending" || status == "ungraded") && q.AwardedPoints == 0:
				essays = append(essays, WaveEssay{q.ID, "pending"})
			case q.AnswerState == ispring.AnswerStateEmpty && strings.TrimSpace(q.UserAnswer) == "" &&
				isBlankStatus && q.AwardedPoints == 0:
				essays = append(essays, WaveEssay{q.ID, "blank"})
			default:
				return nil, nil, "", fmt.Errorf("%w: status jawaban esai tidak dapat dipastikan", ErrHandoffConflict)
			}
		}
		items[i], err = submission.CanonicalDetail(q)
		if err != nil {
			return nil, nil, "", err
		}
	}
	raw, err := json.Marshal(items)
	if err != nil {
		return nil, nil, "", err
	}
	digest := sha256.Sum256(raw)
	return items, essays, hex.EncodeToString(digest[:]), nil
}

func matchDetails(ctx context.Context, tx *sql.Tx, id int64, items []submission.DetailRow, originals map[string]EssayGradeBaseline) error {
	rows, err := tx.QueryContext(ctx, `SELECT question_id,question_text,question_type,status,awarded_points,max_points,user_answer,correct_answer,answer_state,response_json,attempts_used FROM hasil_tes_detail WHERE hasil_tes_id=? ORDER BY id`, id)
	if err != nil {
		return err
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var row submission.DetailRow
		var attempts sql.NullInt64
		if err = rows.Scan(&row.ID, &row.Text, &row.Type, &row.Status, &row.Points, &row.Max, &row.Answer, &row.Correct, &row.State, &row.Response, &attempts); err != nil {
			return err
		}
		if orig, ok := originals[row.ID]; ok {
			if !essayType(row.Type) || orig.MaxPoints != row.Max {
				return ErrHandoffConflict
			}
			row.Points, row.Status = orig.Points, orig.Status
		}
		if n >= len(items) || attempts.Valid || row != items[n] {
			return ErrHandoffConflict
		}
		n++
	}
	if err = rows.Err(); err != nil {
		return err
	}
	if n != len(items) {
		return ErrHandoffConflict
	}
	return nil
}

// ReadWaveResults takes only completed durable submissions. A timeout or
// unresolved attempt must not silently become an absence or a zero.
func ReadWaveResults(ctx context.Context, tx *sql.Tx, h Handoff, ids SnapshotLocalIDs) (*WaveResults, error) {
	wave, key, err := resultContext(ctx, tx, h, ids)
	if err != nil {
		return nil, err
	}
	var n, intakes, transfers, transferredHistories int
	var closed, unresolved bool
	err = tx.QueryRowContext(ctx, `SELECT status='selesai',
    (SELECT count(*) FROM hasil_tes WHERE tenant_id=?1 AND exam_session_id=?2),
    (SELECT count(*) FROM submission_intake WHERE tenant_id=?1 AND session_id=?2),
    (SELECT count(*) FROM submission_review_audit WHERE tenant_id=?1 AND session_id=?2 AND action='device_transfer'),
    (SELECT count(*) FROM cek_login_history WHERE tenant_id=?1 AND session_id=?2 AND attempt_status='transferred'),
    EXISTS(SELECT 1 FROM cek_login_history a WHERE a.tenant_id=?1 AND a.session_id=?2 AND
    a.attempt_status<>'transferred' AND (a.attempt_status<>'submitted' OR NOT EXISTS(SELECT 1 FROM submission_intake i
    WHERE i.tenant_id=a.tenant_id AND i.session_id=a.session_id AND i.peserta_id=a.peserta_id AND i.attempt_token=a.attempt_token AND i.status='graded')))
    FROM exam_session WHERE tenant_id=?1 AND id=?2`, h.TenantID, h.SessionID).Scan(&closed, &n, &intakes, &transfers, &transferredHistories, &unresolved)
	if err != nil {
		return nil, err
	}
	if !closed || unresolved || n != intakes || transfers != transferredHistories || n > len(wave.Students) {
		return nil, unsupportedEvidence
	}
	r := &WaveResults{Version: waveResultsVersion(key), TransferID: h.ID, SnapshotDigest: h.SnapshotDigest, KeyHash: wave.KeyHash}
	// Account for JSON escaping of XML one row at a time, leaving room for wave headers.
	remaining := handoff.MaxPlaintext - (1 << 20)
	essay := r.Version == waveResultsEssayVersion
	for _, p := range wave.Students {
		row := WaveResult{Number: p.Number, State: "no_attempt"}
		student := ids.Students[p.Number]
		if transfers > 0 {
			events, err := readWaveDeviceTransfers(ctx, tx, h, student)
			if err != nil {
				return nil, err
			}
			row.DeviceTransfers = events
			transfers -= len(events)
			if len(events) > 0 {
				r.Version = waveResultsDeviceTransferVersion
			}
		}
		var s WaveSubmission
		var resultID int64
		err = tx.QueryRowContext(ctx, `SELECT h.id,h.receipt_id,h.payload_sha256,h.detail_xml,h.skor,h.skor_maks,h.score_source,i.submitted_at,i.graded_at
        FROM hasil_tes h JOIN submission_intake i ON i.receipt_id=h.receipt_id AND i.tenant_id=h.tenant_id AND i.session_id=h.exam_session_id
        AND i.peserta_id=h.peserta_id AND i.payload_sha256=h.payload_sha256 AND i.detail_xml=h.detail_xml
        AND i.validasi=h.validasi AND i.mapel_id=h.mapel_id AND i.submitted_at=h.waktu_selesai
        WHERE h.tenant_id=? AND h.exam_session_id=? AND h.peserta_id=? AND h.status='submitted' AND h.score_source IN ('server','mixed')
        AND h.mapel_id=? AND h.analysis_package_id=? AND h.analysis_class_id=? AND (h.analysis_room_id IS NULL OR h.analysis_room_id=?) AND h.analysis_key_hash=?
        AND h.validasi=(h.tenant_id || '_' || i.no_id || '_' || h.exam_session_id)
        AND i.no_id=? AND i.status='graded' AND i.reviewed_by IS NULL AND i.quarantine_reason=''
        AND h.kkm IS NULL AND h.durasi_kerja IS NULL AND h.waktu_mulai IS NULL
        AND length(CAST(h.detail_xml AS BLOB))<=2097152 AND (i.attempt_token='' OR instr(h.detail_xml,i.attempt_token)=0)`,
			h.TenantID, h.SessionID, student, ids.Subject, ids.Package, ids.Classes[p.Class], ids.Rooms[p.Room], wave.KeyHash, p.Number).Scan(&resultID, &s.ReceiptID, &s.PayloadSHA256, &s.DetailXML, &s.Score, &s.MaxScore, &s.ScoreSource, &s.SubmittedAt, &s.GradedAt)
		if err == nil {
			var grades EssayGradeEvidence
			if essay {
				grades, err = ReadEssayGradeEvidence(ctx, tx, h.TenantID, resultID)
				if err != nil {
					return nil, err
				}
			}
			if grades.AutomaticScore != nil {
				final := s.Score
				s.FinalScore, s.Score, s.Corrections = &final, *grades.AutomaticScore, grades.Corrections
				if !(final >= 0 && final <= s.MaxScore) || len(grades.Corrections) == 0 || len(grades.Corrections) > maxWaveEssayRevisions {
					return nil, ErrHandoffConflict
				}
				instance, err := waveResultAuthor(ctx, tx, h.TenantID)
				if err != nil {
					return nil, err
				}
				for _, ev := range s.Corrections {
					if ev.ActorInstance != instance {
						return nil, ErrHandoffConflict
					}
				}
			}
			details, essays, digest, err := s.verify(key)
			if err != nil {
				return nil, err
			}
			if err = matchDetails(ctx, tx, resultID, details, grades.Baselines); err != nil {
				return nil, err
			}
			s.DetailsDigest, s.Essays = digest, essays
			row.State, row.Submission = "submitted", &s
			n--
		} else if !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		} else if len(row.DeviceTransfers) > 0 {
			return nil, unsupportedEvidence
		}
		encoded, err := json.Marshal(row)
		if err != nil {
			return nil, err
		}
		remaining -= len(encoded) + 1
		if remaining < 0 {
			return nil, fmt.Errorf("%w: ukuran hasil melebihi kapasitas satu berkas", ErrHandoffConflict)
		}
		r.Entries = append(r.Entries, row)
	}
	if n != 0 || transfers != 0 {
		return nil, unsupportedEvidence
	}
	return r, nil
}

// AcceptWaveResults must run within HandoffLifecycle.AcceptReturn. Any error
// rolls back the state transition and all rows, even on the last participant.
func AcceptWaveResults(ctx context.Context, tx *sql.Tx, h Handoff, ids SnapshotLocalIDs, r *WaveResults) error {
	if r == nil || r.TransferID != h.ID || r.SnapshotDigest != h.SnapshotDigest {
		return ErrHandoffConflict
	}
	wave, key, err := resultContext(ctx, tx, h, ids)
	if err != nil {
		return err
	}
	baseVersion := waveResultsVersion(key)
	wantVersion := baseVersion
	for _, entry := range r.Entries {
		if len(entry.DeviceTransfers) > 0 {
			wantVersion = waveResultsDeviceTransferVersion
			break
		}
	}
	if r.KeyHash != wave.KeyHash || r.Version != wantVersion || len(r.Entries) != len(wave.Students) {
		return ErrHandoffConflict
	}
	var occupied bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM hasil_tes WHERE tenant_id=?1 AND exam_session_id=?2)
        OR EXISTS(SELECT 1 FROM submission_intake WHERE tenant_id=?1 AND session_id=?2)
        OR EXISTS(SELECT 1 FROM cek_login_history WHERE tenant_id=?1 AND session_id=?2)
        OR EXISTS(SELECT 1 FROM submission_review_audit WHERE tenant_id=?1 AND session_id=?2)`, h.TenantID, h.SessionID).Scan(&occupied)
	if err != nil {
		return err
	}
	if occupied {
		return ErrHandoffConflict
	}
	for i, p := range wave.Students {
		entry := r.Entries[i]
		if p.Number != entry.Number || !validateWaveDeviceTransfers(entry.DeviceTransfers) {
			return ErrHandoffConflict
		}
		if entry.State == "no_attempt" && entry.Submission == nil && len(entry.DeviceTransfers) == 0 {
			_, err = tx.ExecContext(ctx, `INSERT INTO submission_review_audit(tenant_id,entity_type,entity_id,peserta_id,session_id,actor_role,action,metadata_json)
                VALUES(?,'handoff_roster',?,?,?,'system','handoff_no_attempt',json_object('peer_id',?))`, h.TenantID, h.ID, ids.Students[p.Number], h.SessionID, h.PeerID)
			if err != nil {
				return err
			}
			continue
		}
		if entry.State != "submitted" || entry.Submission == nil {
			return ErrHandoffConflict
		}
		s := entry.Submission
		if len(s.Corrections) > maxWaveEssayRevisions || (len(s.Corrections) > 0) != (s.FinalScore != nil) ||
			(len(s.Corrections) > 0 && (baseVersion != waveResultsEssayVersion || !(*s.FinalScore >= 0 && *s.FinalScore <= s.MaxScore))) {
			return ErrHandoffConflict
		}
		details, essays, digest, err := s.verify(key)
		if err != nil || digest != s.DetailsDigest || !slices.Equal(essays, s.Essays) {
			return ErrHandoffConflict
		}
		student := ids.Students[p.Number]
		validasi := fmt.Sprintf("%d_%s_%d", h.TenantID, p.Number, h.SessionID)
		var conflict bool
		err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM submission_intake WHERE receipt_id=?1 OR (tenant_id=?2 AND validasi=?3))
        OR EXISTS(SELECT 1 FROM hasil_tes WHERE receipt_id=?1 OR (tenant_id=?2 AND validasi=?3))`, s.ReceiptID, h.TenantID, validasi).Scan(&conflict)
		if err != nil {
			return err
		}
		if conflict {
			return ErrHandoffConflict
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO submission_intake(receipt_id,tenant_id,peserta_id,no_id,session_id,mapel_id,attempt_token,validasi,payload_sha256,detail_xml,status,submitted_at,graded_at)
            VALUES(?,?,?,?,?,?,'',?,?,?,'graded',?,?)`, s.ReceiptID, h.TenantID, student, p.Number, h.SessionID, ids.Subject, validasi, s.PayloadSHA256, s.DetailXML, s.SubmittedAt, s.GradedAt)
		if err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO hasil_tes(tenant_id,peserta_id,mapel_id,exam_session_id,skor,skor_maks,score_source,detail_xml,status,validasi,waktu_selesai,receipt_id,payload_sha256,analysis_package_id,analysis_class_id,analysis_room_id,analysis_key_hash)
          VALUES(?,?,?,?,?,?,?,?,'submitted',?,?,?,?,?,?,?,?)`, h.TenantID, student, ids.Subject, h.SessionID, s.Score, s.MaxScore, s.ScoreSource, s.DetailXML, validasi, s.SubmittedAt, s.ReceiptID, s.PayloadSHA256, ids.Package, ids.Classes[p.Class], ids.Rooms[p.Room], r.KeyHash)
		if err != nil {
			return err
		}
		id, err := res.LastInsertId()
		if err != nil {
			return err
		}
		for _, item := range details {
			if err = item.Insert(ctx, tx, id); err != nil {
				return err
			}
		}
		if len(s.Corrections) > 0 {
			if err := ApplyImportedEssayGrades(ctx, tx, h.TenantID, id, s.Corrections, h.PeerID); err != nil {
				return fmt.Errorf("%w: riwayat penilaian esai tidak cocok", ErrHandoffConflict)
			}
			var final float64
			if err := tx.QueryRowContext(ctx, "SELECT skor FROM hasil_tes WHERE id=? AND tenant_id=?", id, h.TenantID).Scan(&final); err != nil {
				return err
			}
			if final != *s.FinalScore {
				return ErrHandoffConflict
			}
		}
		// The other server does not know corrections made here in the meantime.
		if err := submission.CorrectNewResult(ctx, tx, id); err != nil {
			return err
		}
		if err := insertWaveDeviceTransfers(ctx, tx, h, student, s.ReceiptID, entry.DeviceTransfers); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO submission_review_audit(tenant_id,entity_type,entity_id,peserta_id,session_id,actor_role,action,metadata_json)
          VALUES(?,'handoff_result',?,?,?,'system','handoff_import',json_object('transfer_id',?,'peer_id',?,'payload_sha256',?))`, h.TenantID, s.ReceiptID, student, h.SessionID, h.ID, h.PeerID, s.PayloadSHA256)
		if err != nil {
			return err
		}
	}
	return nil
}
