package voice

import (
	"bytes"
	"context"
	"io"
	"sync"
	"testing"
	"time"

	"hody/internal/gateway"
	"hody/internal/model"
)

type signalingTTS struct {
	wav     []byte
	mu      sync.Mutex
	calls   []string
	onFirst func()
	once    sync.Once
}

func (s *signalingTTS) Synthesize(_ context.Context, text, _ string) (io.Reader, error) {
	s.mu.Lock()
	s.calls = append(s.calls, text)
	s.mu.Unlock()
	if s.onFirst != nil {
		s.once.Do(s.onFirst)
	}
	return bytes.NewReader(s.wav), nil
}

type noopPlayer struct{}

func (noopPlayer) Play(context.Context, io.Reader) error { return nil }

func TestStreamingEarlyTTSOverlapsDiagnosisAndRecordsTimestamps(t *testing.T) {
	wav := GenerateToneWAV(440, 200, 0.5)
	earlyTTSStarted := make(chan struct{})
	tts := &signalingTTS{
		wav:     wav,
		onFirst: func() { close(earlyTTSStarted) },
	}

	p := &Pipeline{
		STT:    mockSTT{text: "why did container web fail"},
		TTS:    tts,
		VAD:    DefaultVADConfig,
		Player: noopPlayer{},
		StreamDiagnose: func(_ context.Context, _ *gateway.Gateway, target model.Target, queryEv model.Evidence, hooks DiagnoseHooks) (*model.Session, error) {
			hooks.OnLLMFirstToken(time.Now())
			sess := &model.Session{
				Target:   target,
				Status:   model.StatusRunning,
				Step:     "conclude",
				Query:    &queryEv,
				Evidence: []model.Evidence{{ID: "E1", Tool: "docker.inspect_container"}},
				RootCause: &model.RootCause{
					Outcome:     model.OutcomeRootCause,
					Symptom:     "exit code 137",
					Category:    "oom_killed",
					Summary:     "Container exceeded its memory limit",
					Object:      "container web",
					EvidenceIDs: []string{"E1"},
				},
			}
			// Conclude finished -> notify pipeline hooks.
			hooks.OnSessionUpdate(sess.Clone())

			// Wait until early TTS for Sentence 1 actually starts BEFORE propose_fix/review_fix finish!
			select {
			case <-earlyTTSStarted:
			case <-time.After(2 * time.Second):
				t.Fatal("early TTS did not start while diagnosis was still running")
			}

			sess.Status = model.StatusComplete
			sess.Fix = &model.Fix{
				Edits:       []model.Edit{{Find: "a", Replace: "b"}},
				Explanation: "Increase memory limit to 256MB.",
			}
			sess.Review = &model.Review{Verdict: model.VerdictApprove}
			return sess, nil
		},
	}

	res, err := p.Run(context.Background(), Request{AudioWAV: wav, Language: "en-IN", Play: true})
	if err != nil {
		t.Fatal(err)
	}
	if !res.StreamedEarly {
		t.Fatal("expected StreamedEarly to be true")
	}
	tm := res.Timings
	if tm.SpeechEnd.IsZero() || tm.TranscriptReady.IsZero() || tm.LLMFirstToken.IsZero() || tm.FirstAudioByte.IsZero() || tm.PlaybackDone.IsZero() {
		t.Fatalf("missing timestamps: %+v", tm)
	}
	if tm.TranscriptReady.Before(tm.SpeechEnd) || tm.LLMFirstToken.Before(tm.TranscriptReady) || tm.PlaybackDone.Before(tm.FirstAudioByte) {
		t.Fatalf("timestamps out of order: %+v", tm)
	}
	if len(tts.calls) != 3 {
		t.Fatalf("expected 3 streamed sentence TTS calls, got %d (%v)", len(tts.calls), tts.calls)
	}
}

func TestSummarizeLatencyPercentiles(t *testing.T) {
	samples := []int64{100, 200, 300, 400, 500, 600, 700, 800, 900, 1000}
	s := SummarizeLatency(samples)
	if s.Count != 10 || s.MinMs != 100 || s.P50Ms != 500 || s.P95Ms != 1000 || s.MaxMs != 1000 || s.MeanMs != 550 {
		t.Fatalf("unexpected latency summary: %+v", s)
	}
	if empty := SummarizeLatency(nil); empty.Count != 0 || empty.P50Ms != 0 {
		t.Fatalf("unexpected empty summary: %+v", empty)
	}
}
