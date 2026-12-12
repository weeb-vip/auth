package jwt_test

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/weeb-vip/auth/internal/jwt"
	"github.com/weeb-vip/auth/internal/keypair"
)

type mockSigningKeyStruct struct {
	key keypair.SigningKey
}

func (m mockSigningKeyStruct) Rotate() {}

func (m mockSigningKeyStruct) RotateInBackground(every time.Duration) { return }

func (m mockSigningKeyStruct) GetLatest() keypair.SigningKey {
	return m.key
}

func TestNew(t *testing.T) {
	keyPair, keyGenerateError := keypair.GenerateKeyPair()
	assert.NoError(t, keyGenerateError)
	t.Run("signed JWT", func(t *testing.T) {
		tokenizer := jwt.New(mockSigningKeyStruct{key: keypair.SigningKey{Key: keyPair.PrivateKey, ID: "key_id"}})
		token, err := tokenizer.Tokenize(jwt.Claims{
			Subject: getPointer("user_1"),
			TTL:     getPointer(time.Second * 15),
			Purpose: nil,
		})
		t.Run("has kid header", func(t *testing.T) {
			header := strings.Split(token, ".")[0]
			decoded, err := base64.StdEncoding.WithPadding(base64.NoPadding).DecodeString(header)
			assert.NoError(t, err)
			headerMap := map[string]interface{}{}
			err = json.Unmarshal(decoded, &headerMap)
			assert.Equal(t, "key_id", headerMap["kid"].(string))
			assert.NoError(t, err)
		})
		t.Run("has sub field", func(t *testing.T) {
			header := strings.Split(token, ".")[1]
			decoded, err := base64.StdEncoding.WithPadding(base64.NoPadding).DecodeString(header)
			assert.NoError(t, err)
			headerMap := map[string]interface{}{}
			err = json.Unmarshal(decoded, &headerMap)
			assert.Equal(t, "user_1", headerMap["sub"].(string))
			assert.NoError(t, err)
		})
		t.Run("does not have purpose field", func(t *testing.T) {
			header := strings.Split(token, ".")[1]
			decoded, err := base64.StdEncoding.WithPadding(base64.NoPadding).DecodeString(header)
			assert.NoError(t, err)
			headerMap := map[string]interface{}{}
			err = json.Unmarshal(decoded, &headerMap)
			assert.Nil(t, headerMap["purpose"])
			assert.NoError(t, err)
		})
		t.Run("has exp field", func(t *testing.T) {
			header := strings.Split(token, ".")[1]
			decoded, err := base64.StdEncoding.WithPadding(base64.NoPadding).DecodeString(header)
			assert.NoError(t, err)
			headerMap := map[string]interface{}{}
			err = json.Unmarshal(decoded, &headerMap)
			assert.Equal(t, time.Now().Add(15*time.Second).Unix(), int64(headerMap["exp"].(float64)))
			assert.NoError(t, err)
		})
		assert.NoError(t, err)
		assert.NotEmpty(t, token)
	})
}

func getPointer[T any](val T) *T {
	return &val
}

func decodePayload(t *testing.T, token string) map[string]interface{} {
	t.Helper()
	payload := strings.Split(token, ".")[1]
	decoded, err := base64.StdEncoding.WithPadding(base64.NoPadding).DecodeString(payload)
	assert.NoError(t, err)
	claims := map[string]interface{}{}
	assert.NoError(t, json.Unmarshal(decoded, &claims))

	return claims
}

func TestRolesClaim(t *testing.T) {
	keyPair, err := keypair.GenerateKeyPair()
	assert.NoError(t, err)
	tokenizer := jwt.New(mockSigningKeyStruct{key: keypair.SigningKey{Key: keyPair.PrivateKey, ID: "key_id"}})

	t.Run("roles are a JSON array when present", func(t *testing.T) {
		token, err := tokenizer.Tokenize(jwt.Claims{Subject: getPointer("user_1"), Roles: []string{"admin"}})
		assert.NoError(t, err)
		assert.Equal(t, []interface{}{"admin"}, decodePayload(t, token)["roles"])
	})

	t.Run("roles claim is omitted when there are none", func(t *testing.T) {
		for _, roles := range [][]string{nil, {}} {
			token, err := tokenizer.Tokenize(jwt.Claims{Subject: getPointer("user_1"), Roles: roles})
			assert.NoError(t, err)
			_, present := decodePayload(t, token)["roles"]
			assert.False(t, present)
		}
	})
}

func TestGetClaims(t *testing.T) {
	keyPair, err := keypair.GenerateKeyPair()
	assert.NoError(t, err)
	tokenizer := jwt.New(mockSigningKeyStruct{key: keypair.SigningKey{Key: keyPair.PrivateKey, ID: "key_id"}})
	// GetClaims verifies with the latest key, which must be the public half.
	verifier := jwt.New(mockSigningKeyStruct{key: keypair.SigningKey{Key: keyPair.PublicKey, ID: "key_id"}})

	t.Run("round-trips subject, purpose, refresh token and roles", func(t *testing.T) {
		token, err := tokenizer.Tokenize(jwt.Claims{
			Subject:      getPointer("user_1"),
			Purpose:      getPointer("EMAIL_VERIFICATION"),
			RefreshToken: getPointer("rt"),
			Roles:        []string{"admin"},
		})
		assert.NoError(t, err)

		claims, err := verifier.GetClaims(token)
		assert.NoError(t, err)
		assert.Equal(t, "user_1", *claims.Subject)
		assert.Equal(t, "EMAIL_VERIFICATION", *claims.Purpose)
		assert.Equal(t, "rt", *claims.RefreshToken)
		assert.Equal(t, []string{"admin"}, claims.Roles)
	})

	t.Run("missing optional claims parse as nil", func(t *testing.T) {
		token, err := tokenizer.Tokenize(jwt.Claims{Subject: getPointer("user_1")})
		assert.NoError(t, err)

		claims, err := verifier.GetClaims(token)
		assert.NoError(t, err)
		assert.Equal(t, "user_1", *claims.Subject)
		assert.Nil(t, claims.Purpose)
		assert.Nil(t, claims.RefreshToken)
		assert.Nil(t, claims.Roles)
	})

	t.Run("rejects an expired token", func(t *testing.T) {
		token, err := tokenizer.Tokenize(jwt.Claims{Subject: getPointer("user_1"), TTL: getPointer(-time.Minute)})
		assert.NoError(t, err)

		_, err = verifier.GetClaims(token)
		assert.Error(t, err)
	})

	t.Run("rejects garbage", func(t *testing.T) {
		_, err := verifier.GetClaims("not-a-token")
		assert.Error(t, err)
	})
}
