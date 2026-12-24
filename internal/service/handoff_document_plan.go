package service

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// The plan is separately attested during the prepare/receipt/activation
// sequence. Do not include it in the legacy wave digest: previously prepared
// waves must continue to transfer scores without upgrading in place.
type WaveDocumentPlan struct {
	Version    int
	Start, End int64
	Rooms      []WaveDocumentRoom
}

type WaveDocumentRoom struct {
	Name string
	// One supervisor or two, in seat order.
	Teachers []WaveDocumentTeacher
	Students []HandoffStudent
}

type WaveDocumentTeacher struct {
	Username string
	Name     string
	Code     string `json:",omitempty"`
}

func (p *WaveDocumentPlan) digest() (string, error) {
	if p == nil {
		return "", nil
	}
	return handoffJSONDigest(p)
}

func handoffJSONDigest(v any) (string, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return handoffBytesDigest(raw), nil
}

func handoffBytesDigest(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func captureDocumentPlan(ctx context.Context, tx *sql.Tx, h Handoff, w WaveSnapshot) (*WaveDocumentPlan, error) {
	plan := &WaveDocumentPlan{Version: 1, Start: w.Start, End: w.End}
	if len(w.Rooms) > 100 {
		return nil, nil
	}
	for _, name := range w.Rooms {
		r := WaveDocumentRoom{Name: name, Students: []HandoffStudent{}}
		var recorded [2]string
		seats := [2]WaveDocumentTeacher{}
		err := tx.QueryRowContext(ctx, `SELECT lower(t1.username),t1.name,coalesce(lower(t2.username),''),coalesce(t2.name,''),
			i.teacher1_name,i.teacher2_name,i.teacher1_code,i.teacher2_code
			FROM invigilation i JOIN staffing_wave w ON w.tenant_id=i.tenant_id AND w.session_id=i.session_id AND w.room_id=i.room_id
			 AND w.exam_id=i.exam_id AND w.class_ids=i.class_ids AND w.room_ids=i.room_ids AND w.start_at=i.start_at AND w.end_at=i.end_at
			JOIN teacher_account t1 ON t1.tenant_id=i.tenant_id AND t1.id=i.teacher1_id AND t1.deleted_at IS NULL AND t1.active=1
			LEFT JOIN teacher_account t2 ON t2.tenant_id=i.tenant_id AND t2.id=i.teacher2_id AND t2.deleted_at IS NULL AND t2.active=1
			WHERE (i.teacher2_id IS NULL OR t2.id IS NOT NULL) AND i.tenant_id=? AND i.session_id=? AND w.room_name=? AND i.state='published'`, h.TenantID, h.SessionID, name).Scan(
			&seats[0].Username, &seats[0].Name, &seats[1].Username, &seats[1].Name,
			&recorded[0], &recorded[1], &seats[0].Code, &seats[1].Code)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		if recorded[0] != seats[0].Name || recorded[1] != seats[1].Name {
			return nil, nil
		}
		r.Teachers = seats[:1]
		if seats[1].Username != "" {
			r.Teachers = seats[:]
		}
		for _, student := range w.Students {
			if student.Room == name {
				r.Students = append(r.Students, student)
			}
		}
		plan.Rooms = append(plan.Rooms, r)
	}
	return plan, nil
}

func validateDocumentPlan(plan *WaveDocumentPlan, w WaveSnapshot) error {
	if plan == nil {
		return nil
	}
	if plan.Version != 1 || plan.Start != w.Start || plan.End != w.End || len(plan.Rooms) == 0 || len(plan.Rooms) > 100 || len(plan.Rooms) != len(w.Rooms) {
		return ErrHandoffConflict
	}
	for i, r := range plan.Rooms {
		if r.Name != w.Rooms[i] || len(r.Teachers) < 1 || len(r.Teachers) > 2 ||
			(len(r.Teachers) == 2 && r.Teachers[0].Username == r.Teachers[1].Username) {
			return ErrHandoffConflict
		}
		for _, teacher := range r.Teachers {
			if strings.TrimSpace(teacher.Username) == "" || strings.ToLower(teacher.Username) != teacher.Username ||
				len(teacher.Username) > 256 || strings.TrimSpace(teacher.Name) == "" || len(teacher.Name) > 512 {
				return ErrHandoffConflict
			}
		}
		current := 0
		for _, student := range w.Students {
			if student.Room != r.Name {
				continue
			}
			if current >= len(r.Students) || student != r.Students[current] {
				return ErrHandoffConflict
			}
			current++
		}
		if current != len(r.Students) {
			return ErrHandoffConflict
		}
	}
	return nil
}

func placeDocumentPlan(ctx context.Context, tx *sql.Tx, h Handoff, w WaveSnapshot, plan *WaveDocumentPlan, staging bool) error {
	if plan == nil {
		return nil
	}
	if err := validateDocumentPlan(plan, w); err != nil {
		return err
	}
	got, err := plan.digest()
	if err != nil {
		return err
	}
	if !staging {
		current, err := captureDocumentPlan(ctx, tx, h, w)
		if err != nil {
			return err
		}
		want, err := current.digest()
		if err != nil || want != got {
			return ErrHandoffConflict
		}
	}
	raw, err := json.Marshal(plan)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO exam_handoff_document_plan(handoff_id,digest,plan) VALUES(?,?,?)`, h.ID, got, string(raw)); err != nil {
		return err
	}
	for _, r := range plan.Rooms {
		var p [2]int64
		var seats [2]WaveDocumentTeacher
		copy(seats[:], r.Teachers)
		for i, t := range r.Teachers {
			err := tx.QueryRowContext(ctx, `SELECT id FROM teacher_account WHERE tenant_id=? AND username=? COLLATE NOCASE
			 AND name=? AND active=1 AND deleted_at IS NULL`, h.TenantID, t.Username, t.Name).Scan(&p[i])
			if errors.Is(err, sql.ErrNoRows) {
				return fmt.Errorf("%w: akun pengawas ruang %s belum cocok pada server tujuan", ErrHandoffConflict, r.Name)
			}
			if err != nil {
				return err
			}
		}
		var roomID, staffing int64
		if err := tx.QueryRowContext(ctx, `SELECT room_id FROM staffing_wave WHERE tenant_id=? AND session_id=? AND room_name=?`,
			h.TenantID, h.SessionID, r.Name).Scan(&roomID); err != nil {
			return err
		}
		if staging {
			staffing, err = handoffInsert(ctx, tx, `INSERT INTO invigilation(
			 tenant_id,session_id,room_id,exam_id,start_at,end_at,class_ids,room_ids,room_name,exam_name,subject,wave,
			 teacher1_id,teacher2_id,teacher1_name,teacher2_name,teacher1_code,teacher2_code,state,reason,created_by)
			 SELECT tenant_id,session_id,room_id,exam_id,start_at,end_at,class_ids,room_ids,room_name,exam_name,subject,wave,
			    ?,NULLIF(?,0),?,?,?,?,'published','Serah terima dari server pasangan',0 FROM staffing_wave
			 WHERE tenant_id=? AND session_id=? AND room_id=?`, p[0], p[1], seats[0].Name, seats[1].Name,
				seats[0].Code, seats[1].Code, h.TenantID, h.SessionID, roomID)
		} else {
			err = tx.QueryRowContext(ctx, `SELECT id FROM invigilation WHERE tenant_id=? AND session_id=? AND room_id=?
			 AND state='published' AND teacher1_id=? AND coalesce(teacher2_id,0)=?`, h.TenantID, h.SessionID, roomID, p[0], p[1]).Scan(&staffing)
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO exam_handoff_document_room(
		 handoff_id,room_key,room_id,staffing_id,teacher1_id,teacher2_id) VALUES(?,?,?,?,?,NULLIF(?,0))`,
			h.ID, r.Name, roomID, staffing, p[0], p[1]); err != nil {
			return err
		}
	}
	return nil
}

type handoffDocDB interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func loadDocumentPlan(ctx context.Context, q handoffDocDB, id string) (*WaveDocumentPlan, string, error) {
	var raw, digest string
	err := q.QueryRowContext(ctx, `SELECT plan,digest FROM exam_handoff_document_plan WHERE handoff_id=?`, id).Scan(&raw, &digest)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", err
	}
	var p WaveDocumentPlan
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		return nil, "", err
	}
	actual, err := p.digest()
	if err != nil || actual != digest {
		return nil, "", ErrHandoffConflict
	}
	return &p, digest, nil
}
