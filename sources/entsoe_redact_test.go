package sources

import (
	"strings"
	"testing"
)

func TestEntsoeGetRedactsTokenFromTransportError(t *testing.T) {
	s := NewEntsoeService("SECRET-TOKEN")
	// Nothing listens on port 1: the request fails in transport.
	_, err := s.Get("http://127.0.0.1:1/api?securityToken=SECRET-TOKEN&documentType=A44")
	if err == nil {
		t.Fatal("expected an error")
	}
	if strings.Contains(err.Error(), "SECRET-TOKEN") {
		t.Fatalf("token leaked: %v", err)
	}
	if !strings.Contains(err.Error(), "securityToken=REDACTED") {
		t.Fatalf("unexpected error text: %v", err)
	}
}
