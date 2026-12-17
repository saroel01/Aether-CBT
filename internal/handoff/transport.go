// Package handoff protects offline exam transfers between two paired servers.
// The caller pins peer fingerprints out of band and checks the transfer ID,
// tenant, session, state and replay rules inside the authenticated payload.
// Opening an envelope alone does not authorize any database change.
package handoff

import (
	"bytes"
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/hpke"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
)

const (
	Exam            = "exam"
	Acknowledgement = "acknowledgement"
	Activation      = "activation"
	Results         = "results"
	Documents       = "documents"

	// Limit the transport before buffering it and separately cap any archive
	// expansion when decoding the payload.
	MaxPlaintext = 128 << 20
	MaxEnvelope  = MaxPlaintext + envelopeOverhead

	prefix           = "aether1:"
	magic            = "AETHER-CBT/HANDOFF/1\x00"
	p256PublicSize   = 65
	publicSize       = ed25519.PublicKeySize + p256PublicSize
	headerSize       = len(magic) + 1 + 2*sha256.Size
	envelopeOverhead = headerSize + p256PublicSize + 16 + ed25519.SignatureSize
)

var (
	kem         = hpke.DHKEM(ecdh.P256())
	errSecret   = errors.New("handoff: invalid device key")
	errPeer     = errors.New("handoff: invalid peer identity")
	errEnvelope = errors.New("handoff: invalid envelope")
	errSeal     = errors.New("handoff: cannot seal payload")
)

// GenerateKey returns a signing seed and an independent HPKE private key.
// Persist once per server. Never place this value in an export, log or response.
func GenerateKey() ([]byte, error) {
	box, err := kem.GenerateKey()
	if err != nil {
		return nil, err
	}
	priv, err := box.Bytes()
	if err != nil {
		return nil, err
	}
	seed := make([]byte, ed25519.SeedSize)
	rand.Read(seed)
	return append(seed, priv...), nil
}

type identity struct {
	signing ed25519.PrivateKey
	box     hpke.PrivateKey
	public  string
}

func load(secret []byte) (identity, error) {
	if len(secret) != ed25519.SeedSize+32 {
		return identity{}, errSecret
	}
	box, err := kem.NewPrivateKey(secret[ed25519.SeedSize:])
	if err != nil {
		return identity{}, errSecret
	}
	signing := ed25519.NewKeyFromSeed(secret[:ed25519.SeedSize])
	raw := append(signing.Public().(ed25519.PublicKey), box.PublicKey().Bytes()...)
	return identity{signing, box, prefix + base64.RawURLEncoding.EncodeToString(raw)}, nil
}

// PublicKey returns the canonical identity to exchange with another server.
func PublicKey(secret []byte) (string, error) {
	id, err := load(secret)
	return id.public, err
}

type peer struct {
	signing ed25519.PublicKey
	box     hpke.PublicKey
}

func parse(public string) (peer, error) {
	encoded, ok := strings.CutPrefix(public, prefix)
	if !ok || len(encoded) != base64.RawURLEncoding.EncodedLen(publicSize) {
		return peer{}, errPeer
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(encoded)
	if err != nil || len(raw) != publicSize {
		return peer{}, errPeer
	}
	box, err := kem.NewPublicKey(raw[ed25519.PublicKeySize:])
	if err != nil {
		return peer{}, errPeer
	}
	return peer{raw[:ed25519.PublicKeySize], box}, nil
}

// ValidatePublicKey checks the public identity format, not trust or ownership.
func ValidatePublicKey(public string) error {
	_, err := parse(public)
	return err
}

// Fingerprint identifies both keys and the identity format version.
func Fingerprint(public string) (string, error) {
	if err := ValidatePublicKey(public); err != nil {
		return "", err
	}
	digest := sha256.Sum256([]byte(public))
	return hex.EncodeToString(digest[:]), nil
}

// The fixed header is both HPKE info and part of the signed message.
// Rebuild from trusted local expectations; never select a sender from the file.
func header(kind, from, to string) ([]byte, error) {
	var code byte
	switch kind {
	case Exam:
		code = 1
	case Acknowledgement:
		code = 2
	case Activation:
		code = 3
	case Results:
		code = 4
	case Documents:
		code = 5
	default:
		return nil, errEnvelope
	}
	if from == to {
		return nil, errPeer
	}
	source, destination := sha256.Sum256([]byte(from)), sha256.Sum256([]byte(to))
	h := make([]byte, 0, headerSize)
	h = append(h, magic...)
	h = append(h, code)
	h = append(h, source[:]...)
	return append(h, destination[:]...), nil
}

// Seal encrypts for the paired recipient via RFC 9180 and signs the complete
// header, encapsulated key and ciphertext with Ed25519.
func Seal(secret []byte, recipient, kind string, plain []byte) ([]byte, error) {
	if len(plain) == 0 || len(plain) > MaxPlaintext {
		return nil, errEnvelope
	}
	local, err := load(secret)
	if err != nil {
		return nil, err
	}
	remote, err := parse(recipient)
	if err != nil {
		return nil, err
	}
	h, err := header(kind, local.public, recipient)
	if err != nil {
		return nil, err
	}
	enc, sender, err := hpke.NewSender(remote.box, hpke.HKDFSHA256(), hpke.AES256GCM(), h)
	if err != nil {
		return nil, errSeal
	}
	ciphertext, err := sender.Seal(nil, plain)
	if err != nil {
		return nil, errSeal
	}
	wire := make([]byte, 0, len(plain)+envelopeOverhead)
	wire = append(wire, h...)
	wire = append(wire, enc...)
	wire = append(wire, ciphertext...)
	return append(wire, ed25519.Sign(local.signing, wire)...), nil
}

// Open rejects wrong peers, destinations, versions and message kinds before
// decryption. Files with invalid signatures or ciphertexts reveal no plaintext.
func Open(secret []byte, trustedSender, kind string, wire []byte) ([]byte, error) {
	if len(wire) <= envelopeOverhead || len(wire) > MaxEnvelope {
		return nil, errEnvelope
	}
	local, err := load(secret)
	if err != nil {
		return nil, err
	}
	remote, err := parse(trustedSender)
	if err != nil {
		return nil, err
	}
	h, err := header(kind, trustedSender, local.public)
	if err != nil || !bytes.Equal(h, wire[:headerSize]) {
		return nil, errEnvelope
	}
	n := len(wire) - ed25519.SignatureSize
	if !ed25519.Verify(remote.signing, wire[:n], wire[n:]) {
		return nil, errEnvelope
	}
	plain, err := hpke.Open(local.box, hpke.HKDFSHA256(), hpke.AES256GCM(), h, wire[headerSize:n])
	if err != nil {
		return nil, errEnvelope
	}
	return plain, nil
}
