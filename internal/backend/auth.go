package backend

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type TokenClaims struct {
	UserID string `json:"uid"`
	Email  string `json:"email"`
	Nama   string `json:"nama"`
	Role   string `json:"role"` // "user" atau "admin"
	Exp    int64  `json:"exp"`
}

// hashPassword membuat salted iterative HMAC-SHA256 hash murni standard library
func hashPassword(password string) string {
	salt := make([]byte, 16)
	_, _ = rand.Read(salt)
	saltHex := hex.EncodeToString(salt)
	derived := deriveHash(password, saltHex)
	return "v1$" + saltHex + "$" + derived
}

func deriveHash(password, saltHex string) string {
	key := []byte(saltHex)
	data := []byte(password)
	var out []byte
	for i := 0; i < 12000; i++ {
		h := hmac.New(sha256.New, key)
		h.Write(data)
		out = h.Sum(nil)
		data = out
	}
	return hex.EncodeToString(out)
}

func verifyPassword(password, stored string) bool {
	parts := strings.Split(stored, "$")
	if len(parts) != 3 || parts[0] != "v1" {
		return false
	}
	expected := deriveHash(password, parts[1])
	return hmac.Equal([]byte(expected), []byte(parts[2]))
}

func signToken(claims TokenClaims, secret string) (string, error) {
	raw, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	payload := base64.RawURLEncoding.EncodeToString(raw)
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(payload))
	sig := base64.RawURLEncoding.EncodeToString(m.Sum(nil))
	return payload + "." + sig, nil
}

func parseToken(tokenStr, secret string) (*TokenClaims, error) {
	parts := strings.Split(strings.TrimSpace(tokenStr), ".")
	if len(parts) != 2 {
		return nil, fmt.Errorf("token tidak valid")
	}
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(parts[0]))
	expectedSig := base64.RawURLEncoding.EncodeToString(m.Sum(nil))
	if !hmac.Equal([]byte(expectedSig), []byte(parts[1])) {
		return nil, fmt.Errorf("signature token tidak valid")
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, fmt.Errorf("gagal decode token")
	}
	var claims TokenClaims
	if err := json.Unmarshal(raw, &claims); err != nil {
		return nil, fmt.Errorf("format klaim tidak valid")
	}
	if time.Now().Unix() > claims.Exp {
		return nil, fmt.Errorf("sesi login sudah berakhir")
	}
	return &claims, nil
}

func extractBearerToken(r *http.Request) string {
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	if strings.HasPrefix(strings.ToLower(auth), "bearer ") {
		return strings.TrimSpace(auth[7:])
	}
	return ""
}

type GoogleTokenInfo struct {
	Sub           string `json:"sub"`
	Email         string `json:"email"`
	EmailVerified string `json:"email_verified"`
	Name          string `json:"name"`
	Picture       string `json:"picture"`
	Aud           string `json:"aud"`
}

// verifyGoogleIDToken memvalidasi ID Token resmi dari Google Identity Services
func verifyGoogleIDToken(idToken, expectedClientID string) (*GoogleTokenInfo, error) {
	endpoint := "https://oauth2.googleapis.com/tokeninfo?id_token=" + url.QueryEscape(idToken)
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Get(endpoint)
	if err != nil {
		return nil, fmt.Errorf("gagal menghubungi server Google: %v", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("token Google tidak valid atau kedaluwarsa")
	}

	var info GoogleTokenInfo
	if err := json.Unmarshal(body, &info); err != nil {
		return nil, fmt.Errorf("gagal membaca respon Google")
	}
	if strings.TrimSpace(expectedClientID) != "" && info.Aud != strings.TrimSpace(expectedClientID) {
		return nil, fmt.Errorf("Google Client ID tidak cocok")
	}
	if strings.ToLower(info.EmailVerified) != "true" {
		return nil, fmt.Errorf("email Gmail belum terverifikasi")
	}
	if strings.TrimSpace(info.Email) == "" {
		return nil, fmt.Errorf("email tidak ditemukan pada akun Google")
	}
	return &info, nil
}
