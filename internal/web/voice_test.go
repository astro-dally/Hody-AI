package web

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http/httptest"
	"strings"
	"testing"

	"hody/internal/model"
	"hody/internal/voice"
)

func TestVoicePageAndStaticJS(t *testing.T) {
	s := newServer(t, nil)
	w := do(s, "GET", "/voice", "127.0.0.1:8080", "", nil)
	if w.Code != 200 {
		t.Fatalf("GET /voice status %d", w.Code)
	}
	body := w.Body.String()
	if !strings.Contains(body, `id="mic-btn"`) || !strings.Contains(body, `/static/voice.js`) {
		t.Fatalf("voice page missing mic controls: %s", body)
	}
	csp := w.Header().Get("Content-Security-Policy")
	if !strings.Contains(csp, "script-src 'self'") {
		t.Fatalf("voice CSP missing script-src 'self': %q", csp)
	}

	js := do(s, "GET", "/static/voice.js", "127.0.0.1:8080", "", nil)
	if js.Code != 200 || !strings.Contains(js.Header().Get("Content-Type"), "javascript") {
		t.Fatalf("GET /static/voice.js: code %d type %q", js.Code, js.Header().Get("Content-Type"))
	}
}

func TestVoiceAPIEndpoint(t *testing.T) {
	s := newServer(t, nil)
	wantWAV := voice.GenerateToneWAV(440, 150, 0.3)
	s.SetVoiceHandler(func(_ context.Context, audioWAV []byte, lang string, fallback model.Target) (VoiceResponse, error) {
		if len(audioWAV) == 0 || lang != "en-IN" {
			t.Fatalf("unexpected handler input: audio=%d lang=%q", len(audioWAV), lang)
		}
		return VoiceResponse{
			SessionID:           "abc123",
			SessionURL:          "/s/abc123",
			Transcript:          "check pod web",
			CorrectedTranscript: "check pod web",
			SpokenSummary:       "Pod web failed due to OOMKilled.",
			AudioWAV:            wantWAV,
		}, nil
	})

	postVoice := func(csrf, accept string) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		_ = mw.WriteField("csrf", csrf)
		_ = mw.WriteField("lang", "en-IN")
		fw, _ := mw.CreateFormFile("audio", "query.wav")
		_, _ = fw.Write(wantWAV)
		_ = mw.Close()

		r := httptest.NewRequest("POST", "/api/voice", &buf)
		r.Host = "127.0.0.1:8080"
		r.Header.Set("Content-Type", mw.FormDataContentType())
		if accept != "" {
			r.Header.Set("Accept", accept)
		}
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		return w
	}

	if w := postVoice("wrong", ""); w.Code != 403 {
		t.Fatalf("wrong csrf code %d, want 403", w.Code)
	}
	w := postVoice(s.csrf, "")
	if w.Code != 200 {
		t.Fatalf("POST /api/voice code %d: %s", w.Code, w.Body.String())
	}
	var resp VoiceResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.SessionID != "abc123" || resp.AudioWAVBase64 == "" || resp.SpokenSummary == "" {
		t.Fatalf("unexpected JSON response: %+v", resp)
	}

	wWav := postVoice(s.csrf, "audio/wav")
	if wWav.Code != 200 || wWav.Header().Get("Content-Type") != "audio/wav" || !bytes.Equal(wWav.Body.Bytes(), wantWAV) {
		t.Fatalf("Accept: audio/wav failed: code=%d type=%q len=%d", wWav.Code, wWav.Header().Get("Content-Type"), wWav.Body.Len())
	}
}
