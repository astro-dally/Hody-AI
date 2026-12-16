package voice

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"time"

	"hody/internal/gateway"
	"hody/internal/model"
)

// Timings captures millisecond-level voice pipeline latencies.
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

// DiagnoseFunc runs the Hody diagnosis pipeline for a target and a
// gateway-processed query evidence item.
type DiagnoseFunc func(ctx context.Context, gw *gateway.Gateway, target model.Target, queryEv model.Evidence) (*model.Session, error)

// Request describes one voice diagnosis invocation.
type Request struct {
	AudioWAV        []byte
	Language        string
	FallbackTarget  model.Target
	SkipVAD         bool
	Play            bool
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
	STT       SpeechToText
	TTS       TextToSpeech
	VAD       VADConfig
	Corrector Corrector
	Player    Player
	Logger    *log.Logger
	Diagnose  DiagnoseFunc
}

// Run executes the end-to-end voice pipeline on one audio query.
func (p *Pipeline) Run(ctx context.Context, req Request) (Result, error) {
	var res Result
	if p.STT == nil || p.TTS == nil || p.Diagnose == nil {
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

	// Collect hints from Corrector + Request.
	hints := append([]string(nil), req.Hints...)
	if p.Corrector != nil {
		hints = append(hints, p.Corrector.Hints()...)
	}

	var tr Transcript
	var err error
	if hstt, ok := p.STT.(HintableSTT); ok && len(hints) > 0 {
		tr, err = hstt.TranscribeWithHints(ctx, bytes.NewReader(audio), req.Language, hints)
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

	diagStart := time.Now()
	sess, err := p.Diagnose(ctx, gw, target, queryEv)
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
	wavBytes, firstByteAt, err := p.synthesizeSentences(ctx, redacted, req.Language, req.Play)
	if err != nil {
		return res, fmt.Errorf("tts: %w", err)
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

func (p *Pipeline) synthesizeSentences(ctx context.Context, text, lang string, play bool) ([]byte, time.Time, error) {
	sentences := SplitSentences(text)
	if len(sentences) == 0 {
		sentences = []string{text}
	}

	type chunkResult struct {
		idx int
		wav []byte
		err error
	}
	results := make(chan chunkResult, len(sentences))
	// Synthesize sentence chunks concurrently so sentence 1 starts playing/arriving
	// as early as possible while later sentences finish synthesizing.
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
		if cr.idx == 0 || firstByteAt.IsZero() {
			if cr.idx == 0 || !received[0] {
				firstByteAt = time.Now()
			}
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
