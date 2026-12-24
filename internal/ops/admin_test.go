package ops

import (
	"path/filepath"
	"testing"
)

func TestValidateAdminPassword(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		pass    string
		wantErr bool
	}{
		{name: "too short", pass: "abc123", wantErr: true},
		{name: "weak default admin123", pass: "admin123", wantErr: true},
		{name: "weak password123", pass: "Password123", wantErr: true},
		{name: "strong passphrase", pass: "Proktor#2026Sekolah", wantErr: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := ValidateAdminPassword(tt.pass)
			if (err != nil) != tt.wantErr {
				t.Errorf("ValidateAdminPassword(%q) err = %v, wantErr = %v", tt.pass, err, tt.wantErr)
			}
		})
	}
}

func TestUpsertAndCheckAdminAccount(t *testing.T) {
	t.Parallel()

	dbPath := filepath.Join(t.TempDir(), "cbt_aether.db")

	// Before DB exists.
	st, err := CheckAdminStatus(dbPath)
	if err != nil {
		t.Fatalf("CheckAdminStatus before create: %v", err)
	}
	if st.HasAdmin || st.DatabaseExists {
		t.Fatalf("expected HasAdmin=false, DatabaseExists=false; got %+v", st)
	}

	// Create first admin.
	res, err := UpsertAdminAccount(dbPath, AdminAccountInput{
		Username: "admin",
		Password: "Sekolah#2026Strong",
		FullName: "Proktor Utama",
		Role:     "admin",
	})
	if err != nil {
		t.Fatalf("UpsertAdminAccount create: %v", err)
	}
	if res.Updated {
		t.Error("expected Updated=false on first create")
	}

	// Duplicate without Force fails.
	if _, err := UpsertAdminAccount(dbPath, AdminAccountInput{
		Username: "admin",
		Password: "Sekolah#2026NewPass",
		Role:     "admin",
		Force:    false,
	}); err == nil {
		t.Fatal("expected duplicate without force to fail")
	}

	// Force update succeeds.
	res, err = UpsertAdminAccount(dbPath, AdminAccountInput{
		Username: "admin",
		Password: "Sekolah#2026NewPass",
		FullName: "Proktor Utama",
		Role:     "superadmin",
		Force:    true,
	})
	if err != nil {
		t.Fatalf("UpsertAdminAccount force update: %v", err)
	}
	if !res.Updated || res.Role != "superadmin" {
		t.Fatalf("unexpected force result: %+v", res)
	}

	// A new password from the panel, which no longer asks for a role, keeps the role.
	res, err = UpsertAdminAccount(dbPath, AdminAccountInput{Username: "admin", Password: "Sekolah#2026Lagi", Force: true})
	if err != nil || res.Role != "superadmin" {
		t.Fatalf("role after a new password: %+v %v", res, err)
	}

	st, err = CheckAdminStatus(dbPath)
	if err != nil {
		t.Fatalf("CheckAdminStatus after create: %v", err)
	}
	if !st.HasAdmin || st.AdminCount != 1 || len(st.Usernames) != 1 || st.Usernames[0] != "admin" {
		t.Fatalf("unexpected status after upsert: %+v", st)
	}
}
