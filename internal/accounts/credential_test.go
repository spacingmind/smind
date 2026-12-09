package accounts

import (
	"encoding/json"
	"testing"
)

func TestCredentialRoundTrip(t *testing.T) {
	t.Parallel()

	want := APIKeyCredential{Key: "sk-test-123", BaseURL: "https://api.example.com"}
	data, err := json.Marshal(want)
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}
	var got APIKeyCredential
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("Unmarshal() error = %v", err)
	}
	if got != want {
		t.Errorf("round trip = %+v, want %+v", got, want)
	}
}
