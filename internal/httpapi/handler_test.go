package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/huwenjie/hwj-go-0227/internal/leave"
)

func TestQuotaAPIRejectsUnknownFieldsAndTrailingJSON(t *testing.T) {
	handler := New(leave.NewService(nil, nil))
	for _, body := range []string{
		`{"employee_id":"e1","leave_type":"annual","year":2031,"annual_limit_units":4,"initial_units":4,"monthly_units":0,"extra":true}`,
		`{"employee_id":"e1","leave_type":"annual","year":2031,"annual_limit_units":4,"initial_units":4,"monthly_units":0}{}`,
	} {
		request := httptest.NewRequest(http.MethodPost, "/v1/quotas", strings.NewReader(body))
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusBadRequest {
			t.Fatalf("body %q returned %d", body, response.Code)
		}
	}
}

func TestHealth(t *testing.T) {
	response := httptest.NewRecorder()
	New(leave.NewService(nil, nil)).ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if response.Code != http.StatusOK || response.Header().Get("Content-Type") != "application/json; charset=utf-8" {
		t.Fatalf("unexpected response: %d %q", response.Code, response.Body.String())
	}
}

func TestQuotaResponseIncludesAvailableUnits(t *testing.T) {
	handler := New(leave.NewService(nil, nil))
	request := httptest.NewRequest(http.MethodPost, "/v1/quotas", strings.NewReader(`{"employee_id":"e1","leave_type":"annual","year":2031,"annual_limit_units":8,"initial_units":6,"monthly_units":0}`))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusCreated {
		t.Fatalf("unexpected status: %d %s", response.Code, response.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["available_units"] != float64(6) {
		t.Fatalf("available_units missing or wrong: %#v", body)
	}
}
