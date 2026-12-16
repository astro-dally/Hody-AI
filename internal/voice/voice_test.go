package voice

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hody/internal/gateway"
	"hody/internal/model"
)

func TestEncodeDecodeConcatWAV(t *testing.T) {
	tone := GenerateToneWAV(440, 200, 0.4)
	samples, fmtInfo, err := DecodeWAV(tone)
	if err != nil {
		t.Fatal(err)
	}
	if fmtInfo.SampleRate != 16000 || fmtInfo.Channels != 1 || fmtInfo.BitsPerSample != 16 {
		t.Fatalf("unexpected format: %+v", fmtInfo)
	}
	if len(samples) != 3200 {
		t.Fatalf("got %d samples, want 3200", len(samples))
	}
	merged, err := ConcatWAV(tone, tone)
	if err != nil {
		t.Fatal(err)
	}
	mergedSamples, _, err := DecodeWAV(merged)
	if err != nil {
		t.Fatal(err)
	}
	if len(mergedSamples) != 6400 {
		t.Fatalf("merged samples = %d, want 6400", len(mergedSamples))
	}
}

func TestVADTrimSilence(t *testing.T) {
	sr := 16000
	silence := make([]int16, sr/2) // 500ms silence
	speechSamples, _, err := DecodeWAV(GenerateToneWAV(300, 300, 0.5))
	if err != nil {
		t.Fatal(err)
	}
	var full []int16
	full = append(full, silence...)
	full = append(full, speechSamples...)
	full = append(full, silence...)

	trimmed, stats, err := TrimSilence(EncodeWAV(full, sr, 1), DefaultVADConfig)
	if err != nil {
		t.Fatalf("TrimSilence failed: %v", err)
	}
	if _, _, err := DecodeWAV(trimmed); err != nil {
		t.Fatalf("trimmed output is not valid WAV: %v", err)
	}
	if stats.OutputDurationMs >= stats.InputDurationMs {
		t.Fatalf("expected silence to be trimmed: in=%dms out=%dms", stats.InputDurationMs, stats.OutputDurationMs)
	}
	if stats.OutputDurationMs < 300 || stats.OutputDurationMs > 800 {
		t.Fatalf("unexpected output duration: %dms", stats.OutputDurationMs)
	}

	// Pure silence should return ErrNoSpeech.
	if _, _, err := TrimSilence(EncodeWAV(silence, sr, 1), DefaultVADConfig); !errors.Is(err, ErrNoSpeech) {
		t.Fatalf("expected ErrNoSpeech, got %v", err)
	}
}

