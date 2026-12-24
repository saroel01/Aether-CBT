package handlers

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func (s *sharedSchool) folders() (names []string) {
	s.Helper()
	list, err := os.ReadDir(filepath.Join(soalStorageDir, "default"))
	if err != nil {
		s.Fatal(err)
	}
	for _, f := range list {
		names = append(names, f.Name())
	}
	return
}

func TestTeacherCopiesQuestionsForAnotherSemester(t *testing.T) {
	s := newSharedSchool(t)
	id := s.upload(s.bu, "/teacher", map[string]string{"assignment_ids": "[1,2]", "nama": "Peluang"})
	s.fillBlueprint(id)
	s.exec(`INSERT INTO teaching_assignment(id,tenant_id,teacher_id,class_id,subject_id,academic_year,semester) VALUES(10,1,1,5,2,'2027/2028',1),(11,1,1,2,1,'2026/2027',1)`)
	copyOf := func(want int, body map[string]any) (out struct{ ID int }) {
		t.Helper()
		s.want(want)(s.call(s.bu, "POST", fmt.Sprintf("/teacher/teaching/packages/%d/copy", id), body, nil, "", &out))
		return
	}
	copyOf(400, map[string]any{"name": " ", "assignment_ids": []int{10}})
	copyOf(400, map[string]any{"name": "Peluang"})
	copyOf(403, map[string]any{"name": "Peluang", "assignment_ids": []int{3}})  // a class of somebody else
	copyOf(403, map[string]any{"name": "Peluang", "assignment_ids": []int{11}}) // another subject
	if n := len(s.folders()); n != 1 {
		t.Fatalf("refused copies left %d folders", n)
	}
	made := copyOf(200, map[string]any{"name": "Peluang tahun ini", "assignment_ids": []int{10}})
	var found teachingPackage
	for _, p := range s.packages(s.bu, "/teacher") {
		if p.ID == made.ID {
			found = p
		}
	}
	if found.SoalPackage == nil || found.AcademicYear != "2027/2028" || found.BlueprintCount != 80 || found.QuestionCount != 80 || found.BlueprintLocked {
		t.Fatalf("copy = %+v", found)
	}
	var plan blueprintDocument
	s.want(200)(s.call(s.bu, "GET", fmt.Sprintf("/teacher/teaching/packages/%d/blueprint", made.ID), nil, nil, "", &plan))
	if plan.Version != 1 || plan.Questions[0].Material != "Materi" {
		t.Errorf("kisi-kisi of the copy: %+v", plan.Questions[0])
	}
	s.want(200)(s.call(s.bu, "GET", fmt.Sprintf("/teacher/teaching/packages/%d/questions", made.ID), nil, nil, "", nil))
	if _, body := s.call(s.bu, "GET", fmt.Sprintf("/teacher/teaching/packages/%d/history", made.ID), nil, nil, "", nil); !strings.Contains(body, `"action":"copy"`) || !strings.Contains(body, `"source_name":"Peluang"`) {
		t.Errorf("history: %s", body)
	}
	// Pak B does not teach these classes and must not learn that the questions exist.
	s.want(404)(s.call(s.pak, "POST", fmt.Sprintf("/teacher/teaching/packages/%d/copy", made.ID), map[string]any{"name": "x", "assignment_ids": []int{3}}, nil, "", nil))
}

func TestSectionTakesQuestionsFromTeacher(t *testing.T) {
	s := newTryoutSchool(t)
	pkg := s.upload(s.bu, "/teacher", map[string]string{"assignment_ids": "[1]", "nama": "Kuantitatif"})
	s.fillBlueprint(pkg)
	start := time.Now().Add(time.Hour)
	in := s.sequence(start, 1, section("Pengetahuan Kuantitatif", pkg, 20), section("Penalaran Umum", 103, 30))
	in["class_ids"] = []int{2, 3} // The questions belong to XI-1 only.
	var made struct{ ID int }
	s.want(200)(s.call(s.admin, "POST", "/admin/tryouts", in, nil, "", &made))
	parts := s.book(s.admin, "/admin", made.ID).Tryout.Parts
	used := parts[0].PackageID
	if used == pkg || parts[0].PackageName != "Kuantitatif (Pengetahuan Kuantitatif)" || parts[1].PackageID != 103 {
		t.Fatalf("parts = %+v", parts)
	}
	if n := s.count(`SELECT count(*) FROM teaching_package WHERE package_id=?`, used); n != 0 {
		t.Error("the copy belongs to a teacher")
	}
	// The same questions again need no second copy, also when the form sends the original.
	var second struct{ ID int }
	in["name"], in["start_at"] = "Tryout kedua", start.Add(24*time.Hour).Format(time.RFC3339)
	s.want(200)(s.call(s.admin, "POST", "/admin/tryouts", in, nil, "", &second))
	if again := s.book(s.admin, "/admin", second.ID).Tryout.Parts[0].PackageID; again != used {
		t.Errorf("package %d instead of %d", again, used)
	}
	first := section("Pengetahuan Kuantitatif", pkg, 25)
	first["session_id"] = parts[0].SessionID
	last := section("Penalaran Umum", 103, 30)
	last["session_id"] = parts[1].SessionID
	change := s.sequence(start, 1, first, last)
	change["class_ids"] = []int{2, 3}
	s.want(200)(s.call(s.admin, "PUT", fmt.Sprintf("/admin/tryouts/%d", made.ID), change, nil, "", nil))
	if now := s.book(s.admin, "/admin", made.ID).Tryout.Parts[0]; now.SessionID != parts[0].SessionID || now.PackageID != used || now.Minutes != 25 {
		t.Errorf("after the change: %+v", now)
	}
	if n := len(s.folders()); n != 2 {
		t.Errorf("%d folders, want the original and one copy", n)
	}
	// A refused tryout leaves nothing behind.
	bad := s.sequence(start, 1, section("Penalaran Matematika", pkg, 20), section("Literasi", 9999, 20))
	s.want(422)(s.call(s.admin, "POST", "/admin/tryouts", bad, nil, "", nil))
	if n := len(s.folders()); n != 2 {
		t.Errorf("a refused tryout left files: %d folders", n)
	}
	// Per subject, the questions must still be those of the subject.
	if _, status, _ := s.create("Tryout mapel", []int{2}, map[string]any{"subject_id": physics, "package_id": pkg, "start_at": start.Format(time.RFC3339), "minutes": 30}); status != 422 {
		t.Errorf("wrong subject accepted: %d", status)
	}
}
