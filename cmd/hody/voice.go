package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"time"

	"hody/internal/gateway"
	"hody/internal/model"
	"hody/internal/pipeline"
	"hody/internal/store"
	"hody/internal/tools/docker"
	"hody/internal/tools/k8s"
	"hody/internal/voice"
)

type voiceOpts struct {
	file       string
	out        string
	stt        string
	tts        string
	lang       string
	localURL   string
	platform   string
	pod        string
	container  string
	namespace  string
	manifest   string
	socket     string
	kubeconfig string
	play       bool
	noPlay     bool
	skipVAD    bool
	sendHints  bool
}

func cmdVoice(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("voice", flag.ContinueOnError)
	commandUsage(fs, "hody voice [options]",
		"Asks Hody a question by voice (push-to-talk or --file query.wav), runs a\nread-only diagnosis, prints the full diagnosis, and writes a short spoken\nsummary to answer.wav.")
	var o voiceOpts
	fs.StringVar(&o.file, "file", "", "input WAV audio file (if omitted, uses push-to-talk microphone)")
	fs.StringVar(&o.out, "out", "answer.wav", "output WAV file for the spoken diagnosis")
	fs.StringVar(&o.stt, "stt", "", "speech-to-text provider: sarvam or whisper")
	fs.StringVar(&o.tts, "tts", "", "text-to-speech provider: sarvam or piper")
	fs.StringVar(&o.lang, "lang", "en-IN", "spoken language (e.g. en-IN, hi-IN, ta-IN)")
	fs.StringVar(&o.localURL, "local-url", "", "local voice sidecar URL (default $HODY_VOICE_LOCAL_URL or http://127.0.0.1:8177)")
	fs.StringVar(&o.platform, "platform", "", "fallback target platform: docker or k8s")
	fs.StringVar(&o.pod, "pod", "", "fallback Kubernetes pod name")
	fs.StringVar(&o.container, "container", "", "fallback Docker container name")
	fs.StringVar(&o.namespace, "n", "default", "Kubernetes namespace")
	fs.StringVar(&o.manifest, "manifest", "", "manifest or compose file to propose a fix against")
	fs.StringVar(&o.socket, "socket", defaultSocket(), "Docker socket path")
	fs.StringVar(&o.kubeconfig, "kubeconfig", "", "kubeconfig path (default: $KUBECONFIG or ~/.kube/config)")
	fs.BoolVar(&o.play, "play", false, "play the spoken response aloud")
	fs.BoolVar(&o.noPlay, "no-play", false, "disable audio playback")
	fs.BoolVar(&o.skipVAD, "no-vad", false, "skip voice activity detection silence trimming")
	fs.BoolVar(&o.sendHints, "send-hints", false, "send cluster resource names as STT hints/keyterms to the speech provider (default off)")

	if err := fs.Parse(args); err != nil {
		return err
	}

	stt, tts, err := voice.NewProviders(voice.Config{
		STTProvider: o.stt,
		TTSProvider: o.tts,
		Language:    o.lang,
		LocalURL:    o.localURL,
	})
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	return runVoice(ctx, o, stt, tts, voice.DefaultRecorder(), voice.DefaultPlayer(), stdin, stdout, stderr)
}

