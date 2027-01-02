package wsapi

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/config"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/testutil"
)

const speechTestKey = "sk-dictation-secret-1234"

func speechSetup(t *testing.T) *store.Store {
	t.Helper()
	t.Setenv("SMIND_HOME", t.TempDir())
	db, err := store.Open(filepath.Join(t.TempDir(), "smind.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func speechCall(h handlerFunc, rc *requestContext, params any) (any, error) {
	raw, _ := json.Marshal(params)
	return h(context.Background(), rc, raw)
}

func speechPerson() *requestContext {
	return &requestContext{conn: &conn{maxMessage: DirectMaxMessage}, local: true, channel: ChannelLoopback, strictLocal: true}
}

var speechClip = map[string]string{"audio": base64.StdEncoding.EncodeToString([]byte("opus-bytes")), "mimeType": "audio/webm;codecs=opus"}

func speechOn(t *testing.T, endpoint string) {
	t.Helper()
	for k, v := range map[string]string{"tools.dictation": "true", "dictation.endpoint": endpoint, "dictation.model": "whisper-1", "dictation.language": "vi"} {
		if err := config.Set(k, v); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSpeechRefusedWhenOffAndForAgents(t *testing.T) {
	db := speechSetup(t)
	h := handleSpeechTranscribe(db)
	if _, err := speechCall(h, speechPerson(), speechClip); err == nil || !strings.Contains(err.Error(), "dictation is off") {
		t.Fatalf("off: %v", err)
	}
	speechOn(t, "http://127.0.0.1:1/v1")
	agent := speechPerson()
	agent.runScoped = true
	for name, h := range map[string]handlerFunc{"transcribe": h, "status": handleSpeechStatus(db), "configure": handleSpeechConfigure(db)} {
		if _, err := speechCall(h, agent, speechClip); err == nil || !strings.Contains(err.Error(), "not available to agents") {
			t.Fatalf("agent %s: %v", name, err)
		}
	}
}

func TestSpeechRequestToService(t *testing.T) {
	testutil.Integration(t)
	db := speechSetup(t)
	var path, auth string
	fields := map[string]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, auth = r.URL.Path, r.Header.Get("Authorization")
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Error(err)
			return
		}
		for k, v := range r.MultipartForm.Value {
			fields[k] = v[0]
		}
		f, fh, err := r.FormFile("file")
		if err != nil {
			t.Error(err)
			return
		}
		b, _ := io.ReadAll(f)
		fields["file"] = fh.Filename + " " + string(b)
		_, _ = w.Write([]byte(`{"text":" xin chao "}`))
	}))
	defer srv.Close()
	speechOn(t, srv.URL+"/v1")

	res, err := speechCall(handleSpeechTranscribe(db), speechPerson(), speechClip)
	if err != nil {
		t.Fatal(err)
	}
	if got := res.(map[string]string)["text"]; got != "xin chao" {
		t.Fatalf("text = %q", got)
	}
	if path != "/v1/audio/transcriptions" || auth != "" {
		t.Fatalf("path %q auth %q", path, auth)
	}
	want := map[string]string{"model": "whisper-1", "language": "vi", "response_format": "json", "file": "dictation.webm opus-bytes"}
	for k, v := range want {
		if fields[k] != v {
			t.Errorf("%s = %q, want %q", k, fields[k], v)
		}
	}
	if err := db.SetProviderSecret(speechSecretID, speechSecretName, speechTestKey); err != nil {
		t.Fatal(err)
	}
	if _, err := speechCall(handleSpeechTranscribe(db), speechPerson(), speechClip); err != nil || auth != "Bearer "+speechTestKey {
		t.Fatalf("with key: %v, auth %q", err, auth)
	}
}

func TestSpeechErrorsDoNotLeakKeyOrFollowOtherHosts(t *testing.T) {
	testutil.Integration(t)
	db := speechSetup(t)
	reached := false
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
	defer other.Close()
	redirect := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if redirect {
			http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
			return
		}
		http.Error(w, "bad key "+r.Header.Get("Authorization"), http.StatusUnauthorized)
	}))
	defer srv.Close()
	speechOn(t, srv.URL)
	if err := db.SetProviderSecret(speechSecretID, speechSecretName, speechTestKey); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"HTTP 401", "redirected"} {
		_, err := speechCall(handleSpeechTranscribe(db), speechPerson(), speechClip)
		if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), speechTestKey) {
			t.Fatalf("want %q without the key, got %v", want, err)
		}
		redirect = true
	}
	if reached {
		t.Fatal("the recording followed a redirect to another host")
	}
}

func TestSpeechConfigureKeepsKeyWriteOnlyAndBoundToHost(t *testing.T) {
	db := speechSetup(t)
	configure := handleSpeechConfigure(db)
	res, err := speechCall(configure, speechPerson(), map[string]any{"endpoint": "http://127.0.0.1:8000/v1", "apiKey": speechTestKey})
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := json.Marshal(res); strings.Contains(string(b), speechTestKey) || !res.(speechStatus).KeySet {
		t.Fatalf("status = %s", b)
	}
	// Same host, no apiKey: kept. Another host: removed.
	res, err = speechCall(configure, speechPerson(), map[string]any{"endpoint": "http://127.0.0.1:8000/v2"})
	if err != nil || !res.(speechStatus).KeySet {
		t.Fatalf("same host: %v %+v", err, res)
	}
	res, err = speechCall(configure, speechPerson(), map[string]any{"endpoint": "https://elsewhere.example/v1"})
	if err != nil || res.(speechStatus).KeySet {
		t.Fatalf("moved host: %v %+v", err, res)
	}
	if _, err := speechCall(configure, speechPerson(), map[string]any{"endpoint": "http://u:p@x/v1"}); err == nil {
		t.Fatal("userinfo accepted")
	}
}
