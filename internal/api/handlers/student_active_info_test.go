package handlers

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestGetActiveExamInfoUsesCustomTitleAndActiveFlagWithOptionalFields(t *testing.T) {
	app, _, database, cleanup := newAdminTestApp(t, "admin")
	defer cleanup()
	if _, err := database.Exec(`
		DELETE FROM settings WHERE tenant_id=1;
		INSERT INTO settings (tenant_id, exam_title, token, is_exam_active)
			VALUES (1, 'Asesmen Akhir Semester', 'ABC234', FALSE);
		INSERT INTO school_profiles (tenant_id, timezone) VALUES (1, 'Asia/Makassar');
	`); err != nil {
		t.Fatal(err)
	}

	SetAntiCheatLockThreshold(4)
	defer SetAntiCheatLockThreshold(3)
	app.Get("/api/student/active-info", GetActiveExamInfo)
	resp := doJSON(t, app, http.MethodGet, "/api/student/active-info", nil)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("active info returned HTTP %d", resp.StatusCode)
	}
	var result struct {
		Data struct {
			Title    string `json:"exam_title"`
			Proctor  string `json:"proctor_name"`
			Footer   string `json:"footer_text"`
			IsActive bool   `json:"is_exam_active"`
			Zone     string `json:"timezone"`
			Limit    int    `json:"infraction_limit"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}
	if result.Data.Limit != 4 {
		t.Errorf("infraction_limit = %d, want the configured 4", result.Data.Limit)
	}
	if result.Data.Title != "Asesmen Akhir Semester" || result.Data.IsActive ||
		result.Data.Proctor != "" || result.Data.Footer != "" || result.Data.Zone != "Asia/Makassar" {
		t.Fatalf("unexpected active exam settings: %+v", result.Data)
	}
}
