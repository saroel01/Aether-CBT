package handlers

import (
	"database/sql"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"golang.org/x/image/font/sfnt"
)

// Handwriting styles for a typed signature. The browser shows the same files
// (web/static/fonts/tanda-tangan-N.ttf), so the preview equals the print.
//
//go:embed signfonts/*.ttf
var signatureFonts embed.FS

const signatureStyles = 3

type typedSignature struct {
	Text  string `json:"text"`
	Style int    `json:"style"`
}

// signatureMark is one invigilator's signature: pen strokes or a typed name.
type signatureMark struct {
	Strokes [][][]int       `json:"strokes,omitempty"`
	Typed   *typedSignature `json:"typed,omitempty"`
}

func (m signatureMark) method() string {
	if m.Typed != nil {
		return "typed"
	}
	return "drawn"
}

func signatureFont(style int) ([]byte, error) {
	return signatureFonts.ReadFile(fmt.Sprintf("signfonts/%d.ttf", style))
}

func (t typedSignature) valid() bool {
	n := utf8.RuneCountInString(t.Text)
	if t.Style < 1 || t.Style > signatureStyles || n < 2 || n > 40 || t.Text != strings.TrimSpace(t.Text) || !validDocumentText(t.Text, 40, false) {
		return false
	}
	raw, err := signatureFont(t.Style)
	if err != nil {
		return false
	}
	font, err := sfnt.Parse(raw)
	if err != nil {
		return false
	}
	var buf sfnt.Buffer
	letters := 0
	for _, r := range t.Text {
		if i, err := font.GlyphIndex(&buf, r); err != nil || i == 0 {
			return false
		}
		if r != ' ' {
			letters++
		}
	}
	return letters >= 2
}

// drawMark puts a signature in the box of an invigilator centred on x.
func (p *examSheet) drawMark(x float64, mark signatureMark) {
	if mark.Typed != nil {
		family := fmt.Sprintf("Sign%d", mark.Typed.Style)
		font, err := signatureFont(mark.Typed.Style)
		if err != nil {
			p.SetError(err)
			return
		}
		p.AddUTF8FontFromBytes(family, "", font)
		size := 34.0
		p.SetFont(family, "", size)
		if w := p.GetStringWidth(mark.Typed.Text); w > 66 {
			size *= 66 / w
			p.SetFont(family, "", size)
		}
		p.SetTextColor(22, 46, 82)
		p.center(x, p.y+19, mark.Typed.Text)
		p.ink()
		return
	}
	p.SetLineCapStyle("round")
	p.SetLineWidth(0.5)
	p.SetDrawColor(22, 46, 82)
	for _, stroke := range mark.Strokes {
		for j := 1; j < len(stroke); j++ {
			a, b := stroke[j-1], stroke[j]
			p.Line(x-34+0.068*float64(a[0]), p.y+5+0.068*float64(a[1]), x-34+0.068*float64(b[0]), p.y+5+0.068*float64(b[1]))
		}
	}
}

// latestReport is the newest signed report of a room, with the marks on it.
type latestReport struct {
	id       int
	signedAt string
	snapshot documentSnapshot
	marks    map[int]savedMark
}
type savedMark struct {
	account  int
	signedAt string
	mark     signatureMark
}

func (s documentScope) latestReport(q documentDB, session int) (latestReport, error) {
	r := latestReport{marks: map[int]savedMark{}}
	var raw []byte
	if err := q.QueryRow(`SELECT id,signed_at,snapshot FROM signed_exam_documents
 WHERE tenant_id=? AND room_id=? AND session_id=? AND kind='report' ORDER BY version DESC LIMIT 1`, s.tenant, s.room, session).Scan(&r.id, &r.signedAt, &raw); err != nil {
		return r, err
	}
	if err := json.Unmarshal(raw, &r.snapshot); err != nil {
		return r, err
	}
	rows, err := q.Query(`SELECT teacher_id,account_id,signed_at,mark FROM signed_document_ink WHERE document_id=?`, r.id)
	if err != nil {
		return r, err
	}
	defer rows.Close()
	for rows.Next() {
		var teacher int
		var m savedMark
		if err = rows.Scan(&teacher, &m.account, &m.signedAt, &raw); err != nil {
			return r, err
		}
		if err = json.Unmarshal(raw, &m.mark); err != nil {
			return r, err
		}
		r.marks[teacher] = m
	}
	return r, rows.Err()
}

