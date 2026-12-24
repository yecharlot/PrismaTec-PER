package per

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNewAdminHandlerRequiresStrongTokenAndSnapshot(t *testing.T) {
	if _, err := NewAdminHandler("short", func(context.Context) (AdminStatus, error) { return AdminStatus{}, nil }); err == nil {
		t.Fatal("expected short token to be rejected")
	}
	if _, err := NewAdminHandler(strings.Repeat("x", 43), nil); err == nil {
		t.Fatal("expected nil snapshot to be rejected")
	}
}

func TestGenerateAdminToken(t *testing.T) {
	first, err := GenerateAdminToken()
	if err != nil {
		t.Fatal(err)
	}
	second, err := GenerateAdminToken()
	if err != nil {
		t.Fatal(err)
	}
	if len(first) < 43 || first == second {
		t.Fatal("token must be long and unpredictable")
	}
}

func TestAdminHandlerAuthenticationAndStatus(t *testing.T) {
	token := strings.Repeat("a", 43)
	want := AdminStatus{Identity: Identity{RootCID: "root-a", NodeID: "node-a", PeerID: "peer-a"}, Version: 3, HistoryLength: 3}
	handler, err := NewAdminHandler(token, func(context.Context) (AdminStatus, error) { return want, nil })
	if err != nil {
		t.Fatal(err)
	}

	unauthorized := httptest.NewRecorder()
	handler.ServeHTTP(unauthorized, httptest.NewRequest(http.MethodGet, "/api/v1/status", nil))
	if unauthorized.Code != http.StatusUnauthorized {
		t.Fatalf("got %d, want 401", unauthorized.Code)
	}

	request := httptest.NewRequest(http.MethodGet, "/api/v1/status", nil)
	request.Header.Set("Authorization", "Bearer "+token)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("got %d, want 200: %s", response.Code, response.Body.String())
	}
	var got AdminStatus
	if err := json.Unmarshal(response.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Identity != want.Identity || got.Version != want.Version || got.HistoryLength != want.HistoryLength {
		t.Fatalf("unexpected status: %#v", got)
	}
	if got.ObservedAt.IsZero() {
		t.Fatal("expected observation timestamp")
	}
	if response.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("expected no-store")
	}
}

func TestAdminHandlerIsReadOnlyAndServesDashboard(t *testing.T) {
	handler, err := NewAdminHandler(strings.Repeat("b", 43), func(context.Context) (AdminStatus, error) { return AdminStatus{}, nil })
	if err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete} {
		req := httptest.NewRequest(method, "/", nil)
		req.Header.Set("Authorization", "Bearer "+strings.Repeat("b", 43))
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("%s: got %d", method, rec.Code)
		}
	}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer "+strings.Repeat("b", 43))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "PrismaTec PER") {
		t.Fatalf("dashboard not served: %d", rec.Code)
	}
}

func TestAdminHandlerSnapshotFailure(t *testing.T) {
	handler, err := NewAdminHandler(strings.Repeat("c", 43), func(context.Context) (AdminStatus, error) { return AdminStatus{}, context.Canceled })
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/status", nil)
	req.Header.Set("Authorization", "Bearer "+strings.Repeat("c", 43))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("got %d, want 503", rec.Code)
	}
}

func TestAdminDashboardShellLoadsWithoutBearerToken(t *testing.T) {
	handler, err := NewAdminHandler(strings.Repeat("d", 43), func(context.Context) (AdminStatus, error) {
		return AdminStatus{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	page := httptest.NewRecorder()
	handler.ServeHTTP(page, httptest.NewRequest(http.MethodGet, "/", nil))
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), "Token administrativo") {
		t.Fatalf("dashboard shell should load without an Authorization header: %d", page.Code)
	}

	api := httptest.NewRecorder()
	handler.ServeHTTP(api, httptest.NewRequest(http.MethodGet, "/api/v1/status", nil))
	if api.Code != http.StatusUnauthorized {
		t.Fatalf("status API without token: got %d, want 401", api.Code)
	}
}
