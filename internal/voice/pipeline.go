package voice

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"strings"
	"sync"
	"time"

	"hody/internal/gateway"
	"hody/internal/model"
)

// Timings captures millisecond-level voice pipeline latencies across every stage:
// speech_end -> transcript_ready -> llm_first_token -> first_audio_byte -> playback_done.
type Timings struct {
	SpeechEnd       time.Time `json:"speech_end"`
	TranscriptReady time.Time `json:"transcript_ready"`
	LLMFirstToken   time.Time `json:"llm_first_token,omitempty"`
	FirstAudioByte  time.Time `json:"first_audio_byte"`
	PlaybackDone    time.Time `json:"playback_done,omitempty"`

	STTMs              int64 `json:"stt_ms"`
	CorrectionMs       int64 `json:"correction_ms"`
	DiagnosisMs        int64 `json:"diagnosis_ms"`
	TTSMs              int64 `json:"tts_ms"`
	TimeToFirstAudioMs int64 `json:"time_to_first_audio_ms"`
	TotalMs            int64 `json:"total_ms"`
}

// DiagnoseHooks receives real-time callbacks during diagnosis so TTS can begin
// on the first summary sentence while propose_fix and review_fix are still running.
type DiagnoseHooks struct {
	OnLLMFirstToken func(time.Time)
	OnSessionUpdate func(model.Session)
}

// DiagnoseFunc runs the Hody diagnosis pipeline for a target and a
// gateway-processed query evidence item.
type DiagnoseFunc func(ctx context.Context, gw *gateway.Gateway, target model.Target, queryEv model.Evidence) (*model.Session, error)

// StreamDiagnoseFunc is an optional DiagnoseFunc that wires DiagnoseHooks into
// the underlying LLM client and pipeline engine for overlapped streaming TTS.
type StreamDiagnoseFunc func(ctx context.Context, gw *gateway.Gateway, target model.Target, queryEv model.Evidence, hooks DiagnoseHooks) (*model.Session, error)

// Request describes one voice diagnosis invocation.
type Request struct {
	AudioWAV        []byte
	Language        string
	FallbackTarget  model.Target
	SkipVAD         bool
	Play            bool
	SendHints       bool // opt-in: send cluster vocabulary hints to STT provider (default false)
	Hints           []string
	KnownPods       []string
	KnownContainers []string
}

// Result is the output of a voice diagnosis pipeline run.
type Result struct {
	Transcript          Transcript     `json:"transcript"`
	CorrectedTranscript string         `json:"corrected_transcript"`
	Corrections         []Correction   `json:"corrections,omitempty"`
	QueryEvidence       model.Evidence `json:"query_evidence"`
	Session             *model.Session `json:"session,omitempty"`
	SpokenSummary       string         `json:"spoken_summary"`
	RedactedSummary     string         `json:"redacted_summary"`
	SummaryRedactions   int            `json:"summary_redactions"`
	AudioWAV            []byte         `json:"-"`
	VAD                 VADStats       `json:"vad"`
	Timings             Timings        `json:"timings"`
	StreamedEarly       bool           `json:"streamed_early"`
}

// Corrector optionally normalizes STT output using cluster/domain vocabulary.
type Corrector interface {
	Correct(text string) (corrected string, changes []Correction)
	Hints() []string
}

// Correction records a single token or phrase replacement made by transcript correction.
type Correction struct {
	Original  string  `json:"original"`
	Corrected string  `json:"corrected"`
	Score     float64 `json:"score"`
	Method    string  `json:"method"`
}

// Pipeline wires VAD, STT, transcript correction, gateway, diagnosis,
// spoken summary generation, secret redaction, TTS, and optional playback.
type Pipeline struct {
	STT            SpeechToText
	TTS            TextToSpeech
	VAD            VADConfig
	Corrector      Corrector
	Player         Player
	Logger         *log.Logger
	Diagnose       DiagnoseFunc
	StreamDiagnose StreamDiagnoseFunc
}

