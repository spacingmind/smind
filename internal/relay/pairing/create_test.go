package pairing

import "testing"

func TestValidateWebURL(t *testing.T) {
	for _, raw := range []string{DefaultWebURL, "https://self.example/path", "http://localhost:5173/", "http://127.0.0.1/", "http://[::1]/"} {
		if err := ValidateWebURL(raw); err != nil {
			t.Errorf("valid URL refused: %v", err)
		}
	}
	for _, raw := range []string{"", "http://example.com", "http://127.0.0.2/", "https://user:secret@example.com", "https://example.com?", "https://example.com?q=secret", "https://example.com#", "https://example.com#secret", "://secret"} {
		if err := ValidateWebURL(raw); err == nil {
			t.Error("unsafe URL accepted")
		}
	}
}
