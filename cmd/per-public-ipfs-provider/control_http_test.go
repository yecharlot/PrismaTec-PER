package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestProviderControlHealth(t *testing.T) {
	handler := newProviderControlHandler("peer-test", "bafy-test")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/health", nil))
	if response.Code != http.StatusOK || response.Body.String() != "ok\n" {
		t.Fatalf("unexpected health response: code=%d body=%q", response.Code, response.Body.String())
	}
}

func TestProviderControlStatus(t *testing.T) {
	handler := newProviderControlHandler("peer-test", "bafy-test")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/status", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("unexpected status code: %d", response.Code)
	}
	var got providerControlStatus
	if err := json.Unmarshal(response.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode status: %v", err)
	}
	if got.Status != "started" || got.PeerID != "peer-test" || got.ContentCID != "bafy-test" {
		t.Fatalf("unexpected provider status: %+v", got)
	}
}

func TestProviderControlRejectsMutationMethods(t *testing.T) {
	handler := newProviderControlHandler("peer-test", "bafy-test")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/status", nil))
	if response.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected method not allowed, got %d", response.Code)
	}
}
