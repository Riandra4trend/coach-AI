package apperr

import (
	"errors"
	"net/http"
)

type Kind string

const (
	KindValidation       Kind = "validation"
	KindUnauthorized     Kind = "unauthorized"
	KindForbidden        Kind = "forbidden"
	KindNotFound         Kind = "not_found"
	KindMethodNotAllowed Kind = "method_not_allowed"
	KindConflict         Kind = "conflict"
	KindTooLarge         Kind = "too_large"
	KindUnsupported      Kind = "unsupported_media_type"
	KindRateLimited      Kind = "rate_limited"
	KindCanceled         Kind = "canceled"
	KindInternal         Kind = "internal"
	KindUpstream         Kind = "upstream"
	KindUnavailable      Kind = "unavailable"
	KindTimeout          Kind = "timeout"
)

const StatusClientClosed = 499

var kindStatus = map[Kind]int{
	KindValidation:       http.StatusBadRequest,
	KindUnauthorized:     http.StatusUnauthorized,
	KindForbidden:        http.StatusForbidden,
	KindNotFound:         http.StatusNotFound,
	KindMethodNotAllowed: http.StatusMethodNotAllowed,
	KindConflict:         http.StatusConflict,
	KindTooLarge:         http.StatusRequestEntityTooLarge,
	KindUnsupported:      http.StatusUnsupportedMediaType,
	KindRateLimited:      http.StatusTooManyRequests,
	KindCanceled:         StatusClientClosed,
	KindInternal:         http.StatusInternalServerError,
	KindUpstream:         http.StatusBadGateway,
	KindUnavailable:      http.StatusServiceUnavailable,
	KindTimeout:          http.StatusGatewayTimeout,
}

var statusKind = map[int]Kind{
	http.StatusBadRequest:            KindValidation,
	http.StatusUnauthorized:          KindUnauthorized,
	http.StatusForbidden:             KindForbidden,
	http.StatusNotFound:              KindNotFound,
	http.StatusMethodNotAllowed:      KindMethodNotAllowed,
	http.StatusConflict:              KindConflict,
	http.StatusRequestEntityTooLarge: KindTooLarge,
	http.StatusUnsupportedMediaType:  KindUnsupported,
	http.StatusUnprocessableEntity:   KindValidation,
	http.StatusTooManyRequests:       KindRateLimited,
	StatusClientClosed:               KindCanceled,
	http.StatusInternalServerError:   KindInternal,
	http.StatusBadGateway:            KindUpstream,
	http.StatusServiceUnavailable:    KindUnavailable,
	http.StatusGatewayTimeout:        KindTimeout,
}

type Error struct {
	Kind    Kind
	Code    string
	Message string
	Field   string
	Cause   error
	status  int
}

func New(kind Kind, message string) *Error {
	return &Error{Kind: kind, Code: string(kind), Message: message}
}

func Coded(kind Kind, code, message string) *Error {
	return &Error{Kind: kind, Code: code, Message: message}
}

func Wrap(kind Kind, message string, cause error) *Error {
	return &Error{Kind: kind, Code: string(kind), Message: message, Cause: cause}
}

func WrapCoded(kind Kind, code, message string, cause error) *Error {
	return &Error{Kind: kind, Code: code, Message: message, Cause: cause}
}

func Invalid(field, message string) *Error {
	return &Error{Kind: KindValidation, Code: string(KindValidation), Message: message, Field: field}
}

func FromStatus(status int, message string) *Error {
	kind, known := statusKind[status]
	if !known {
		kind = fallbackKind(status)
	}
	return &Error{Kind: kind, Code: string(kind), Message: message, status: status}
}

func (e *Error) Error() string {
	if e.Cause == nil {
		return e.Message
	}
	return e.Message + ": " + e.Cause.Error()
}

func (e *Error) Unwrap() error { return e.Cause }

func (e *Error) Status() int {
	if e.status != 0 {
		return e.status
	}
	if status, known := kindStatus[e.Kind]; known {
		return status
	}
	return http.StatusInternalServerError
}

func (e *Error) WithStatus(status int) *Error {
	clone := *e
	clone.status = status
	return &clone
}

func As(err error) (*Error, bool) {
	var target *Error
	if errors.As(err, &target) {
		return target, true
	}
	return nil, false
}

func KindOf(err error) Kind {
	if target, ok := As(err); ok {
		return target.Kind
	}
	return ""
}

func MessageOf(err error, fallback string) string {
	if target, ok := As(err); ok {
		return target.Message
	}
	return fallback
}

func fallbackKind(status int) Kind {
	if status >= http.StatusInternalServerError {
		return KindInternal
	}
	return KindValidation
}
