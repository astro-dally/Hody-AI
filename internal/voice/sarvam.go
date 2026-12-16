package voice

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	// SarvamDefaultBaseURL is Sarvam AI's production API base URL.
	SarvamDefaultBaseURL = "https://api.sarvam.ai"
	// SarvamDefaultSTTModel is Sarvam's Saaras v4 model (docs.sarvam.ai).
	SarvamDefaultSTTModel = "saaras:v4"
	// SarvamDefaultTTSModel is Sarvam's Bulbul v4-flash low-latency TTS model.
	SarvamDefaultTTSModel = "bulbul:v4-flash"
	// SarvamDefaultSpeaker is the default persona for bulbul:v4-flash.
	SarvamDefaultSpeaker = "shubh_enhi_ads"
	// sarvamMaxTTSRunes is the documented 2,500 character limit per TTS request.
	sarvamMaxTTSRunes = 2400
)

// SarvamOption configures a SarvamClient.
type SarvamOption func(*SarvamClient)

// SarvamClient calls Sarvam AI's REST APIs for STT (saaras:v4) and TTS (bulbul:v4-flash).
type SarvamClient struct {
	baseURL    string
	apiKey     string
	sttModel   string
	sttMode    string
	ttsModel   string
	ttsSpeaker string
	http       *http.Client
}

// NewSarvamClient builds a Sarvam AI voice client. The API key is never logged
// or returned in errors.
func NewSarvamClient(apiKey string, opts ...SarvamOption) *SarvamClient {
	c := &SarvamClient{
		baseURL:    SarvamDefaultBaseURL,
		apiKey:     apiKey,
		sttModel:   SarvamDefaultSTTModel,
		sttMode:    "codemix",
		ttsModel:   SarvamDefaultTTSModel,
		ttsSpeaker: SarvamDefaultSpeaker,
		http:       &http.Client{Timeout: 45 * time.Second},
	}
	for _, o := range opts {
		o(c)
	}
	return c
}

// WithSarvamSTTMode overrides the Saaras v4 mode (default "codemix", which
// preserves English technical terms in Latin script inside Indic speech).
func WithSarvamSTTMode(mode string) SarvamOption {
	return func(c *SarvamClient) {
		if mode != "" {
			c.sttMode = mode
		}
	}
}

// WithSarvamBaseURL overrides the Sarvam API base URL (used in tests).
func WithSarvamBaseURL(u string) SarvamOption {
	return func(c *SarvamClient) { c.baseURL = strings.TrimRight(u, "/") }
}

// WithSarvamHTTPClient overrides the HTTP client.
func WithSarvamHTTPClient(hc *http.Client) SarvamOption {
	return func(c *SarvamClient) {
		if hc != nil {
			c.http = hc
		}
	}
}

// WithSarvamTTSConfig overrides the Bulbul model and speaker persona.
func WithSarvamTTSConfig(model, speaker string) SarvamOption {
	return func(c *SarvamClient) {
		if model != "" {
			c.ttsModel = model
		}
		if speaker != "" {
			c.ttsSpeaker = speaker
		}
	}
}

type sarvamSTTResponse struct {
	RequestID    string `json:"request_id"`
	Transcript   string `json:"transcript"`
	LanguageCode string `json:"language_code"`
	Words        []Word `json:"words"`
}

// Transcribe sends audio to POST /speech-to-text using saaras:v4.
func (c *SarvamClient) Transcribe(ctx context.Context, audio io.Reader, lang string) (Transcript, error) {
	return c.TranscribeWithHints(ctx, audio, lang, nil)
}

