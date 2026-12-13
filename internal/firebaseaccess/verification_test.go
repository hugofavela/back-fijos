package firebaseaccess

import (
	"context"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestVerificationFailure(t *testing.T) {
	for _, tc := range []struct {
		stage  string
		err    error
		reason string
		retry  bool
	}{
		{"firestore_key_read", status.Error(codes.Unavailable, "private data"), "unavailable", true},
		{"firebase_user_lookup", context.DeadlineExceeded, "timeout", true},
		{"firestore_key_usage", status.Error(codes.PermissionDenied, "private data"), "permission_denied", false},
		{"firestore_key_decode", status.Error(codes.InvalidArgument, "private data"), "InvalidArgument", false},
		{"firestore_key_read", status.Error(codes.ResourceExhausted, "private data"), "resource_exhausted", false},
		{"firebase_user_lookup", context.Canceled, "canceled", false},
	} {
		err := verificationFailure(tc.stage, tc.err)
		stage, reason, retry := VerificationDetails(err)
		if stage != tc.stage || reason != tc.reason || retry != tc.retry || strings.Contains(err.Error(), "private data") {
			t.Errorf("stage=%s reason=%s retry=%t", stage, reason, retry)
		}
	}
}
