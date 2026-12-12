package account

import "github.com/weeb-vip/auth/internal/entities"

// Error codes returned to API clients in the "code" extension.
const (
	ErrCodeAccountDisabled = "ACCOUNT_DISABLED"
	ErrCodeNotFound        = "NOT_FOUND"
	ErrCodeInvalidRole     = "INVALID_ROLE"
	ErrCodeSelfLockout     = "SELF_LOCKOUT"
	ErrCodeInternal        = "INTERNAL_ERROR"
)

func newError(code, message string) *entities.ServiceError {
	return &entities.ServiceError{Code: code, Message: message}
}

// ErrAccountDisabled is returned when a disabled account tries to start or
// refresh a session.
func ErrAccountDisabled() *entities.ServiceError {
	return newError(ErrCodeAccountDisabled, "account is disabled")
}

func errNotFound() *entities.ServiceError {
	return newError(ErrCodeNotFound, "account not found")
}

func errInternal(err error) *entities.ServiceError {
	return newError(ErrCodeInternal, err.Error())
}