// canCosign: the colleague signed, this teacher has not, and the pairing is still the same.
// Reports from before marks were kept need a new signature from both.
func (r latestReport) canCosign(teacher int, current []documentSupervisor) bool {
	if teacher <= 0 || len(r.snapshot.Supervisors) != 2 || len(current) != 2 {
		return false
	}
	mine := false
	for i, p := range r.snapshot.Supervisors {
		if p.ID != current[i].ID || p.Name != current[i].Name {
			return false
		}
		if p.ID == teacher {
			if p.Signed {
				return false
			}
			mine = true
		} else if _, kept := r.marks[p.ID]; !p.Signed || !kept {
			return false
		}
	}
	return mine
}

// cosigned adds this teacher to the signed report. Everything else on it stays as it was.
func (s documentScope) cosigned(q documentDB, w documentWave, in documentInput) (documentSnapshot, error) {
	r, err := s.latestReport(q, in.SessionID)
	if errors.Is(err, sql.ErrNoRows) {
		return documentSnapshot{}, errDocChanged
	}
	if err != nil {
		return documentSnapshot{}, err
	}
	d := r.snapshot
	activity, err := s.activity(q, in.SessionID)
	if err != nil {
		return d, err
	}
	now, err := s.attendance(q, w, activity)
	if err != nil {
		return d, err
	}
	if !r.canCosign(s.teacher, w.Supervisors) || w.StaffingHash != in.StaffingHash || now.changedSince(d.Students) {
		return d, errDocChanged
	}
	names := []string{}
	for i := range d.Supervisors {
		d.Supervisors[i].Signed = true
		names = append(names, d.Supervisors[i].Name)
	}
	d.SubmitterID, d.StaffingHash, d.Signer = s.teacher, w.StaffingHash, strings.Join(names, " dan ")
	return d, nil
}

// unsignedCopy prints a signed document again with an empty signature column, for schools
// that want ink on paper. The caller has checked the access to it.
func (s documentScope) unsignedCopy(q documentDB, id int) ([]byte, error) {
	var raw []byte
	var signedAt string
	if err := q.QueryRow(`SELECT snapshot,signed_at FROM signed_exam_documents WHERE id=? AND tenant_id=?`, id, s.tenant).Scan(&raw, &signedAt); err != nil {
		return nil, err
	}
	var d, profile documentSnapshot
	if err := json.Unmarshal(raw, &d); err != nil {
		return nil, err
	}
	if err := s.loadProfile(q, &profile); err != nil {
		return nil, err
	}
	d.logo = profile.logo
	signed, _ := parseStoredTime(signedAt)
	return renderExamDocument(d, signed, nil)
}

// signatureMarks collects the marks to print on d, and the rows to keep with it.
func (s documentScope) signatureMarks(q documentDB, in documentInput, d documentSnapshot, signedAt string) (map[int]savedMark, error) {
	marks := map[int]savedMark{}
	if in.Mode == "cosign" {
		r, err := s.latestReport(q, in.SessionID)
		if err != nil {
			return nil, err
		}
		marks = r.marks
	}
	marks[s.teacher] = savedMark{account: s.teacher, signedAt: signedAt, mark: signatureMark{Strokes: in.Strokes, Typed: in.Typed}}
	if in.Mode == "both" {
		for _, p := range d.Supervisors {
			if p.ID != s.teacher {
				marks[p.ID] = savedMark{account: s.teacher, signedAt: signedAt, mark: signatureMark{Strokes: in.PartnerStrokes}}
			}
		}
	}
	return marks, nil
}

func printedMarks(saved map[int]savedMark) map[int]signatureMark {
	out := make(map[int]signatureMark, len(saved))
	for id, m := range saved {
		out[id] = m.mark
	}
	return out
}

func saveMarks(tx *sql.Tx, document int64, marks map[int]savedMark) error {
	for teacher, m := range marks {
		raw, err := json.Marshal(m.mark)
		if err != nil {
			return err
		}
		if _, err = tx.Exec(`INSERT INTO signed_document_ink(document_id,teacher_id,account_id,method,mark,signed_at) VALUES(?,?,?,?,?,?)`,
			document, teacher, m.account, m.mark.method(), string(raw), m.signedAt); err != nil {
			return err
		}
	}
	return nil
}
