package api

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"onrune/internal/engine"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func accessFixture(t *testing.T) (*AccessTokens, ed25519.PrivateKey) {
	t.Helper()
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	raw := fmt.Sprintf(`{"issuer":"test-issuer","audience":"onrune","keys":{"k1":%q},"subjects":{"owner":{"tenant":"a","user":"u"},"elsewhere":{"tenant":"b","user":"u"},"operator":{"tenant":"a","user":"admin","admin":true}}}`, base64.RawURLEncoding.EncodeToString(pub))
	a, err := LoadAccessTokens(strings.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{raw + "{}", strings.Replace(raw, `"tenant":"b"`, `"tenant":"a"`, 1), strings.Replace(raw, `"keys":`, `"notkeys":`, 1)} {
		if _, err := LoadAccessTokens(strings.NewReader(bad)); err == nil {
			t.Fatal("accepted invalid config")
		}
	}
	return a, key
}

func claims(subject string) jwt.MapClaims {
	now := time.Now().Unix()
	return jwt.MapClaims{"iss": "test-issuer", "aud": "onrune", "sub": subject, "iat": now - 1, "exp": now + 120}
}

func signed(t *testing.T, c jwt.MapClaims, method jwt.SigningMethod, key any, kid, typ string) string {
	t.Helper()
	token := jwt.NewWithClaims(method, c)
	token.Header["typ"], token.Header["kid"] = typ, kid
	raw, err := token.SignedString(key)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestAccessTokenRejectsInvalidCredentials(t *testing.T) {
	a, key := accessFixture(t)
	_, other, _ := ed25519.GenerateKey(rand.Reader)
	for _, tc := range []struct {
		name, claim string
		value       any
	}{
		{"expired", "exp", time.Now().Unix() - 2},
		{"missing-exp", "exp", nil},
		{"missing-iat", "iat", nil},
		{"wrong-issuer", "iss", "another"},
		{"wrong-audience", "aud", "some-other-api"},
		{"multiple-audiences", "aud", []string{"onrune", "other"}},
		{"unknown-subject", "sub", "intruder"},
		{"long-lived", "exp", time.Now().Add(time.Hour).Unix()},
		{"future-issued", "iat", time.Now().Add(time.Minute).Unix()},
		{"not-before", "nbf", time.Now().Add(time.Minute).Unix()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := claims("owner")
			if tc.value == nil {
				delete(c, tc.claim)
			} else {
				c[tc.claim] = tc.value
			}
			if id, _ := a.verify(signed(t, c, jwt.SigningMethodEdDSA, key, "k1", "at+jwt")); id != (Identity{}) {
				t.Fatal("accepted invalid claims")
			}
		})
	}
	for _, raw := range []string{
		signed(t, claims("owner"), jwt.SigningMethodEdDSA, other, "k1", "at+jwt"),
		signed(t, claims("owner"), jwt.SigningMethodEdDSA, key, "unknown", "at+jwt"),
		signed(t, claims("owner"), jwt.SigningMethodEdDSA, key, "k1", "JWT"),
		signed(t, claims("owner"), jwt.SigningMethodHS256, []byte(key.Public().(ed25519.PublicKey)), "k1", "at+jwt"),
	} {
		if id, _ := a.verify(raw); id != (Identity{}) {
			t.Fatal("accepted invalid signature or header")
		}
	}
}

func TestSignedAccessHTTPRolesAndStream(t *testing.T) {
	a, key := accessFixture(t)
	manifest, err := os.ReadFile("../../examples/crm.json")
	if err != nil {
		t.Fatal(err)
	}
	m, err := engine.Load(strings.NewReader(string(manifest)))
	if err != nil {
		t.Fatal(err)
	}
	s := httptest.NewServer((&Server{Store: NewMemory(), Access: a, Tokens: map[string]Identity{"fallback": {"a", "u", true}}, Projects: map[string]Project{"default": {Tenant: "a", Runtime: engine.Runtime{Manifest: m}}}}).Handler())
	defer s.Close()
	token := func(c jwt.MapClaims) string { return signed(t, c, jwt.SigningMethodEdDSA, key, "k1", "at+jwt") }
	c := claims("owner")
	c["admin"], c["tenant"], c["user"] = true, "b", "admin"
	own := token(c)
	v := call(t, s, own, "POST", "/v1/sessions", "signed", `{"project":"default","goal":"sales_ready"}`, 200)
	path := "/v1/sessions/" + v.ID
	call(t, s, token(claims("elsewhere")), "GET", path, "", "", 404)
	call(t, s, "fallback", "GET", path, "", "", 401)
	call(t, s, own, "POST", "/v1/studio/validate", "", `{"manifest":"{}"}`, 403)
	admin := token(claims("operator"))
	req, _ := http.NewRequest("POST", s.URL+"/v1/studio/validate", strings.NewReader(fmt.Sprintf(`{"manifest":%q}`, manifest)))
	req.Header.Set("Authorization", "Bearer "+admin)
	res, err := s.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("mapped admin: %d", res.StatusCode)
	}
	short := claims("owner")
	short["exp"] = time.Now().Add(3 * time.Second).Unix()
	streamToken := token(short)
	req, _ = http.NewRequest("GET", s.URL+path+"/events", nil)
	req.Header.Set("Authorization", "Bearer "+streamToken)
	client := &http.Client{Timeout: 6 * time.Second}
	res, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(res.Body)
	res.Body.Close()
	if err != nil || res.StatusCode != 200 || !strings.Contains(string(body), "event: session") {
		t.Fatalf("stream did not terminate at expiry: %d, %v", res.StatusCode, err)
	}
	call(t, s, streamToken, "GET", path, "", "", 401)
	if !json.Valid(manifest) {
		t.Fatal("test fixture must be JSON")
	}
}