// Run executes the end-to-end voice pipeline on one audio query.
func (p *Pipeline) Run(ctx context.Context, req Request) (Result, error) {
	var res Result
	if p.STT == nil || p.TTS == nil || (p.Diagnose == nil && p.StreamDiagnose == nil) {
		return res, fmt.Errorf("voice pipeline is missing required STT, TTS, or Diagnose dependency")
	}

	speechEnd := time.Now()
	res.Timings.SpeechEnd = speechEnd

	audio := req.AudioWAV
	if !req.SkipVAD {
		trimmed, vadStats, err := TrimSilence(audio, p.VAD)
		res.VAD = vadStats
		if err != nil {
			return res, fmt.Errorf("vad: %w", err)
		}
		audio = trimmed
	}

	// Only pass cluster vocabulary hints to the STT provider when the user opts in.
	var hints []string
	if req.SendHints {
		hints = append(hints, req.Hints...)
		if p.Corrector != nil {
			hints = append(hints, p.Corrector.Hints()...)
		}
	}

	var tr Transcript
	var err error
	if req.SendHints {
		if hstt, ok := p.STT.(HintableSTT); ok && len(hints) > 0 {
			tr, err = hstt.TranscribeWithHints(ctx, bytes.NewReader(audio), req.Language, hints)
		} else {
			tr, err = p.STT.Transcribe(ctx, bytes.NewReader(audio), req.Language)
		}
	} else {
		tr, err = p.STT.Transcribe(ctx, bytes.NewReader(audio), req.Language)
	}
	if err != nil {
		return res, fmt.Errorf("stt: %w", err)
	}
	res.Transcript = tr
	res.Timings.TranscriptReady = time.Now()
	res.Timings.STTMs = res.Timings.TranscriptReady.Sub(speechEnd).Milliseconds()

	corrStart := time.Now()
	corrected := tr.Text
	if p.Corrector != nil {
		corrected, res.Corrections = p.Corrector.Correct(tr.Text)
		if p.Logger != nil && corrected != tr.Text {
			p.Logger.Printf("voice: transcript corrected original=%q corrected=%q", tr.Text, corrected)
		}
	}
	res.CorrectedTranscript = corrected
	res.Transcript.Corrected = corrected
	res.Timings.CorrectionMs = time.Since(corrStart).Milliseconds()

	// Hard constraint: every transcribed query MUST pass through the existing
	// security gateway before reaching the LLM or target extraction.
	gw := gateway.New()
	queryEv := gw.ProcessQuery(req.Language, corrected)
	res.QueryEvidence = queryEv

	target, err := ResolveTarget(queryEv.Text, req.FallbackTarget, req.KnownPods, req.KnownContainers)
	if err != nil {
		return res, err
	}

	// Set up streaming early-TTS state: as soon as conclude completes with a
	// RootCause, synthesize Sentence 1 immediately while propose_fix & review_fix run.
	type earlyChunk struct {
		sentence string
		wav      []byte
		readyAt  time.Time
		err      error
	}
	var earlyOnce sync.Once
	var earlyCh chan earlyChunk
	var llmTokenOnce sync.Once
	var earlyMu sync.Mutex
	var earlyStarted bool
	var earlySentence string

	hooks := DiagnoseHooks{
		OnLLMFirstToken: func(ts time.Time) {
			llmTokenOnce.Do(func() {
				res.Timings.LLMFirstToken = ts
			})
		},
		OnSessionUpdate: func(snap model.Session) {
			if snap.RootCause == nil {
				return
			}
			s1 := SpokenRootCauseSentence(&snap)
			if s1 == "" {
				return
			}
			earlyOnce.Do(func() {
				// Hard constraint: redact before TTS even on the early sentence.
				redactedS1, _ := gw.RedactText(s1)
				if strings.TrimSpace(redactedS1) == "" {
					return
				}
				earlyMu.Lock()
				earlyStarted = true
				earlySentence = redactedS1
				earlyCh = make(chan earlyChunk, 1)
				earlyMu.Unlock()

				go func(text string, ch chan earlyChunk) {
					r, serr := p.TTS.Synthesize(ctx, text, req.Language)
					if serr != nil {
						ch <- earlyChunk{sentence: text, err: serr}
						return
					}
					b, rerr := io.ReadAll(io.LimitReader(r, 16<<20))
					ch <- earlyChunk{sentence: text, wav: b, readyAt: time.Now(), err: rerr}
				}(redactedS1, earlyCh)
			})
		},
	}

	diagStart := time.Now()
	var sess *model.Session
	if p.StreamDiagnose != nil {
		sess, err = p.StreamDiagnose(ctx, gw, target, queryEv, hooks)
	} else {
		sess, err = p.Diagnose(ctx, gw, target, queryEv)
	}
	res.Session = sess
	res.Timings.DiagnosisMs = time.Since(diagStart).Milliseconds()
	if err != nil && sess == nil {
		return res, err
	}

	summary := SpokenSummary(sess)
	res.SpokenSummary = summary

	// Hard constraint: every spoken response MUST pass through secret redaction
	// before TTS. A secret must never be spoken aloud, even partially.
	redacted, n := gw.RedactText(summary)
	res.RedactedSummary = redacted
	res.SummaryRedactions = n

	ttsStart := time.Now()
	var firstByteAt time.Time
	var clips [][]byte

	earlyMu.Lock()
	didEarly := earlyStarted
	earlyText := earlySentence
	earlyResultCh := earlyCh
	earlyMu.Unlock()

	sentences := SplitSentences(redacted)
	if len(sentences) == 0 {
		sentences = []string{redacted}
	}

	remaining := sentences
	if didEarly && earlyResultCh != nil && len(sentences) > 0 && sentences[0] == earlyText {
		res.StreamedEarly = true
		ec := <-earlyResultCh
		if ec.err != nil {
			return res, fmt.Errorf("tts (early): %w", ec.err)
		}
		firstByteAt = ec.readyAt
		clips = append(clips, ec.wav)
		if req.Play && p.Player != nil {
			if perr := p.Player.Play(ctx, bytes.NewReader(ec.wav)); perr != nil {
				return res, perr
			}
		}
		remaining = sentences[1:]
	}

	if len(remaining) > 0 {
		restWAV, restFirst, terr := p.synthesizeSentences(ctx, remaining, req.Language, req.Play)
		if terr != nil {
			return res, fmt.Errorf("tts: %w", terr)
		}
		if firstByteAt.IsZero() {
			firstByteAt = restFirst
		}
		clips = append(clips, restWAV)
	}

	var wavBytes []byte
	if len(clips) == 1 {
		wavBytes = clips[0]
	} else if len(clips) > 1 {
		wavBytes, err = ConcatWAV(clips...)
		if err != nil {
			return res, fmt.Errorf("tts concat: %w", err)
		}
	}

	res.AudioWAV = wavBytes
	res.Timings.FirstAudioByte = firstByteAt
	res.Timings.TTSMs = time.Since(ttsStart).Milliseconds()
	res.Timings.TimeToFirstAudioMs = firstByteAt.Sub(speechEnd).Milliseconds()
	if req.Play && p.Player != nil {
		res.Timings.PlaybackDone = time.Now()
	}
	res.Timings.TotalMs = time.Since(speechEnd).Milliseconds()
	return res, err
}

