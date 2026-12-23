// Package client implements the Kugou Lite gateway transport, signature,
// envelope cryptography and device identity of the music module.
package client

import "fmt"

// APIErrorKind is a stable contract used by callers to decide on user-facing
// messages and retry semantics. Message is human-readable and must never carry
// tokens, authorization strings or cabinet credentials.
type APIErrorKind string

const (
	KindInput                        APIErrorKind = "input"
	KindBusiness                     APIErrorKind = "business"
	KindDecode                       APIErrorKind = "decode"
	KindAuthentication               APIErrorKind = "authentication"
	KindHTTP                         APIErrorKind = "http"
	KindEncoding                     APIErrorKind = "encoding"
	KindUnsupported                  APIErrorKind = "unsupported"
	KindLimit                        APIErrorKind = "limit"
	KindDeviceRegistrationUnassigned APIErrorKind = "device_registration_unassigned"
	KindDeviceRegistrationDecrypt    APIErrorKind = "device_registration_decrypt"
)

// APIError is the unified error type of the music API.
type APIError struct {
	Kind    APIErrorKind
	Message string
	Code    *int // server error_code, only set for business/authentication errors
}

func (e *APIError) Error() string {
	if e.Code != nil {
		return fmt.Sprintf("KugouApiException(%s/%d): %s", e.Kind, *e.Code, e.Message)
	}
	return fmt.Sprintf("KugouApiException(%s): %s", e.Kind, e.Message)
}

// NewAPIError constructs an error without a server code.
func NewAPIError(kind APIErrorKind, message string) *APIError {
	return &APIError{Kind: kind, Message: message}
}

// NewAPIErrorWithCode constructs an error carrying a server business code.
func NewAPIErrorWithCode(kind APIErrorKind, message string, code int) *APIError {
	return &APIError{Kind: kind, Message: message, Code: &code}
}

// AsAPIError reports whether err is an *APIError and returns it.
func AsAPIError(err error) (*APIError, bool) {
	if err == nil {
		return nil, false
	}
	apiErr, ok := err.(*APIError)
	return apiErr, ok
}
