package voice

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"time"
)

// LocalClient talks to the local faster-whisper + Piper HTTP sidecar
// (scripts/voice-sidecar.py) so voice mode runs completely offline with no API key.
type LocalClient struct {
	baseURL string
	http    *http.Client
}

// NewLocalClient creates a client for the local voice sidecar.
func NewLocalClient(baseURL string) *LocalClient {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = DefaultLocalURL
	}
	return &LocalClient{
		baseURL: strings.TrimRight(baseURL, "/"),
		http:    &http.Client{Timeout: 60 * time.Second},
	}
}

type localSTTResponse struct {
	Transcript string `json:"transcript"`
	Language   string `json:"language"`
	Words      []Word `json:"words,omitempty"`
}

// Transcribe sends audio to POST <baseURL>/stt (faster-whisper).
func (c *LocalClient) Transcribe(ctx context.Context, audio io.Reader, lang string) (Transcript, error) {
	return c.TranscribeWithHints(ctx, audio, lang, nil)
}

// TranscribeWithHints sends audio and a vocabulary initial_prompt to POST <baseURL>/stt.
func (c *LocalClient) TranscribeWithHints(ctx context.Context, audio io.Reader, lang string, hints []string) (Transcript, error) {
	audioBytes, err := io.ReadAll(io.LimitReader(audio, 25<<20))
	if err != nil {
		return Transcript{}, fmt.Errorf("local stt: reading audio: %w", err)
	}
	if len(audioBytes) == 0 {
		return Transcript{}, errors.New("local stt: audio is empty")
	}

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("file", "query.wav")
	if err != nil {
		return Transcript{}, err
	}
	if _, err := fw.Write(audioBytes); err != nil {
		return Transcript{}, err
	}
	if l := whisperLang(lang); l != "" {
		_ = mw.WriteField("language", l)
	}
	if len(hints) > 0 {
		prompt := strings.Join(formatSarvamKeyterms(hints), ", ")
		_ = mw.WriteField("initial_prompt", prompt)
	}
	if err := mw.Close(); err != nil {
		return Transcript{}, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/stt", &body)
	if err != nil {
		return Transcript{}, err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())

	resp, err := c.http.Do(req)
	if err != nil {
		return Transcript{}, fmt.Errorf("local stt sidecar unreachable at %s (start scripts/voice-sidecar.py): %w", c.baseURL, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return Transcript{}, err
	}
	if resp.StatusCode != http.StatusOK {
		return Transcript{}, fmt.Errorf("local stt returned HTTP %d: %.200s", resp.StatusCode, data)
	}
	var sr localSTTResponse
	if err := json.Unmarshal(data, &sr); err != nil {
		return Transcript{}, fmt.Errorf("local stt decode failed: %w", err)
	}
	return Transcript{
		Text:     strings.TrimSpace(sr.Transcript),
		Language: sr.Language,
		Words:    sr.Words,
	}, nil
}

// Synthesize calls POST <baseURL>/tts (Piper) and returns WAV audio.
func (c *LocalClient) Synthesize(ctx context.Context, text string, lang string) (io.Reader, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, errors.New("local tts: text is empty")
	}
	payload, err := json.Marshal(map[string]string{
		"text":     text,
		"language": NormalizeLanguage(lang),
	})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/tts", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("local tts sidecar unreachable at %s (start scripts/voice-sidecar.py): %w", c.baseURL, err)
	}
	defer resp.Body.Close()
	wav, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("local tts returned HTTP %d: %.200s", resp.StatusCode, wav)
	}
	return bytes.NewReader(wav), nil
}

// whisperLang maps BCP-47 tags like "en-IN" to ISO 639-1 codes expected by faster-whisper.
func whisperLang(lang string) string {
	l := strings.ToLower(strings.TrimSpace(lang))
	if l == "" || l == "unknown" || l == "auto" {
		return ""
	}
	if code, _, ok := strings.Cut(l, "-"); ok {
		return code
	}
	if code, _, ok := strings.Cut(l, "_"); ok {
		return code
	}
	return l
}
