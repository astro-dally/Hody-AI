// Package voice implements speech-to-text, voice activity detection,
// cluster-aware transcript correction, spoken diagnosis summaries, and
// text-to-speech for Hody AI.
//
// Security invariants:
//   - Every transcribed query passes through gateway.Gateway.ProcessQuery before
//     reaching any LLM prompt.
//   - Every spoken summary passes through gateway.Gateway.RedactText before TTS
//     synthesis so secrets are never spoken aloud.
//   - API keys are read from environment variables only and never logged.
package voice

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

// Provider names accepted by CLI flags and configuration.
const (
	ProviderSarvam  = "sarvam"
	ProviderWhisper = "whisper"
	ProviderPiper   = "piper"
)

// DefaultLocalURL is the default endpoint for the faster-whisper + Piper sidecar.
const DefaultLocalURL = "http://127.0.0.1:8177"

// Word represents a single recognized token with optional timestamps (seconds).
type Word struct {
	Text  string  `json:"text"`
	Start float64 `json:"start"`
	End   float64 `json:"end"`
}

// Transcript is returned by SpeechToText providers.
type Transcript struct {
	Text       string  `json:"text"`
	Corrected  string  `json:"corrected,omitempty"`
	Language   string  `json:"language,omitempty"`
	RequestID  string  `json:"request_id,omitempty"`
	Words      []Word  `json:"words,omitempty"`
	Confidence float64 `json:"confidence,omitempty"`
}

// SpeechToText transcribes audio into text.
type SpeechToText interface {
	Transcribe(ctx context.Context, audio io.Reader, lang string) (Transcript, error)
}

// HintableSTT is optionally implemented by STT providers that accept domain
// vocabulary hints (such as Sarvam saaras:v4 keyterms or Whisper initial_prompt).
type HintableSTT interface {
	SpeechToText
	TranscribeWithHints(ctx context.Context, audio io.Reader, lang string, hints []string) (Transcript, error)
}

// TextToSpeech synthesizes spoken WAV audio from text.
type TextToSpeech interface {
	Synthesize(ctx context.Context, text string, lang string) (io.Reader, error)
}

// Config configures voice providers.
type Config struct {
	STTProvider  string // "sarvam" or "whisper"
	TTSProvider  string // "sarvam" or "piper"
	Language     string // BCP-47 e.g. "en-IN", "hi-IN", "ta-IN"
	SarvamAPIKey string // read from SARVAM_API_KEY
	LocalURL     string // local sidecar URL (default DefaultLocalURL)
}

// ConfigFromEnv populates defaults from environment variables without mutating
// any explicitly provided fields.
func ConfigFromEnv(cfg Config) Config {
	if cfg.SarvamAPIKey == "" {
		cfg.SarvamAPIKey = os.Getenv("SARVAM_API_KEY")
	}
	if cfg.LocalURL == "" {
		if u := os.Getenv("HODY_VOICE_LOCAL_URL"); u != "" {
			cfg.LocalURL = u
		} else {
			cfg.LocalURL = DefaultLocalURL
		}
	}
	if cfg.STTProvider == "" {
		if cfg.SarvamAPIKey != "" {
			cfg.STTProvider = ProviderSarvam
		} else {
			cfg.STTProvider = ProviderWhisper
		}
	}
	if cfg.TTSProvider == "" {
		if cfg.SarvamAPIKey != "" {
			cfg.TTSProvider = ProviderSarvam
		} else {
			cfg.TTSProvider = ProviderPiper
		}
	}
	if cfg.Language == "" {
		cfg.Language = "en-IN"
	}
	return cfg
}

// NewProviders constructs the configured STT and TTS providers.
func NewProviders(cfg Config) (SpeechToText, TextToSpeech, error) {
	cfg = ConfigFromEnv(cfg)
	var stt SpeechToText
	var tts TextToSpeech

	var sarvam *SarvamClient
	getSarvam := func() (*SarvamClient, error) {
		if sarvam != nil {
			return sarvam, nil
		}
		if strings.TrimSpace(cfg.SarvamAPIKey) == "" {
			return nil, errors.New("SARVAM_API_KEY is not set (use --stt=whisper --tts=piper for local mode)")
		}
		sarvam = NewSarvamClient(cfg.SarvamAPIKey)
		return sarvam, nil
	}

	var local *LocalClient
	getLocal := func() *LocalClient {
		if local == nil {
			local = NewLocalClient(cfg.LocalURL)
		}
		return local
	}

	switch strings.ToLower(strings.TrimSpace(cfg.STTProvider)) {
	case ProviderSarvam:
		c, err := getSarvam()
		if err != nil {
			return nil, nil, err
		}
		stt = c
	case ProviderWhisper, "local":
		stt = getLocal()
	default:
		return nil, nil, fmt.Errorf("unknown STT provider %q (want sarvam or whisper)", cfg.STTProvider)
	}

	switch strings.ToLower(strings.TrimSpace(cfg.TTSProvider)) {
	case ProviderSarvam:
		c, err := getSarvam()
		if err != nil {
			return nil, nil, err
		}
		tts = c
	case ProviderPiper, "local":
		tts = getLocal()
	default:
		return nil, nil, fmt.Errorf("unknown TTS provider %q (want sarvam or piper)", cfg.TTSProvider)
	}

	return stt, tts, nil
}

// NormalizeLanguage maps common language aliases to BCP-47 tags used by
// Sarvam and the local sidecar. Empty input stays empty.
func NormalizeLanguage(lang string) string {
	l := strings.TrimSpace(strings.ToLower(lang))
	switch l {
	case "":
		return ""
	case "en", "en-in", "en_in", "english":
		return "en-IN"
	case "en-us", "en_us":
		return "en-US"
	case "hi", "hi-in", "hi_in", "hindi":
		return "hi-IN"
	case "ta", "ta-in", "ta_in", "tamil":
		return "ta-IN"
	case "unknown", "auto":
		return "unknown"
	default:
		return lang
	}
}