func TestSarvamClient(t *testing.T) {
	wantWAV := GenerateToneWAV(520, 150, 0.3)
	var gotKey, gotModel, gotMode, gotKeyterms string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get("api-subscription-key")
		switch r.URL.Path {
		case "/speech-to-text":
			if err := r.ParseMultipartForm(4 << 20); err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			gotModel = r.FormValue("model")
			gotMode = r.FormValue("mode")
			gotKeyterms = r.FormValue("keyterms")
			_ = json.NewEncoder(w).Encode(sarvamSTTResponse{
				RequestID:    "req-stt-1",
				Transcript:   "why is pod api crashing",
				LanguageCode: "en-IN",
				Words:        []Word{{Text: "why", Start: 0.0, End: 0.2}},
			})
		case "/text-to-speech":
			var req sarvamTTSRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			if req.Model != SarvamDefaultTTSModel || req.LanguageCode != "hi-IN" {
				http.Error(w, "bad tts payload", 400)
				return
			}
			_ = json.NewEncoder(w).Encode(sarvamTTSResponse{
				RequestID: "req-tts-1",
				Audios:    []string{base64.StdEncoding.EncodeToString(wantWAV)},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	secretKey := "sarvam-super-secret-test-key"
	c := NewSarvamClient(secretKey, WithSarvamBaseURL(srv.URL))

	tr, err := c.TranscribeWithHints(context.Background(), bytes.NewReader(wantWAV), "en", []string{"CrashLoopBackOff", "api"})
	if err != nil {
		t.Fatal(err)
	}
	if gotKey != secretKey || gotModel != "saaras:v4" || gotMode != "codemix" || !strings.Contains(gotKeyterms, "CrashLoopBackOff") {
		t.Fatalf("unexpected request params: key=%q model=%q mode=%q keyterms=%q", gotKey, gotModel, gotMode, gotKeyterms)
	}
	if tr.Text != "why is pod api crashing" || tr.Language != "en-IN" {
		t.Fatalf("unexpected transcript: %+v", tr)
	}

	audioReader, err := c.Synthesize(context.Background(), "नमस्ते", "hi")
	if err != nil {
		t.Fatal(err)
	}
	gotAudio, _ := io.ReadAll(audioReader)
	if !bytes.Equal(gotAudio, wantWAV) {
		t.Fatal("decoded TTS audio mismatch")
	}

	// Ensure errors never contain the API key.
	cBad := NewSarvamClient(secretKey, WithSarvamBaseURL("http://127.0.0.1:1"))
	if _, err := cBad.Transcribe(context.Background(), bytes.NewReader(wantWAV), "en"); err == nil || strings.Contains(err.Error(), secretKey) {
		t.Fatalf("error missing or leaked secret key: %v", err)
	}
}

func TestLocalClient(t *testing.T) {
	wantWAV := GenerateToneWAV(440, 120, 0.2)
	var gotPrompt, gotLang string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/stt":
			_ = r.ParseMultipartForm(4 << 20)
			gotPrompt = r.FormValue("initial_prompt")
			gotLang = r.FormValue("language")
			_ = json.NewEncoder(w).Encode(localSTTResponse{Transcript: "container web failed", Language: "en"})
		case "/tts":
			w.Header().Set("Content-Type", "audio/wav")
			_, _ = w.Write(wantWAV)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := NewLocalClient(srv.URL)
	tr, err := c.TranscribeWithHints(context.Background(), bytes.NewReader(wantWAV), "en-IN", []string{"OOMKilled"})
	if err != nil {
		t.Fatal(err)
	}
	if gotLang != "en" || !strings.Contains(gotPrompt, "OOMKilled") || tr.Text != "container web failed" {
		t.Fatalf("unexpected local STT: lang=%q prompt=%q tr=%+v", gotLang, gotPrompt, tr)
	}

	r, err := c.Synthesize(context.Background(), "hello", "en-IN")
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(r)
	if !bytes.Equal(got, wantWAV) {
		t.Fatal("local TTS audio mismatch")
	}
}

func TestSpokenSummary(t *testing.T) {
	s := &model.Session{
		Target: model.Target{Platform: model.PlatformK8s, Namespace: "shop", Pod: "catalog-6b8f9c7d4-q7x2m"},
		Status: model.StatusComplete,
		Evidence: []model.Evidence{
			{ID: "E2", Tool: "k8s.events"},
			{ID: "E5", Tool: "k8s.manifest"},
		},
		RootCause: &model.RootCause{
			Outcome:     model.OutcomeRootCause,
			Symptom:     "ImagePullBackOff on shop/catalog:2.4.O (E2) with digest sha256:0123456789abcdef",
			Category:    "image_pull",
			Summary:     "The image tag has a typo using letter O instead of 0. ```yaml\nimage: shop/catalog:2.4.O\n```",
			Object:      "deployment/catalog",
			EvidenceIDs: []string{"E2", "E5"},
		},
		Fix: &model.Fix{
			Edits:       []model.Edit{{Find: "image: shop/catalog:2.4.O", Replace: "image: shop/catalog:2.4.0"}},
			Explanation: "Change image tag from 2.4.O to 2.4.0.",
			Diff:        "--- a/m\n+++ b/m\n-image: shop/catalog:2.4.O\n+image: shop/catalog:2.4.0",
		},
		Review: &model.Review{Verdict: model.VerdictApprove},
	}

	summary := SpokenSummary(s)
	sentences := SplitSentences(summary)
	if len(sentences) > 3 || len(sentences) < 2 {
		t.Fatalf("expected 2-3 sentences, got %d: %q", len(sentences), summary)
	}
	for _, forbidden := range []string{"```", "--- a/m", "sha256:0123456789abcdef", "6b8f9c7d4-q7x2m", "(E2)"} {
		if strings.Contains(summary, forbidden) {
			t.Errorf("spoken summary contains %q: %q", forbidden, summary)
		}
	}
	if !strings.Contains(strings.ToLower(summary), "see terminal for the full fix") {
		t.Errorf("missing terminal pointer: %q", summary)
	}

	// Blocked fix warns clearly.
	s.Review.Verdict = model.VerdictBlock
	if blocked := SpokenSummary(s); !strings.Contains(blocked, "blocked by safety review") {
		t.Errorf("expected block warning: %q", blocked)
	}

	// Abstention case.
	sAbstain := &model.Session{
		Target:    model.Target{Platform: model.PlatformK8s, Namespace: "shop", Pod: "ledger-2e1d0c9b8-a1s2d"},
		Status:    model.StatusComplete,
		RootCause: &model.RootCause{Outcome: model.OutcomeInsufficient, NextChecks: []string{"Enable debug logging"}},
	}
	if abs := SpokenSummary(sAbstain); !strings.Contains(abs, "not enough evidence") {
		t.Errorf("expected abstention summary: %q", abs)
	}
}

func TestResolveTarget(t *testing.T) {
	cases := []struct {
		query string
		pods  []string
		ctrs  []string
		want  model.Target
	}{
		{"Why is pod catalog-6b8f9c7d4-q7x2m in namespace shop failing?", nil, nil,
			model.Target{Platform: "k8s", Pod: "catalog-6b8f9c7d4-q7x2m", Namespace: "shop"}},
		{"Check pod/api-new -n shop", nil, nil,
			model.Target{Platform: "k8s", Pod: "api-new", Namespace: "shop"}},
		{"Why did docker container report-worker crash?", nil, nil,
			model.Target{Platform: "docker", Container: "report-worker"}},
		{"shop namespace mein search pod kyun crash ho raha hai", []string{"search-6c5b4a3f2-p8q7r"}, nil,
			model.Target{Platform: "k8s", Pod: "search-6c5b4a3f2-p8q7r", Namespace: "shop"}},
	}
	for _, c := range cases {
		got, err := ResolveTarget(c.query, model.Target{}, c.pods, c.ctrs)
		if err != nil {
			t.Errorf("%q: err %v", c.query, err)
			continue
		}
		if got != c.want {
			t.Errorf("%q: got %+v, want %+v", c.query, got, c.want)
		}
	}
}

type mockSTT struct{ text string }

func (m mockSTT) Transcribe(context.Context, io.Reader, string) (Transcript, error) {
	return Transcript{Text: m.text, Language: "en-IN"}, nil
}

type mockTTS struct {
	seenText string
	wav      []byte
}

func (m *mockTTS) Synthesize(_ context.Context, text, _ string) (io.Reader, error) {
	m.seenText += text + " "
	return bytes.NewReader(m.wav), nil
}

func TestPipelineRedactsSecretsInQueryAndSummary(t *testing.T) {
	wav := GenerateToneWAV(440, 300, 0.5)
	tts := &mockTTS{wav: wav}
	const secret = "sk_live_TopSecretValue9988"

	p := &Pipeline{
		STT: mockSTT{text: "Why did container billing-api fail with STRIPE_KEY=" + secret},
		TTS: tts,
		VAD: DefaultVADConfig,
		Diagnose: func(_ context.Context, gw *gateway.Gateway, target model.Target, queryEv model.Evidence) (*model.Session, error) {
			if strings.Contains(queryEv.Text, secret) || strings.Contains(queryEv.Block, secret) {
				t.Fatalf("secret reached Diagnose in queryEv: %q", queryEv.Text)
			}
			// Simulate secret also appearing inside RootCause.Summary.
			return &model.Session{
				Target: target,
				Status: model.StatusComplete,
				Query:  &queryEv,
				RootCause: &model.RootCause{
					Outcome:  model.OutcomeRootCause,
					Summary:  "Missing key " + secret + " caused startup crash",
					Category: "missing_env",
				},
			}, nil
		},
	}

	res, err := p.Run(context.Background(), Request{AudioWAV: wav, Language: "en-IN"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(res.RedactedSummary, secret) || strings.Contains(tts.seenText, secret) {
		t.Fatalf("secret leaked to TTS! redacted=%q tts=%q", res.RedactedSummary, tts.seenText)
	}
	if len(res.AudioWAV) == 0 {
		t.Fatal("expected synthesized WAV output")
	}
}
