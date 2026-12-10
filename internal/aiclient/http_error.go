package aiclient

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"unicode/utf8"
)

type ErrorKind string

const (
	ErrorAuthentication  ErrorKind = "authentication"
	ErrorPermission      ErrorKind = "permission"
	ErrorEndpointOrModel ErrorKind = "endpoint_or_model"
	ErrorQuota           ErrorKind = "quota"
	ErrorRateLimit       ErrorKind = "rate_limit"
	ErrorUnavailable     ErrorKind = "unavailable"
	ErrorInvalidRequest  ErrorKind = "invalid_request"
	ErrorProvider        ErrorKind = "provider"
)

// HTTPError preserves bounded provider classification after credential redaction.
type HTTPError struct {
	StatusCode int
	Code       string
	Kind       ErrorKind
	detail     string
}

func (err *HTTPError) Error() string {
	message := map[ErrorKind]string{
		ErrorAuthentication:  "AI authentication failed",
		ErrorPermission:      "AI permission denied for the endpoint or model",
		ErrorEndpointOrModel: "AI endpoint or model was not found",
		ErrorQuota:           "AI account quota or balance is exhausted",
		ErrorRateLimit:       "AI rate limit exceeded",
		ErrorUnavailable:     "AI service is temporarily unavailable",
		ErrorInvalidRequest:  "AI request parameters were rejected",
		ErrorProvider:        "AI provider returned an error",
	}[err.Kind]
	if err.StatusCode != 0 {
		message += fmt.Sprintf(" (HTTP %d)", err.StatusCode)
	}
	if err.detail != "" {
		message += ": " + err.detail
	}
	return message
}

func readHTTPError(response *http.Response) error {
	data, err := io.ReadAll(io.LimitReader(response.Body, (64<<10)+1))
	if err != nil {
		return fmt.Errorf("could not read AI error response: %w", err)
	}
	if len(data) > 64<<10 {
		data = nil
	}
	return providerHTTPError(response.StatusCode, data)
}

func providerHTTPError(status int, data []byte) *HTTPError {
	var envelope struct{ Error json.RawMessage }
	if json.Unmarshal(data, &envelope) == nil && len(envelope.Error) != 0 {
		data = envelope.Error
	}
	var parsed struct {
		Code                  json.RawMessage
		Type, Status, Message string
	}
	var code, detail string
	if json.Unmarshal(data, &parsed) == nil {
		detail = parsed.Message
		_ = json.Unmarshal(parsed.Code, &code)
		if status == 0 {
			var providerStatus int
			if json.Unmarshal(parsed.Code, &providerStatus) == nil && providerStatus >= 400 && providerStatus <= 599 {
				status = providerStatus
			}
		}
		if code == "" {
			code = parsed.Type
		}
		if code == "" {
			code = parsed.Status
		}
	} else {
		_ = json.Unmarshal(data, &detail)
	}
	if len(code) > 128 || strings.ContainsAny(code, "\r\n\x00") {
		code = ""
	}
	if len(detail) > 4096 {
		detail = detail[:4096]
		for !utf8.ValidString(detail) {
			detail = detail[:len(detail)-1]
		}
	}
	detail = strings.ReplaceAll(detail, "\x00", "")
	kind := ErrorProvider
	switch {
	case status == http.StatusUnauthorized:
		kind = ErrorAuthentication
	case status == http.StatusForbidden:
		kind = ErrorPermission
	case status == http.StatusNotFound:
		kind = ErrorEndpointOrModel
	case status == http.StatusTooManyRequests:
		kind = ErrorRateLimit
		lower := strings.ToLower(code + " " + detail)
		for _, word := range []string{"quota", "insufficient", "balance", "billing"} {
			if strings.Contains(lower, word) {
				kind = ErrorQuota
				break
			}
		}
	case status >= 500 && status <= 599:
		kind = ErrorUnavailable
	case status >= 400 && status <= 499:
		kind = ErrorInvalidRequest
	}
	return &HTTPError{StatusCode: status, Code: code, Kind: kind, detail: detail}
}