func runVoice(
	ctx context.Context,
	o voiceOpts,
	stt voice.SpeechToText,
	tts voice.TextToSpeech,
	rec voice.Recorder,
	player voice.Player,
	stdin io.Reader,
	stdout, stderr io.Writer,
) error {
	var audioBytes []byte
	var err error
	if o.file != "" {
		audioBytes, err = os.ReadFile(o.file)
		if err != nil {
			return fmt.Errorf("reading %s: %w", o.file, err)
		}
	} else {
		audioBytes, err = capturePushToTalk(ctx, rec, stdin, stderr)
		if err != nil {
			return err
		}
	}

	play := o.play
	if o.file == "" && !o.noPlay {
		play = true
	}
	if o.noPlay {
		play = false
	}

	fallback := model.Target{
		Platform:  o.platform,
		Pod:       o.pod,
		Container: o.container,
		Namespace: o.namespace,
		File:      o.manifest,
	}
	if fallback.File != "" {
		if abs, err := filepath.Abs(fallback.File); err == nil {
			fallback.File = abs
		}
	}
	if fallback.Platform == "" {
		if fallback.Pod != "" {
			fallback.Platform = model.PlatformK8s
		} else if fallback.Container != "" {
			fallback.Platform = model.PlatformDocker
		}
	}

	st, err := store.Open(dataDir())
	if err != nil {
		return err
	}

	diagOpts := diagnoseOpts{
		file:       fallback.File,
		socket:     o.socket,
		namespace:  o.namespace,
		kubeconfig: o.kubeconfig,
	}

	vocab := collectVoiceVocabulary(ctx, o.socket, o.kubeconfig, o.namespace)
	corrector := voice.NewTermCorrector(vocab, 0)

	vp := &voice.Pipeline{
		STT:       stt,
		TTS:       tts,
		VAD:       voice.DefaultVADConfig,
		Corrector: corrector,
		Player:    player,
		Logger:    log.New(stderr, "", 0),
		StreamDiagnose: func(ctx context.Context, gw *gateway.Gateway, target model.Target, queryEv model.Evidence, hooks voice.DiagnoseHooks) (*model.Session, error) {
			s := pipeline.NewSession(target)
			s.Query = &queryEv
			deps, err := liveDepsWithGateway(gw, target, diagOpts, st, filepath.Join(st.Dir(), "llm-requests", s.ID), hooks.OnLLMFirstToken)
			if err != nil {
				return nil, err
			}
			deps.Notify = hooks.OnSessionUpdate
			err = pipeline.New(deps).Run(ctx, s)
			return s, err
		},
	}

	res, err := vp.Run(ctx, voice.Request{
		AudioWAV:        audioBytes,
		Language:        o.lang,
		FallbackTarget:  fallback,
		SkipVAD:         o.skipVAD,
		Play:            play,
		SendHints:       o.sendHints,
		KnownPods:       vocab.Pods,
		KnownContainers: vocab.Containers,
	})
	if res.Transcript.Text != "" {
		fmt.Fprintf(stdout, "Transcript: %s\n", res.Transcript.Text)
		if res.CorrectedTranscript != "" && res.CorrectedTranscript != res.Transcript.Text {
			fmt.Fprintf(stdout, "Corrected:  %s\n", res.CorrectedTranscript)
		}
	}
	if res.Session != nil {
		fmt.Fprintln(stdout)
		fmt.Fprint(stdout, report(res.Session))
	}
	if res.RedactedSummary != "" {
		fmt.Fprintf(stdout, "\nSpoken summary: %s\n", res.RedactedSummary)
	}
	if len(res.AudioWAV) > 0 && o.out != "" {
		if werr := os.WriteFile(o.out, res.AudioWAV, 0o600); werr != nil {
			return fmt.Errorf("writing %s: %w", o.out, werr)
		}
		fmt.Fprintf(stdout, "Saved spoken answer to %s (TTFA: %dms)\n", o.out, res.Timings.TimeToFirstAudioMs)
	}
	return err
}

func capturePushToTalk(ctx context.Context, rec voice.Recorder, stdin io.Reader, stderr io.Writer) ([]byte, error) {
	if rec == nil {
		return nil, errors.New("no microphone recorder configured")
	}
	r := bufio.NewReader(stdin)
	fmt.Fprintln(stderr, "Press Enter to start recording...")
	if _, err := r.ReadString('\n'); err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	fmt.Fprintln(stderr, "Recording... press Enter to stop.")
	stop := make(chan struct{})
	go func() {
		_, _ = r.ReadString('\n')
		close(stop)
	}()
	return rec.Record(ctx, stop)
}

// collectVoiceVocabulary gathers read-only Kubernetes and Docker resource names
// concurrently under a short timeout, falling back to static terms if either
// platform is unreachable.
func collectVoiceVocabulary(ctx context.Context, socket, kubeconfig, namespace string) voice.Vocabulary {
	vocab := voice.DefaultVocabulary()
	vctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()

	var wg sync.WaitGroup
	var kVocab k8s.ClusterVocab
	var cNames []string

	wg.Add(2)
	go func() {
		defer wg.Done()
		c, err := k8s.New(kubeconfig)
		if err != nil {
			return
		}
		if kv, err := c.ListVocabulary(vctx, namespace); err == nil {
			kVocab = kv
		}
	}()
	go func() {
		defer wg.Done()
		if socket == "" {
			return
		}
		if names, err := docker.New(socket).ListContainerNames(vctx); err == nil {
			cNames = names
		}
	}()
	wg.Wait()

	vocab.Pods = kVocab.Pods
	vocab.Deployments = kVocab.Deployments
	vocab.Services = kVocab.Services
	vocab.Namespaces = kVocab.Namespaces
	vocab.Containers = append(kVocab.Containers, cNames...)
	return vocab
}
