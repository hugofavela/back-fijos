package firebaseaccess

import (
	"context"
	"errors"
	"net"

	"firebase.google.com/go/v4/errorutils"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Only fixed labels cross the authentication boundary. SDK errors can include
// account identifiers, request URLs or credential details.
type verificationError struct {
	stage  string
	reason string
}

func (e *verificationError) Error() string { return e.stage + ": " + e.reason }

func verificationFailure(stage string, err error) error {
	return &verificationError{stage: stage, reason: verificationReason(err)}
}

func verificationReason(err error) string {
	var network net.Error
	switch {
	case errors.Is(err, context.Canceled), errorutils.IsCancelled(err):
		return "canceled"
	case errors.Is(err, context.DeadlineExceeded), errorutils.IsDeadlineExceeded(err):
		return "timeout"
	case errorutils.IsPermissionDenied(err):
		return "permission_denied"
	case errorutils.IsUnauthenticated(err):
		return "unauthenticated"
	case errorutils.IsResourceExhausted(err):
		return "resource_exhausted"
	case errorutils.IsUnavailable(err):
		return "unavailable"
	case errors.As(err, &network) && network.Timeout():
		return "timeout"
	}
	switch status.Code(err) {
	case codes.DeadlineExceeded:
		return "timeout"
	case codes.Unavailable:
		return "unavailable"
	case codes.PermissionDenied:
		return "permission_denied"
	case codes.Unauthenticated:
		return "unauthenticated"
	case codes.ResourceExhausted:
		return "resource_exhausted"
	case codes.Canceled:
		return "canceled"
	default:
		return status.Code(err).String()
	}
}

// VerificationDetails never returns provider text. Only transient failures
// may be retried, strictly before quota reservation and receipt processing.
func VerificationDetails(err error) (stage, reason string, retry bool) {
	var failure *verificationError
	if errors.As(err, &failure) {
		stage, reason = failure.stage, failure.reason
	} else {
		stage, reason = "firebase_token", verificationReason(err)
	}
	return stage, reason, reason == "timeout" || reason == "unavailable"
}
