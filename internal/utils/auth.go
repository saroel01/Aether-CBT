package utils

import (
	"crypto/rand"
	"encoding/hex"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

var jwtSecret = []byte("")

// SetJWTSecret allows overriding the secret at startup (from config)
func SetJWTSecret(secret string) {
	if secret == "" {
		panic("FATAL: JWT secret tidak boleh kosong. Set JWT_SECRET di environment sebelum menjalankan aplikasi.")
	}
	jwtSecret = []byte(secret)
}

func GenerateSecureToken(byteLength int) (string, error) {
	if byteLength <= 0 {
		byteLength = 32
	}
	bytes := make([]byte, byteLength)
	if _, err := rand.Read(bytes); err != nil {
		return "", err
	}
	return hex.EncodeToString(bytes), nil
}

// ExamTokenMode controls the character set for human-typed exam entry tokens.
// Ambiguous characters (O, 0, I, 1) are intentionally excluded so teachers and students
// never misread tokens written on whiteboards or classroom projectors.
const (
	ExamTokenLetters = "ABCDEFGHJKLMNPQRSTUVWXYZ"
	ExamTokenDigits  = "23456789"
	ExamTokenMixed   = ExamTokenLetters + ExamTokenDigits
)

// GenerateExamToken returns a cryptographically random, human-readable exam token
// of 6 or 7 characters (default 6). Mode may be "mixed", "letters", or "digits".
func GenerateExamToken(length int, mode string) (string, error) {
	if length < 6 || length > 7 {
		length = 6
	}
	charset := ExamTokenMixed
	switch mode {
	case "letters":
		charset = ExamTokenLetters
	case "digits":
		charset = ExamTokenDigits
	}
	max := len(charset)
	limit := 256 - (256 % max)

	out := make([]byte, 0, length)
	buf := make([]byte, 16)
	for len(out) < length {
		if _, err := rand.Read(buf); err != nil {
			return "", err
		}
		for _, b := range buf {
			if int(b) < limit {
				out = append(out, charset[int(b)%max])
				if len(out) == length {
					break
				}
			}
		}
	}
	return string(out), nil
}

// GetJWTSecret returns the current JWT secret (for middleware that can't import config)
func GetJWTSecret() string {
	if len(jwtSecret) == 0 {
		panic("FATAL: JWT secret belum di-set. Panggil SetJWTSecret terlebih dahulu dengan nilai dari environment.")
	}
	return string(jwtSecret)
}

// BcryptCost is the cost factor used for bcrypt password hashing (10 = standard).
// Cost 14 was previously saturating CPU cores when hundreds of students logged in concurrently (P1-8).
const BcryptCost = 10

// HashPassword hashes a password using bcrypt with BcryptCost
func HashPassword(password string) (string, error) {
	bytes, err := bcrypt.GenerateFromPassword([]byte(password), BcryptCost)
	return string(bytes), err
}

// CheckPasswordHash compares a plaintext password against a stored bcrypt hash using
// bcrypt's constant-time comparison. A stored value that is not a bcrypt hash (empty,
// too short, or plaintext) is always rejected — there is no plaintext fallback. The
// short-prefix guard avoids feeding garbage into CompareHashAndPassword.
func CheckPasswordHash(password, hash string) bool {
	if len(hash) < 7 || (hash[:4] != "$2a$" && hash[:4] != "$2b$" && hash[:4] != "$2y$") {
		return false
	}
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

// GenerateToken generates a JWT token with token version 0.
func GenerateToken(userID int, tenantID int, role string) (string, error) {
	return GenerateTokenWithVersion(userID, tenantID, role, 0)
}

// GenerateTokenWithVersion generates a JWT carrying the account's token_version as
// claim "tv"; AuthMiddleware rejects it once the stored version moves on (M5).
func GenerateTokenWithVersion(userID int, tenantID int, role string, tv int) (string, error) {
	claims := jwt.MapClaims{
		"user_id":   userID,
		"tenant_id": tenantID,
		"role":      role,
		"tv":        tv,
		"exp":       time.Now().Add(time.Hour * 24).Unix(),
		"iat":       time.Now().Unix(),
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString(jwtSecret)
}

// ValidateToken validates a JWT token
func ValidateToken(tokenString string) (*jwt.Token, error) {
	return jwt.Parse(tokenString, func(token *jwt.Token) (interface{}, error) {
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, jwt.ErrSignatureInvalid
		}
		return jwtSecret, nil
	})
}
