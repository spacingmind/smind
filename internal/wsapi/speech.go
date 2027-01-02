package wsapi

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net"
	"net/http"
	"net/textproto"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/spacingmind/smind/internal/config"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/toolsets"
)

// Dictation: the prompt box records speech and the daemon sends it to the
// person's OpenAI-compatible transcription service. Every method is a person's:
// agents are refused. The recording stays in memory and nothing here logs it,
// the key, or the service's answers.

const (
	dictationSet = "dictation"
	// The "/" keeps the secret out of provider pruning, and ":" out of reach of
	// a plugin id.
	speechSecretID   = "smind:dictation/speech"
	speechSecretName = "apiKey"

	maxSpeechAudio     = 10 << 20
	maxSpeechResponse  = 1 << 20
	speechEnvelopeRoom = 4096
)

// speechTimeout is a variable for tests.
var speechTimeout = 60 * time.Second

// speechAudioExt maps the recording types browsers produce to the file name
// extension the service reads the format from.
var speechAudioExt = map[string]string{
	"audio/webm": "webm", "audio/ogg": "ogg", "audio/mp4": "m4a", "audio/x-m4a": "m4a",
	"audio/mpeg": "mp3", "audio/wav": "wav", "audio/x-wav": "wav", "audio/flac": "flac",
}

type speechStatus struct {
	Endpoint    string `json:"endpoint"`
	Model       string `json:"model"`
	Language    string `json:"language"`
	KeySet      bool   `json:"keySet"`
	Fingerprint string `json:"fingerprint,omitempty"`
	// MaxAudioBytes is the largest recording this connection can carry.
	MaxAudioBytes int `json:"maxAudioBytes"`
}

func registerSpeech(hs map[string]handlerFunc, db *store.Store) {
	hs["speech.status"] = handleSpeechStatus(db)
	hs["speech.configure"] = handleSpeechConfigure(db)
	hs["speech.transcribe"] = handleSpeechTranscribe(db)
}

func maxSpeechBytes(rc *requestContext) int {
	limit := RelayMaxMessage
	if rc != nil && rc.conn != nil && rc.conn.maxMessage > 0 {
		limit = rc.conn.maxMessage
	}
	return min(maxSpeechAudio, (limit-speechEnvelopeRoom)/4*3)
}

func readSpeechStatus(rc *requestContext, db *store.Store) (speechStatus, error) {
	cfg, err := config.Load()
	if err != nil {
		return speechStatus{}, errors.New("config.yaml could not be read; fix it and try again")
	}
	st := speechStatus{Endpoint: cfg.Dictation.Endpoint, Model: cfg.Dictation.Model, Language: cfg.Dictation.Language, MaxAudioBytes: maxSpeechBytes(rc)}
	key, ok, err := db.GetProviderSecret(speechSecretID, speechSecretName)
	if err != nil {
		return speechStatus{}, errors.New("the stored key could not be read")
	}
	if ok {
		st.KeySet, st.Fingerprint = true, store.SecretFingerprint(key)
	}
	return st, nil
}

func handleSpeechStatus(db *store.Store) handlerFunc {
	return func(_ context.Context, rc *requestContext, _ json.RawMessage) (any, error) {
		if rc == nil || rc.runScoped {
			return nil, forbidden("speech.status is not available to agents")
		}
		return readSpeechStatus(rc, db)
	}
}

// parseSpeechEndpoint accepts a plain http(s) base URL. Userinfo, query and
// fragment are refused so no credential can hide in a value that is shown back.
func parseSpeechEndpoint(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("the endpoint must be an http or https URL without a user name, query or fragment")
	}
	return u, nil
}

