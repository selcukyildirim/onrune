package api

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// AccessTokens verifies an operator-managed, dedicated access-token issuer.
// JWT tenant, user and role claims never determine Onrune authorization.
type AccessTokens struct {
	parser   *jwt.Parser
	keys     map[string]ed25519.PublicKey
	subjects map[string]Identity
	audience string
}

const maxAccessTTL = 15 * time.Minute
const maxBearerSize = 4096

func LoadAccessTokens(in io.Reader) (*AccessTokens, error) {
	const configLimit = 1 << 20
	var cfg struct {
		Issuer   string              `json:"issuer"`
		Audience string              `json:"audience"`
		Keys     map[string]string   `json:"keys"`
		Subjects map[string]Identity `json:"subjects"`
	}
	invalid := errors.New("invalid access token configuration")
	data, err := io.ReadAll(io.LimitReader(in, configLimit+1))
	if err != nil || len(data) > configLimit {
		return nil, invalid
	}
	d := json.NewDecoder(strings.NewReader(string(data)))
	d.DisallowUnknownFields()
	if d.Decode(&cfg) != nil || d.Decode(new(any)) != io.EOF ||
		!label(cfg.Issuer) || !label(cfg.Audience) || len(cfg.Keys) == 0 || len(cfg.Subjects) == 0 {
		return nil, invalid
	}
	keys := make(map[string]ed25519.PublicKey, len(cfg.Keys))
	for kid, encoded := range cfg.Keys {
		k, err := base64.RawURLEncoding.Strict().DecodeString(encoded)
		if err != nil || len(k) != ed25519.PublicKeySize || !safeID.MatchString(kid) {
			return nil, invalid
		}
		keys[kid] = ed25519.PublicKey(k)
	}
	seen := map[[2]string]bool{}
	for subject, id := range cfg.Subjects {
		pair := [2]string{id.Tenant, id.User}
		if !label(subject) || !safeID.MatchString(id.Tenant) || !safeID.MatchString(id.User) || seen[pair] {
			return nil, invalid
		}
		seen[pair] = true
	}
	p := jwt.NewParser(jwt.WithValidMethods([]string{"EdDSA"}), jwt.WithStrictDecoding(),
		jwt.WithIssuer(cfg.Issuer), jwt.WithAudience(cfg.Audience), jwt.WithExpirationRequired(), jwt.WithIssuedAt())
	return &AccessTokens{parser: p, keys: keys, subjects: cfg.Subjects, audience: cfg.Audience}, nil
}

func label(s string) bool {
	return s != "" && len(s) <= 256 && !strings.ContainsAny(s, " \t\r\n\x00")
}

func (a *AccessTokens) verify(raw string) (Identity, time.Time) {
	var c jwt.RegisteredClaims
	t, err := a.parser.ParseWithClaims(raw, &c, func(t *jwt.Token) (any, error) {
		kid, _ := t.Header["kid"].(string)
		k, ok := a.keys[kid]
		// No remote key lookup, critical extensions, or unrecognized header parameters.
		if !ok || t.Header["typ"] != "at+jwt" || len(t.Header) != 3 {
			return nil, errors.New("invalid access token header")
		}
		return k, nil
	})
	if err != nil || !t.Valid || c.IssuedAt == nil || c.ExpiresAt == nil ||
		len(c.Audience) != 1 || c.Audience[0] != a.audience ||
		!c.ExpiresAt.After(c.IssuedAt.Time) || c.ExpiresAt.Sub(c.IssuedAt.Time) > maxAccessTTL {
		return Identity{}, time.Time{}
	}
	return a.subjects[c.Subject], c.ExpiresAt.Time
}