func (p *Pipeline) synthesizeSentences(ctx context.Context, sentences []string, lang string, play bool) ([]byte, time.Time, error) {
	if len(sentences) == 0 {
		return nil, time.Time{}, nil
	}

	type chunkResult struct {
		idx int
		wav []byte
		err error
	}
	results := make(chan chunkResult, len(sentences))
	// Synthesize sentence chunks concurrently so sentence 1 starts playing
	// immediately while later sentences finish synthesizing.
	for i, s := range sentences {
		go func(idx int, sentence string) {
			r, err := p.TTS.Synthesize(ctx, sentence, lang)
			if err != nil {
				results <- chunkResult{idx: idx, err: err}
				return
			}
			b, err := io.ReadAll(io.LimitReader(r, 16<<20))
			results <- chunkResult{idx: idx, wav: b, err: err}
		}(i, s)
	}

	ordered := make([][]byte, len(sentences))
	received := make([]bool, len(sentences))
	var firstByteAt time.Time
	nextToPlay := 0

	for count := 0; count < len(sentences); count++ {
		cr := <-results
		if cr.err != nil {
			return nil, firstByteAt, cr.err
		}
		if cr.idx == 0 || (firstByteAt.IsZero() && !received[0]) {
			firstByteAt = time.Now()
		}
		ordered[cr.idx] = cr.wav
		received[cr.idx] = true

		if play && p.Player != nil {
			for nextToPlay < len(sentences) && received[nextToPlay] {
				if err := p.Player.Play(ctx, bytes.NewReader(ordered[nextToPlay])); err != nil {
					return nil, firstByteAt, err
				}
				nextToPlay++
			}
		}
	}

	if len(ordered) == 1 {
		return ordered[0], firstByteAt, nil
	}
	merged, err := ConcatWAV(ordered...)
	if err != nil {
		return nil, firstByteAt, err
	}
	return merged, firstByteAt, nil
}
