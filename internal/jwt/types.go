package jwt

import (
	"time"

	"github.com/weeb-vip/auth/internal/keypair"
)

type tokenizer struct {
	signingKey keypair.RotatingSigningKey
}

type Claims struct {
	Subject      *string
	TTL          *time.Duration
	Purpose      *string
	RefreshToken *string
	// Roles are lowercase role names, emitted as the "roles" claim (a JSON
	// array). The claim is omitted when empty.
	Roles []string
}

type Tokenizer interface {
	Tokenize(claims Claims) (string, error)
	GetClaims(token string) (*Claims, error)
}