// handleSpeechConfigure is speech.configure {endpoint, model, language,
// apiKey?}. A missing apiKey keeps the stored one, "" removes it, and a change
// of host removes it so a key is never sent somewhere it was not typed for.
func handleSpeechConfigure(db *store.Store) handlerFunc {
	return func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		switch {
		case rc == nil || rc.runScoped:
			return nil, forbidden("speech.configure is not available to agents")
		case !rc.local || !rc.atMachine():
			return nil, forbidden("speech.configure needs a direct local (loopback) connection")
		}
		var p struct {
			Endpoint string  `json:"endpoint"`
			Model    string  `json:"model"`
			Language string  `json:"language"`
			APIKey   *string `json:"apiKey"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, &rpcCodeError{code: codeInvalid, msg: "speech.configure: invalid params"}
		}
		p.Endpoint = strings.TrimSpace(p.Endpoint)
		var host string
		if p.Endpoint != "" {
			u, err := parseSpeechEndpoint(p.Endpoint)
			if err != nil {
				return nil, &rpcCodeError{code: codeInvalid, msg: "speech.configure: " + err.Error()}
			}
			host = u.Scheme + "://" + u.Host
		}
		var key string
		if p.APIKey != nil {
			if key = strings.TrimSpace(*p.APIKey); key != "" {
				if err := validProviderSecretValue(key); err != nil {
					return nil, &rpcCodeError{code: codeInvalid, msg: "speech.configure: " + err.Error()}
				}
			}
		}

		configSetMu.Lock()
		defer configSetMu.Unlock()
		old, err := config.Load()
		if err != nil {
			return nil, &rpcCodeError{code: codeInvalid, msg: "speech.configure: config.yaml could not be read"}
		}
		moved := true
		if u, err := url.Parse(old.Dictation.Endpoint); err == nil && u.Scheme+"://"+u.Host == host {
			moved = false
		}
		// The key goes first: a failure after this leaves no key, never a key
		// paired with another host.
		switch {
		case key != "":
			err = db.SetProviderSecret(speechSecretID, speechSecretName, key)
		case p.APIKey != nil || (moved && old.Dictation.Endpoint != ""):
			err = db.ClearProviderSecret(speechSecretID, speechSecretName)
		}
		if err != nil {
			return nil, &rpcCodeError{code: codeInvalid, msg: "speech.configure: could not store the key"}
		}
		for _, kv := range [][2]string{{"dictation.endpoint", p.Endpoint}, {"dictation.model", strings.TrimSpace(p.Model)}, {"dictation.language", strings.TrimSpace(p.Language)}} {
			if kv[1] == "" {
				err = config.Unset(kv[0])
			} else {
				err = config.Set(kv[0], kv[1])
			}
			if err != nil {
				return nil, configErr("speech.configure", err)
			}
		}
		return readSpeechStatus(rc, db)
	}
}

// handleSpeechTranscribe is speech.transcribe {audio: base64, mimeType} ->
// {text}.
func handleSpeechTranscribe(db *store.Store) handlerFunc {
	return func(ctx context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		if rc == nil || rc.runScoped {
			return nil, forbidden("speech.transcribe is not available to agents")
		}
		if !toolsets.On(dictationSet) {
			return nil, forbidden("dictation is off; turn it on in Settings > Tools")
		}
		invalid := func(msg string) error {
			return &rpcCodeError{code: codeInvalid, msg: "speech.transcribe: " + msg}
		}
		var p struct {
			Audio    string `json:"audio"`
			MimeType string `json:"mimeType"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, invalid("invalid params")
		}
		limit := maxSpeechBytes(rc)
		if len(p.Audio) > base64.StdEncoding.EncodedLen(limit) {
			return nil, invalid("the recording is too long")
		}
		mediaType, _, err := mime.ParseMediaType(p.MimeType)
		ext := speechAudioExt[mediaType]
		if err != nil || ext == "" {
			return nil, invalid("unsupported audio type")
		}
		audio, err := base64.StdEncoding.DecodeString(p.Audio)
		if err != nil || len(audio) == 0 {
			return nil, invalid("the recording is empty or not base64")
		}
		cfg, err := config.Load()
		if err != nil {
			return nil, invalid("config.yaml could not be read")
		}
		if cfg.Dictation.Endpoint == "" {
			return nil, invalid("no transcription service yet; set its endpoint in Settings > Tools")
		}
		endpoint, err := parseSpeechEndpoint(cfg.Dictation.Endpoint)
		if err != nil {
			return nil, invalid(err.Error())
		}
		key, _, err := db.GetProviderSecret(speechSecretID, speechSecretName)
		if err != nil {
			return nil, invalid("the stored key could not be read")
		}
		text, err := transcribe(ctx, endpoint, cfg.Dictation, key, audio, mediaType, ext)
		if err != nil {
			return nil, invalid(err.Error())
		}
		return map[string]string{"text": text}, nil
	}
}

// transcribe posts the recording. Its errors carry fixed words and the status
// code only: a transport error holds the URL and an answer may echo the key.
func transcribe(ctx context.Context, endpoint *url.URL, cfg config.DictationConfig, key string, audio []byte, mediaType, ext string) (string, error) {
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	header := textproto.MIMEHeader{}
	header.Set("Content-Disposition", `form-data; name="file"; filename="dictation.`+ext+`"`)
	header.Set("Content-Type", mediaType)
	part, err := form.CreatePart(header)
	if err != nil {
		return "", errors.New("could not build the request")
	}
	_, _ = part.Write(audio)
	for _, f := range [][2]string{{"model", cfg.Model}, {"language", cfg.Language}, {"response_format", "json"}} {
		if f[1] != "" {
			_ = form.WriteField(f[0], f[1])
		}
	}
	_ = form.Close()

	target := *endpoint
	if !strings.HasSuffix(strings.TrimRight(target.Path, "/"), "/audio/transcriptions") {
		target = *endpoint.JoinPath("audio", "transcriptions")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target.String(), &body)
	if err != nil {
		return "", errors.New("could not build the request")
	}
	req.Header.Set("Content-Type", form.FormDataContentType())
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	errRedirect := errors.New("redirect")
	client := &http.Client{Timeout: speechTimeout, CheckRedirect: func(next *http.Request, via []*http.Request) error {
		if next.URL.Scheme != via[0].URL.Scheme || next.URL.Host != via[0].URL.Host || len(via) > 3 {
			return errRedirect
		}
		return nil
	}}
	res, err := client.Do(req)
	if err != nil {
		var netErr net.Error
		switch {
		case errors.Is(err, errRedirect):
			return "", errors.New("the transcription service redirected to another address, which is refused")
		case errors.As(err, &netErr) && netErr.Timeout():
			return "", errors.New("the transcription service took too long")
		}
		return "", errors.New("could not reach the transcription service")
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		return "", errors.New("the transcription service answered HTTP " + strconv.Itoa(res.StatusCode))
	}
	var out struct {
		Text *string `json:"text"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, maxSpeechResponse)).Decode(&out); err != nil || out.Text == nil {
		return "", errors.New("the transcription service did not answer with text")
	}
	return strings.TrimSpace(*out.Text), nil
}
