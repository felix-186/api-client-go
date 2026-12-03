package api_client_go

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	responseerrors "github.com/felix-186/errors"
)

func TestRESTFailurePreservesDatabaseClassification(t *testing.T) {
	resp := &http.Response{
		StatusCode: http.StatusServiceUnavailable,
		Body:       io.NopCloser(strings.NewReader("{\"code\":100030001,\"message\":\"unavailable\",\"data\":{\"reason\":\"DB_UNAVAILABLE\",\"retryable\":true}}")),
	}
	var decoded *responseerrors.ResponseError
	if err := parseFailedRestResponse(resp); !errors.As(err, &decoded) || decoded.Code != 100030001 ||
		decoded.StatusCode != http.StatusServiceUnavailable || decoded.Data.(map[string]interface{})["retryable"] != true {
		t.Fatalf("lost structured error fields: %v", err)
	}
}
