package server

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestParseTaskQueryReadsRetryable(t *testing.T) {
	request := httptest.NewRequest("GET", "/api/tasks?retryable=true&status=failed", nil)
	query, err := parseTaskQuery(request)
	if err != nil {
		t.Fatal(err)
	}
	if !query.Retryable {
		t.Fatalf("query = %+v, want retryable", query)
	}
	if len(query.Statuses) != 1 || query.Statuses[0] != "failed" {
		t.Fatalf("statuses = %v, want [failed]", query.Statuses)
	}
}

func TestParseTaskQueryRejectsInvalidRetryable(t *testing.T) {
	request := httptest.NewRequest("GET", "/api/tasks?retryable=maybe", nil)
	if _, err := parseTaskQuery(request); err == nil || !strings.Contains(err.Error(), "retryable") {
		t.Fatalf("err = %v, want a retryable validation error", err)
	}
}
