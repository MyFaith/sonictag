package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/MyFaith/sonictag/packages/server/internal/db"
	"github.com/MyFaith/sonictag/packages/server/internal/models"
	"golang.org/x/crypto/scrypt"
)

const (
	SessionCookieName = "sonictag_session"
	sessionTTLSeconds = 30 * 24 * 60 * 60
	minPasswordLength = 6
	maxPasswordLength = 128
	loginWindow       = 15 * time.Minute
	maxLoginFailures  = 10
)

type failureRecord struct {
	count   int
	resetAt time.Time
}

var (
	failMu        sync.Mutex
	loginFailures = make(map[string]failureRecord)
)

func ValidatePasswordStrength(password string) string {
	n := utf8.RuneCountInString(password)
	if n < minPasswordLength {
		return fmt.Sprintf("密码长度不能少于 %d 位", minPasswordLength)
	}
	if n > maxPasswordLength {
		return fmt.Sprintf("密码长度不能超过 %d 位", maxPasswordLength)
	}
	return ""
}

func HashPassword(password string, salt string) (string, string) {
	actualSalt := salt
	if actualSalt == "" {
		b := make([]byte, 16)
		_, _ = rand.Read(b)
		actualSalt = hex.EncodeToString(b)
	}
	dk, err := scrypt.Key([]byte(password), []byte(actualSalt), 1<<14, 8, 1, 64)
	if err != nil {
		panic(fmt.Sprintf("scrypt derivation failed: %v", err))
	}
	return hex.EncodeToString(dk), actualSalt
}

func VerifyPassword(password, expectedHash, salt string) bool {
	expected, err := hex.DecodeString(expectedHash)
	if err != nil || len(expected) != 64 {
		return false
	}
	derived, err := scrypt.Key([]byte(password), []byte(salt), 1<<14, 8, 1, 64)
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(derived, expected) == 1
}

func HashSessionToken(rawToken string) string {
	sum := sha256.Sum256([]byte(rawToken))
	return hex.EncodeToString(sum[:])
}

func ParseSessionCookie(r *http.Request) string {
	c, err := r.Cookie(SessionCookieName)
	if err == nil && c.Value != "" {
		if decoded, decErr := url.QueryUnescape(c.Value); decErr == nil {
			return decoded
		}
		return c.Value
	}
	raw := r.Header.Get("Cookie")
	for _, part := range strings.Split(raw, ";") {
		k, v, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		if strings.TrimSpace(k) == SessionCookieName {
			val := strings.TrimSpace(v)
			if decoded, decErr := url.QueryUnescape(val); decErr == nil {
				return decoded
			}
			return val
		}
	}
	return ""
}

func isSecureRequest(r *http.Request) bool {
	proto := r.Header.Get("X-Forwarded-Proto")
	if proto != "" {
		first := strings.TrimSpace(strings.Split(proto, ",")[0])
		if first == "https" {
			return true
		}
	}
	return false
}

func IssueSessionCookie(database *db.AppDatabase, r *http.Request) string {
	rawBytes := make([]byte, 32)
	_, _ = rand.Read(rawBytes)
	rawToken := hex.EncodeToString(rawBytes)
	tokenHash := HashSessionToken(rawToken)
	expiresAt := time.Now().UTC().Add(time.Duration(sessionTTLSeconds) * time.Second).Format(time.RFC3339Nano)
	database.CreateAuthSession(tokenHash, expiresAt)

	attrs := []string{
		fmt.Sprintf("%s=%s", SessionCookieName, url.QueryEscape(rawToken)),
		"Path=/",
		"HttpOnly",
		"SameSite=Lax",
		fmt.Sprintf("Max-Age=%d", sessionTTLSeconds),
	}
	if isSecureRequest(r) {
		attrs = append(attrs, "Secure")
	}
	return strings.Join(attrs, "; ")
}

func ClearSessionCookie(database *db.AppDatabase, r *http.Request) string {
	if rawToken := ParseSessionCookie(r); rawToken != "" {
		database.DeleteAuthSession(HashSessionToken(rawToken))
	}
	attrs := []string{
		SessionCookieName + "=",
		"Path=/",
		"HttpOnly",
		"SameSite=Lax",
		"Max-Age=0",
	}
	if isSecureRequest(r) {
		attrs = append(attrs, "Secure")
	}
	return strings.Join(attrs, "; ")
}

func IsRequestAuthenticated(database *db.AppDatabase, r *http.Request) bool {
	if database.GetAuthConfig() == nil {
		return false
	}
	rawToken := ParseSessionCookie(r)
	if rawToken == "" {
		return false
	}
	return database.HasValidAuthSession(HashSessionToken(rawToken))
}

func GetAuthStatus(database *db.AppDatabase, r *http.Request) models.AuthStatus {
	cfg := database.GetAuthConfig()
	if cfg == nil {
		return models.AuthStatus{
			NeedsPasswordSetup: true,
			Authenticated:      false,
			PasswordUpdatedAt:  nil,
		}
	}
	updated := cfg.UpdatedAt
	return models.AuthStatus{
		NeedsPasswordSetup: false,
		Authenticated:      IsRequestAuthenticated(database, r),
		PasswordUpdatedAt:  &updated,
	}
}

func CheckLoginRateLimit(ip string) (bool, int64) {
	now := time.Now()
	failMu.Lock()
	defer failMu.Unlock()
	entry, ok := loginFailures[ip]
	if ok && now.Before(entry.resetAt) && entry.count >= maxLoginFailures {
		secs := int64(entry.resetAt.Sub(now).Seconds())
		if secs < 1 {
			secs = 1
		}
		return false, secs
	}
	return true, 0
}

func RecordLoginFailure(ip string) {
	now := time.Now()
	failMu.Lock()
	defer failMu.Unlock()
	entry, ok := loginFailures[ip]
	if ok && now.Before(entry.resetAt) {
		entry.count++
		loginFailures[ip] = entry
		return
	}
	loginFailures[ip] = failureRecord{
		count:   1,
		resetAt: now.Add(loginWindow),
	}
}

func ClearLoginFailures(ip string) {
	failMu.Lock()
	defer failMu.Unlock()
	delete(loginFailures, ip)
}
