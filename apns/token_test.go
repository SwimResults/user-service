package apns

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// Apple only accepts tokens signed with ES256, with the key id in the header and team id and issue time as claims.
func TestTokenGenerate(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	token := &Token{AuthKey: key, KeyID: "KEY", TeamID: "TEAM"}
	bearer, err := token.GenerateIfExpired()
	if err != nil {
		t.Fatal(err)
	}

	claims := jwt.MapClaims{}
	parsed, err := jwt.ParseWithClaims(bearer, claims, func(*jwt.Token) (any, error) { return &key.PublicKey, nil },
		jwt.WithValidMethods([]string{"ES256"}), jwt.WithIssuer("TEAM"), jwt.WithIssuedAt())
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Header["kid"] != "KEY" || len(parsed.Header) != 2 || len(claims) != 2 {
		t.Errorf("unexpected header %v or claims %v", parsed.Header, claims)
	}
	if iat, err := claims.GetIssuedAt(); err != nil || time.Since(iat.Time) > time.Minute {
		t.Errorf("unexpected issue time %v (%v)", iat, err)
	}

	if again, _ := token.GenerateIfExpired(); again != bearer {
		t.Error("a valid token has to be reused")
	}
}
