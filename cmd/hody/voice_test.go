package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hody/internal/llm"
	"hody/internal/tools/docker/dockertest"
	"hody/internal/voice"
)

type stubRecorder struct{ wav []byte }

func (r stubRecorder) Record(_ context.Context, stop <-chan struct{}) ([]byte, error) {
	<-stop
	return r.wav, nil
}

type stubPlayer struct{ played int }

func (p *stubPlayer) Play(_ context.Context, r io.Reader) error {
	_, _ = io.ReadAll(r)
	p.played++
	return nil
}

type stubVoiceProvider struct {
	transcript string
	wav        []byte
}

func (s stubVoiceProvider) Transcribe(context.Context, io.Reader, string) (voice.Transcript, error) {
	return voice.Transcript{Text: s.transcript, Language: "en-IN"}, nil
}

func (s stubVoiceProvider) Synthesize(context.Context, string, string) (io.Reader, error) {
	return bytes.NewReader(s.wav), nil
}

func TestVoiceCLIFileAndPushToTalk(t *testing.T) {
	// Fake Docker API + replay LLM server for end-to-end CLI diagnosis.
	api := dockertest.NewFakeAPI()
	defer api.Close()
	ans := func(p string, v any) llm.Scripted {
		b, _ := json.Marshal(v)
		return llm.Scripted{Purpose: p, Answer: b}
	}
	srv := llm.NewReplay([]llm.Scripted{
		ans("investigate", map[string]any{"action": "done", "tool": "", "args": map[string]string{}, "reason": "done"}),
		ans("conclude", map[string]any{"symptom": "OOMKilled (E1)", "outcome": "root_cause", "category": "oom_killed",
			"summary": "Container ran out of memory", "object": "container web", "field": "mem_limit",
			"evidence_ids": []string{"E1", "E4"}, "next_checks": []string{}}),
		ans("fix", map[string]any{"edits": []map[string]string{{"find": "    mem_limit: 67108864", "replace": "    mem_limit: 268435456"}}, "explanation": "Raise mem_limit to 256MB."}),
		ans("critic", map[string]any{"verdict": "approve", "reason": "safe"}),
	})
	defer srv.Close()

	// Point CLI at replay LLM and temp data dir.
	t.Setenv("HODY_LLM_BASE_URL", srv.URL)
	t.Setenv("HODY_LLM_MODEL", "replay")
	t.Setenv("HODY_DATA_DIR", t.TempDir())

	// Override docker socket check isn't needed if we test --file using a unix socket?
	// Wait: liveDeps uses docker.New(o.socket) which dials unix socket.
	// Let's check: can we spin up a unix socket fake Docker server? Yes, httptest or net.Listen("unix", ...)!
	sockDir, err := os.MkdirTemp("/tmp", "hody-sock-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(sockDir)
	sock := filepath.Join(sockDir, "d.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	// Serve dockertest's handler over the unix socket.
	unixSrv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Proxy to dockertest fake API
		resp, err := http.Get(api.URL + r.URL.RequestURI())
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		defer resp.Body.Close()
		for k, vv := range resp.Header {
			for _, v := range vv {
				w.Header().Add(k, v)
			}
		}
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, resp.Body)
	})}
	go func() { _ = unixSrv.Serve(ln) }()
	defer unixSrv.Close()

	tmpDir := t.TempDir()
	inWAV := filepath.Join(tmpDir, "query.wav")
	outWAV := filepath.Join(tmpDir, "answer.wav")
	tone := voice.GenerateToneWAV(440, 300, 0.5)
	if err := os.WriteFile(inWAV, tone, 0o600); err != nil {
		t.Fatal(err)
	}

	prov := stubVoiceProvider{transcript: "Why did container web crash?", wav: tone}
	var stdout, stderr bytes.Buffer
	err = runVoice(context.Background(), voiceOpts{
		file:   inWAV,
		out:    outWAV,
		lang:   "en-IN",
		socket: sock,
		noPlay: true,
	}, prov, prov, stubRecorder{tone}, &stubPlayer{}, strings.NewReader(""), &stdout, &stderr)
	if err != nil {
		t.Fatalf("runVoice --file failed: %v\nstdout:\n%s\nstderr:\n%s", err, stdout.String(), stderr.String())
	}
	if !strings.Contains(stdout.String(), "Root cause (oom_killed)") || !strings.Contains(stdout.String(), "Saved spoken answer") {
		t.Fatalf("unexpected stdout:\n%s", stdout.String())
	}
	if data, err := os.ReadFile(outWAV); err != nil || len(data) < 44 {
		t.Fatalf("answer.wav missing or empty: err=%v len=%d", err, len(data))
	}

	// Test push-to-talk mode with simulated Enter key presses.
	srv2 := llm.NewReplay([]llm.Scripted{
		ans("investigate", map[string]any{"action": "done", "tool": "", "args": map[string]string{}, "reason": "done"}),
		ans("conclude", map[string]any{"symptom": "OOMKilled (E1)", "outcome": "root_cause", "category": "oom_killed",
			"summary": "Container ran out of memory", "object": "container web", "field": "mem_limit",
			"evidence_ids": []string{"E1", "E4"}, "next_checks": []string{}}),
		ans("fix", map[string]any{"edits": []map[string]string{{"find": "    mem_limit: 67108864", "replace": "    mem_limit: 268435456"}}, "explanation": "Raise mem_limit to 256MB."}),
		ans("critic", map[string]any{"verdict": "approve", "reason": "safe"}),
	})
	defer srv2.Close()
	t.Setenv("HODY_LLM_BASE_URL", srv2.URL)

	stdout.Reset()
	stderr.Reset()
	player := &stubPlayer{}
	err = runVoice(context.Background(), voiceOpts{
		out:    filepath.Join(tmpDir, "ptt.wav"),
		lang:   "en-IN",
		socket: sock,
	}, prov, prov, stubRecorder{tone}, player, strings.NewReader("\n\n"), &stdout, &stderr)
	if err != nil {
		t.Fatalf("runVoice push-to-talk failed: %v", err)
	}
	if player.played == 0 || !strings.Contains(stderr.String(), "Press Enter to start recording") {
		t.Fatalf("push-to-talk did not prompt or play: played=%d stderr=%q", player.played, stderr.String())
	}
}
