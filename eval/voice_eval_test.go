package eval

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hody/internal/voice"
)

func TestVoiceEvalHarness(t *testing.T) {
	audioDir := t.TempDir()
	clipPath := filepath.Join(audioDir, "en-IN", "docker-oom.wav")
	if err := os.MkdirAll(filepath.Dir(clipPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(clipPath, voice.GenerateToneWAV(440, 300, 0.5), 0o600); err != nil {
		t.Fatal(err)
	}

	// Ensure unconfigured sarvam fails cleanly and records the real failure
	// rather than fabricating numbers.
	t.Setenv("SARVAM_API_KEY", "")

	rep, err := RunVoiceEval(context.Background(), VoiceEvalConfig{
		ScenarioDir: "scenarios",
		AudioDir:    audioDir,
		WorkDir:     t.TempDir(),
		Providers:   []string{"replay", "sarvam"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Providers) != 2 {
		t.Fatalf("expected 2 providers, got %d", len(rep.Providers))
	}

	replaySum := rep.Providers[0]
	if replaySum.Passed != 36 || replaySum.Total != 36 {
		t.Fatalf("replay passed %d/%d (failureNote=%q)", replaySum.Passed, replaySum.Total, replaySum.FailureNote)
	}
	for _, lang := range VoiceLanguages {
		ls := replaySum.ByLanguage[lang]
		if ls.Passed != 12 || ls.Total != 12 {
			t.Errorf("replay %s: %d/%d", lang, ls.Passed, ls.Total)
		}
		if ls.TermTotal == 0 || ls.TERAfter >= ls.TERBefore {
			t.Errorf("replay %s: expected TER reduction, got before=%.3f after=%.3f (total=%d)", lang, ls.TERBefore, ls.TERAfter, ls.TermTotal)
		}
	}
	if replaySum.TERAfter >= replaySum.TERBefore {
		t.Fatalf("expected TER to drop after correction: before=%.3f after=%.3f", replaySum.TERBefore, replaySum.TERAfter)
	}
	if replaySum.TTFA.Count != 36 || replaySum.TTFA.P95Ms < replaySum.TTFA.P50Ms {
		t.Fatalf("unexpected TTFA stats: %+v", replaySum.TTFA)
	}
	if replaySum.STT.Count != 36 || replaySum.LLM.Count != 36 || replaySum.TTS.Count != 36 {
		t.Fatalf("expected per-stage latency counts of 36, got stt=%d llm=%d tts=%d", replaySum.STT.Count, replaySum.LLM.Count, replaySum.TTS.Count)
	}

	// Check recorded clip was picked up for en-IN/docker-oom.
	foundRecorded := false
	for _, r := range rep.Runs {
		if r.Provider == "replay" && r.Language == "en-IN" && r.Scenario == "docker-oom" && r.AudioSource == "recorded" {
			foundRecorded = true
		}
	}
	if !foundRecorded {
		t.Fatal("expected recorded WAV clip in audioDir/en-IN/docker-oom.wav to be used")
	}

	// Verify sarvam failure is honestly recorded.
	sarvamSum := rep.Providers[1]
	if sarvamSum.Passed != 0 || !strings.Contains(sarvamSum.FailureNote, "SARVAM_API_KEY") {
		t.Fatalf("expected recorded SARVAM_API_KEY failure, got %+v", sarvamSum)
	}

	var md bytes.Buffer
	WriteVoiceMarkdown(&md, rep)
	if !strings.Contains(md.String(), "| replay | 12/12 | 12/12 | 12/12 | 36/36 |") {
		t.Fatalf("unexpected markdown output:\n%s", md.String())
	}
	t.Log("\n" + md.String())

	rawJSON, err := MarshalVoiceJSON(rep)
	if err != nil {
		t.Fatal(err)
	}
	var decoded VoiceEvalReport
	if err := json.Unmarshal(rawJSON, &decoded); err != nil || len(decoded.Runs) != 72 {
		t.Fatalf("json round-trip failed: err=%v runs=%d", err, len(decoded.Runs))
	}
}