// TranscribeWithHints sends audio plus up to 50 keyterms (each <= 64 chars)
// to POST /speech-to-text using saaras:v4.
func (c *SarvamClient) TranscribeWithHints(ctx context.Context, audio io.Reader, lang string, hints []string) (Transcript, error) {
	if strings.TrimSpace(c.apiKey) == "" {
		return Transcript{}, errors.New("sarvam stt: SARVAM_API_KEY is empty")
	}
	audioBytes, err := io.ReadAll(io.LimitReader(audio, 25<<20))
	if err != nil {
		return Transcript{}, fmt.Errorf("sarvam stt: reading audio: %w", err)
	}
	if len(audioBytes) == 0 {
		return Transcript{}, errors.New("sarvam stt: audio is empty")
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
	_ = mw.WriteField("model", c.sttModel)
	_ = mw.WriteField("mode", c.sttMode)
	langCode := NormalizeLanguage(lang)
	if langCode == "" {
		langCode = "unknown"
	}
	_ = mw.WriteField("language_code", langCode)

	if keyterms := formatSarvamKeyterms(hints); len(keyterms) > 0 {
		if encoded, err := json.Marshal(keyterms); err == nil {
			_ = mw.WriteField("keyterms", string(encoded))
		}
	}
	if err := mw.Close(); err != nil {
		return Transcript{}, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/speech-to-text", &body)
	if err != nil {
		return Transcript{}, err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("api-subscription-key", c.apiKey)

	resp, err := c.http.Do(req)
	if err != nil {
		return Transcript{}, fmt.Errorf("sarvam stt request failed: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return Transcript{}, err
	}
	if resp.StatusCode != http.StatusOK {
		return Transcript{}, fmt.Errorf("sarvam stt returned HTTP %d: %.200s", resp.StatusCode, data)
	}
	var sr sarvamSTTResponse
	if err := json.Unmarshal(data, &sr); err != nil {
		return Transcript{}, fmt.Errorf("sarvam stt decode failed: %w", err)
	}
	return Transcript{
		Text:      strings.TrimSpace(sr.Transcript),
		Language:  sr.LanguageCode,
		RequestID: sr.RequestID,
		Words:     sr.Words,
	}, nil
}

type sarvamTTSRequest struct {
	Text         string `json:"text"`
	LanguageCode string `json:"language_code"`
	Model        string `json:"model"`
	Speaker      string `json:"speaker"`
}

type sarvamTTSResponse struct {
	RequestID string   `json:"request_id"`
	Audios    []string `json:"audios"`
}

// Synthesize calls POST /text-to-speech and decodes the base64 WAV audio.
func (c *SarvamClient) Synthesize(ctx context.Context, text string, lang string) (io.Reader, error) {
	if strings.TrimSpace(c.apiKey) == "" {
		return nil, errors.New("sarvam tts: SARVAM_API_KEY is empty")
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, errors.New("sarvam tts: text is empty")
	}
	langCode := NormalizeLanguage(lang)
	if langCode == "" || langCode == "unknown" {
		langCode = "en-IN"
	}

	chunks := chunkRunes(text, sarvamMaxTTSRunes)
	clips := make([][]byte, 0, len(chunks))
	for _, chunk := range chunks {
		wav, err := c.synthesizeOne(ctx, chunk, langCode)
		if err != nil {
			return nil, err
		}
		clips = append(clips, wav)
	}
	if len(clips) == 1 {
		return bytes.NewReader(clips[0]), nil
	}
	merged, err := ConcatWAV(clips...)
	if err != nil {
		return nil, err
	}
	return bytes.NewReader(merged), nil
}

func (c *SarvamClient) synthesizeOne(ctx context.Context, text, langCode string) ([]byte, error) {
	payload, err := json.Marshal(sarvamTTSRequest{
		Text:         text,
		LanguageCode: langCode,
		Model:        c.ttsModel,
		Speaker:      c.ttsSpeaker,
	})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/text-to-speech", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("api-subscription-key", c.apiKey)

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("sarvam tts request failed: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("sarvam tts returned HTTP %d: %.200s", resp.StatusCode, data)
	}
	var tr sarvamTTSResponse
	if err := json.Unmarshal(data, &tr); err != nil {
		return nil, fmt.Errorf("sarvam tts decode failed: %w", err)
	}
	if len(tr.Audios) == 0 || tr.Audios[0] == "" {
		return nil, errors.New("sarvam tts returned no audio")
	}
	wav, err := base64.StdEncoding.DecodeString(tr.Audios[0])
	if err != nil {
		return nil, fmt.Errorf("sarvam tts base64 decode failed: %w", err)
	}
	return wav, nil
}

// formatSarvamKeyterms keeps up to 50 unique non-empty terms of at most 64 chars.
func formatSarvamKeyterms(hints []string) []string {
	seen := make(map[string]bool, len(hints))
	var out []string
	for _, h := range hints {
		h = strings.TrimSpace(h)
		if h == "" || len(h) > 64 || seen[h] {
			continue
		}
		seen[h] = true
		out = append(out, h)
		if len(out) >= 50 {
			break
		}
	}
	return out
}

func chunkRunes(s string, maxRunes int) []string {
	if utf8.RuneCountInString(s) <= maxRunes {
		return []string{s}
	}
	var out []string
	var cur strings.Builder
	count := 0
	for _, r := range s {
		cur.WriteRune(r)
		count++
		if count >= maxRunes {
			out = append(out, cur.String())
			cur.Reset()
			count = 0
		}
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}
