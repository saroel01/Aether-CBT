package server

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"testing"
)

// Many school access points hide all phones behind one address.
func TestDesktopLetsAWholeWaveSignInFromOneAddress(t *testing.T) {
	eng := NewEngine()
	if err := eng.Start(t.Context(), Options{Config: testServerConfig(t, "0"), DesktopMode: true}); err != nil {
		t.Fatal(err)
	}
	defer eng.Stop(context.Background())
	login := func(path, student string) int {
		t.Helper()
		resp, err := http.Post(fmt.Sprintf("http://127.0.0.1:%d/api/auth/%s", eng.Status().Port, path), "application/json",
			bytes.NewBufferString(fmt.Sprintf(`{"no_id":%q,"password":"salah","token":"LAN357"}`, student)))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	for i := range 350 {
		if code := login("student-login", fmt.Sprintf("S%04d", i)); code == http.StatusTooManyRequests {
			t.Fatalf("student %d was turned away", i+1)
		}
	}
	turnedAway := false
	for range 15 {
		turnedAway = turnedAway || login("student-login", "S9999") == http.StatusTooManyRequests
	}
	if !turnedAway {
		t.Error("guessing the password of one student is not slowed down")
	}
}
