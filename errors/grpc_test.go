package errors

import (
	"context"
	"database/sql/driver"
	"fmt"
	"strings"
	"testing"

	base "github.com/felix-186/errors"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestGRPCStructuredErrorRoundTrip(t *testing.T) {
	for _, httpStatus := range []int{400, 401, 403, 404, 408, 409, 422, 429, 500, 503, 504} {
		t.Run(fmt.Sprint(httpStatus), func(t *testing.T) {
			original := &base.ResponseError{StatusCode: httpStatus, Code: 120010003, Message: "name occupied", Field: "name", Data: map[string]interface{}{"name": "camera"}}
			wire := ToGRPC(fmt.Errorf("wrapped: %w", original))
			var decoded *base.ResponseError
			if !base.As(FromGRPC(wire), &decoded) || decoded.StatusCode != httpStatus || decoded.Code != original.Code || decoded.Field != "name" || decoded.Message != original.Message {
				t.Fatalf("lost business fields: %v", FromGRPC(wire))
			}
			if decoded.Data.(map[string]interface{})["name"] != "camera" {
				t.Fatal("lost template data")
			}
			if original.ERR != nil || original.Message != "name occupied" {
				t.Fatal("mutated source")
			}
		})
	}
}

func TestGRPCNativeAndUnknownErrors(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want codes.Code
	}{
		{status.Error(codes.Unavailable, "offline"), codes.Unavailable},
		{status.Error(codes.PermissionDenied, "denied"), codes.PermissionDenied},
		{context.Canceled, codes.Canceled}, {context.DeadlineExceeded, codes.DeadlineExceeded},
		{fmt.Errorf("database failed"), codes.Unknown},
	} {
		wire := ToGRPC(tc.err)
		if got := status.Code(wire); got != tc.want {
			t.Fatalf("got %v, want %v", got, tc.want)
		}
		if FromGRPC(wire) != wire {
			t.Fatal("plain status incorrectly decoded")
		}
	}
	if ToGRPC(nil) != nil || FromGRPC(nil) != nil {
		t.Fatal("nil changed")
	}
}

func TestGRPCClassifiedDatabaseFailureFromLocalProvider(t *testing.T) {
	for _, tc := range []struct {
		reason    string
		status    int
		code      codes.Code
		retryable bool
	}{
		{"DB_UNAVAILABLE", 503, codes.Unavailable, true},
		{"DB_CONFLICT", 409, codes.AlreadyExists, false},
		{"DB_OPERATION_FAILED", 400, codes.InvalidArgument, false},
	} {
		t.Run(tc.reason, func(t *testing.T) {
			original := &base.ResponseError{
				StatusCode: 400, Code: 100030001, ERR: driver.ErrBadConn,
				Data: map[string]interface{}{"reason": tc.reason, "retryable": tc.retryable},
			}
			wire := ToGRPC(original)
			var decoded *base.ResponseError
			if status.Code(wire) != tc.code || strings.Contains(wire.Error(), driver.ErrBadConn.Error()) ||
				!base.As(FromGRPC(wire), &decoded) || decoded.StatusCode != tc.status || decoded.Code != original.Code ||
				decoded.Data.(map[string]interface{})["reason"] != tc.reason || original.StatusCode != 400 {
				t.Fatalf("database error was not normalized or the original was mutated: %v, %+v", wire, decoded)
			}
		})
	}
}
