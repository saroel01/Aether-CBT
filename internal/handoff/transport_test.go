package handoff

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"strings"
	"testing"
)

func device(t *testing.T) ([]byte, string) {
	t.Helper()
	secret, err := GenerateKey()
	if err != nil || len(secret) != 64 {
		t.Fatalf("GenerateKey: %v, %d bytes", err, len(secret))
	}
	pub, err := PublicKey(secret)
	if err != nil {
		t.Fatal(err)
	}
	return secret, pub
}

func TestIdentity(t *testing.T) {
	secret, pub := device(t)
	if err := ValidatePublicKey(pub); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(pub, "aether1:") || len(pub) != 138 {
		t.Fatal("unexpected identity format")
	}
	restored, err := PublicKey(bytes.Clone(secret))
	if err != nil || restored != pub {
		t.Fatal("identity not stable after reload")
	}
	want := sha256.Sum256([]byte(pub))
	id, err := Fingerprint(pub)
	if err != nil || id != hex.EncodeToString(want[:]) {
		t.Fatal("incorrect fingerprint")
	}

	for _, invalid := range [][]byte{nil, secret[:63], append(bytes.Clone(secret), 0), make([]byte, 64)} {
		if p, err := PublicKey(invalid); err == nil || p != "" {
			t.Fatal("accepted invalid secret")
		}
	}
	for _, invalid := range []string{"", pub[:137], pub + "=", pub + "\r\n", "aether2:" + pub[8:], pub[:137] + "B", "aether1:" + base64.RawURLEncoding.EncodeToString(make([]byte, 97))} {
		if ValidatePublicKey(invalid) == nil {
			t.Fatal("accepted malformed identity")
		}
		if got, err := Fingerprint(invalid); err == nil || got != "" {
			t.Fatal("fingerprinted invalid identity")
		}
	}
}

func TestTransportPairedRoundTrip(t *testing.T) {
	a, ap := device(t)
	b, bp := device(t)
	data := []byte("sensitive test payload from an exam session")
	for _, kind := range []string{Exam, Results, Acknowledgement, Activation} {
		t.Run(kind, func(t *testing.T) {
			wire, err := Seal(a, bp, kind, data)
			if err != nil {
				t.Fatal(err)
			}
			next, err := Seal(a, bp, kind, data)
			if err != nil || bytes.Equal(wire, next) {
				t.Fatal("expected fresh encryption for each transfer")
			}
			if bytes.Contains(wire, data) || bytes.Contains(wire, a) || bytes.Contains(wire, b) {
				t.Fatal("exposed confidential data")
			}
			got, err := Open(b, ap, kind, wire)
			if err != nil || !bytes.Equal(got, data) {
				t.Fatalf("Open: %v", err)
			}
		})
	}
}

func TestRejectWrongPeerKindAndTampering(t *testing.T) {
	a, ap := device(t)
	b, bp := device(t)
	c, cp := device(t)
	wire, err := Seal(a, bp, Exam, []byte("example"))
	if err != nil {
		t.Fatal(err)
	}
	reject := func(secret []byte, peer, kind string, body []byte) {
		t.Helper()
		if got, err := Open(secret, peer, kind, body); err == nil || got != nil {
			t.Fatal("released unauthenticated data")
		}
	}
	reject(c, ap, Exam, wire)
	reject(b, cp, Exam, wire)
	reject(b, bp, Exam, wire)
	reject(b, ap, Results, wire)
	reject(b, ap, "", wire)
	reject(b, "", Exam, wire)
	reject(nil, ap, Exam, wire)
	reject(b, ap, Exam, append(bytes.Clone(wire), 0))
	for i := range wire {
		reject(b, ap, Exam, wire[:i])
		body := bytes.Clone(wire)
		body[i] ^= 1
		reject(b, ap, Exam, body)
	}
	for _, tc := range []struct {
		secret          []byte
		recipient, kind string
	}{
		{a, ap, Exam}, {nil, bp, Exam}, {a, "", Exam}, {a, bp, "unknown"},
	} {
		if got, err := Seal(tc.secret, tc.recipient, tc.kind, []byte("data")); err == nil || got != nil {
			t.Fatal("sealed with invalid inputs")
		}
	}
}

func TestSizeLimits(t *testing.T) {
	a, ap := device(t)
	b, bp := device(t)
	oversized := make([]byte, MaxEnvelope+1)
	for _, plain := range [][]byte{nil, oversized[:MaxPlaintext+1]} {
		if data, err := Seal(a, bp, Exam, plain); err == nil || data != nil {
			t.Fatal("invalid payload size")
		}
	}
	if data, err := Open(b, ap, Exam, oversized); err == nil || data != nil {
		t.Fatal("oversized envelope")
	}
}
