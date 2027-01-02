package config

// DictationConfig names the speech-to-text service the prompt box sends
// recordings to (the "dictation" tool set). Its API key is not here: it is a
// write-only secret in smind.db.
type DictationConfig struct {
	// Endpoint is the base URL of an OpenAI-compatible service (e.g.
	// http://127.0.0.1:8000/v1). There is no default.
	Endpoint string `yaml:"endpoint"`
	Model    string `yaml:"model"`
	// Language is an optional ISO-639-1 hint, e.g. "en".
	Language string `yaml:"language"`
}

func init() {
	knownKeys["dictation.endpoint"] = keyInfo{kindString, "base URL of an OpenAI-compatible transcription service for dictation; no default"}
	knownKeys["dictation.model"] = keyInfo{kindString, "transcription model sent to dictation.endpoint"}
	knownKeys["dictation.language"] = keyInfo{kindString, "language hint for dictation, e.g. en"}
}
