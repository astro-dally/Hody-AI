package eval

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"
	"time"

	"hody/internal/gateway"
	"hody/internal/llm"
	"hody/internal/model"
	"hody/internal/pipeline"
	"hody/internal/store"
	"hody/internal/tools"
	"hody/internal/voice"
)

// VoiceLanguages are the languages evaluated across all 12 scenarios.
var VoiceLanguages = []string{"en-IN", "hi-IN", "ta-IN"}

// VoiceQuerySpec defines spoken test queries and expected technical terms for
// one scenario across English, Hindi, and Tamil.
type VoiceQuerySpec struct {
	Scenario      string
	Queries       map[string]string
	MangledSTT    map[string]string
	ExpectedTerms []string
	Vocab         voice.Vocabulary
}

// DefaultVoiceSpecs maps each of the 12 evaluation scenarios to its spoken
// queries in en-IN, hi-IN, and ta-IN, plus realistic STT manglings to measure
// transcript correction impact.
func DefaultVoiceSpecs() map[string]VoiceQuerySpec {
	return map[string]VoiceQuerySpec{
		"docker-oom": {
			Scenario: "docker-oom",
			Queries: map[string]string{
				"en-IN": "Why did Docker container report-worker crash with OOMKilled?",
				"hi-IN": "Docker container report-worker OOMKilled से क्यों crash हुआ?",
				"ta-IN": "Docker container report-worker ஏன் OOMKilled ஆகி crash ஆனது?",
			},
			MangledSTT: map[string]string{
				"en-IN": "Why did Docker container report worker crash with ohm killed?",
				"hi-IN": "Docker container report worker ohm killed से क्यों crash हुआ?",
				"ta-IN": "Docker container report worker ஏன் ohm killed ஆகி crash ஆனது?",
			},
			ExpectedTerms: []string{"report-worker", "OOMKilled"},
			Vocab:         voice.Vocabulary{Containers: []string{"report-worker"}, Static: voice.StaticTerms},
		},
		"docker-command-not-found": {
			Scenario: "docker-command-not-found",
			Queries: map[string]string{
				"en-IN": "Why is Docker container api-gateway failing with exitCode 127?",
				"hi-IN": "Docker container api-gateway exitCode 127 पर क्यों fail हो रहा है?",
				"ta-IN": "Docker container api-gateway ஏன் exitCode 127 உடன் fail ஆகிறது?",
			},
			MangledSTT: map[string]string{
				"en-IN": "Why is Docker container api gateway failing with exit code 127?",
				"hi-IN": "Docker container api gateway exit code 127 पर क्यों fail हो रहा है?",
				"ta-IN": "Docker container api gateway ஏன் exit code 127 உடன் fail ஆகிறது?",
			},
			ExpectedTerms: []string{"api-gateway", "exitCode"},
			Vocab:         voice.Vocabulary{Containers: []string{"api-gateway"}, Static: voice.StaticTerms},
		},
		"docker-port-conflict": {
			Scenario: "docker-port-conflict",
			Queries: map[string]string{
				"en-IN": "Why cannot container web-frontend start on docker?",
				"hi-IN": "Docker container web-frontend start क्यों नहीं हो रहा है?",
				"ta-IN": "Docker container web-frontend ஏன் start ஆகவில்லை?",
			},
			MangledSTT: map[string]string{
				"en-IN": "Why cannot container web frontend start on docker?",
				"hi-IN": "Docker container web frontend start क्यों नहीं हो रहा है?",
				"ta-IN": "Docker container web frontend ஏன் start ஆகவில்லை?",
			},
			ExpectedTerms: []string{"web-frontend"},
			Vocab:         voice.Vocabulary{Containers: []string{"web-frontend"}, Static: voice.StaticTerms},
		},
		"docker-mount-permission": {
			Scenario: "docker-mount-permission",
			Queries: map[string]string{
				"en-IN": "Check why Docker container uploader fails to write to its volume.",
				"hi-IN": "Docker container uploader अपने volume में write क्यों नहीं कर पा रहा है?",
				"ta-IN": "Docker container uploader ஏன் volume இல் write செய்ய முடியவில்லை?",
			},
			MangledSTT: map[string]string{
				"en-IN": "Check why Docker container uploader fails to write to its volume.",
				"hi-IN": "Docker container uploader अपने volume में write क्यों नहीं कर पा रहा है?",
				"ta-IN": "Docker container uploader ஏன் volume இல் write செய்ய முடியவில்லை?",
			},
			ExpectedTerms: []string{"uploader"},
			Vocab:         voice.Vocabulary{Containers: []string{"uploader"}, Static: voice.StaticTerms},
		},
		"docker-missing-env": {
			Scenario: "docker-missing-env",
			Queries: map[string]string{
				"en-IN": "Why is container billing-api crashing after startup?",
				"hi-IN": "Container billing-api startup के बाद क्यों crash हो रहा है?",
				"ta-IN": "Container billing-api ஏன் startup ஆனதும் crash ஆகிறது?",
			},
			MangledSTT: map[string]string{
				"en-IN": "Why is container billing a p i crashing after startup?",
				"hi-IN": "Container billing a p i startup के बाद क्यों crash हो रहा है?",
				"ta-IN": "Container billing a p i ஏன் startup ஆனதும் crash ஆகிறது?",
			},
			ExpectedTerms: []string{"billing-api"},
			Vocab:         voice.Vocabulary{Containers: []string{"billing-api"}, Static: voice.StaticTerms},
		},
		"k8s-image-pull": {
			Scenario: "k8s-image-pull",
			Queries: map[string]string{
				"en-IN": "Why is pod catalog-6b8f9c7d4-q7x2m in namespace shop in ImagePullBackOff?",
				"hi-IN": "shop namespace में pod catalog-6b8f9c7d4-q7x2m ImagePullBackOff में क्यों है?",
				"ta-IN": "shop namespace இல் pod catalog-6b8f9c7d4-q7x2m ஏன் ImagePullBackOff இல் உள்ளது?",
			},
			MangledSTT: map[string]string{
				"en-IN": "Why is pod catalog in namespace shop in image pool back off?",
				"hi-IN": "shop namespace में pod catalog image pool back off में क्यों है?",
				"ta-IN": "shop namespace இல் pod catalog ஏன் image pool back off இல் உள்ளது?",
			},
			ExpectedTerms: []string{"catalog-6b8f9c7d4-q7x2m", "ImagePullBackOff"},
			Vocab:         voice.Vocabulary{Pods: []string{"catalog-6b8f9c7d4-q7x2m"}, Deployments: []string{"catalog"}, Namespaces: []string{"shop"}, Static: voice.StaticTerms},
		},
		"k8s-configmap-key-mismatch": {
			Scenario: "k8s-configmap-key-mismatch",
			Queries: map[string]string{
				"en-IN": "Why is pod orders-5c9d8f7b6-m4n8k in namespace shop failing with CreateContainerConfigError?",
				"hi-IN": "shop namespace में pod orders-5c9d8f7b6-m4n8k CreateContainerConfigError के साथ क्यों fail हो रहा है?",
				"ta-IN": "shop namespace இல் pod orders-5c9d8f7b6-m4n8k ஏன் CreateContainerConfigError உடன் fail ஆகிறது?",
			},
			MangledSTT: map[string]string{
				"en-IN": "Why is pod orders in namespace shop failing with create container config error?",
				"hi-IN": "shop namespace में pod orders create container config error के साथ क्यों fail हो रहा है?",
				"ta-IN": "shop namespace இல் pod orders ஏன் create container config error உடன் fail ஆகிறது?",
			},
			ExpectedTerms: []string{"orders-5c9d8f7b6-m4n8k", "CreateContainerConfigError"},
			Vocab:         voice.Vocabulary{Pods: []string{"orders-5c9d8f7b6-m4n8k"}, Deployments: []string{"orders"}, Namespaces: []string{"shop"}, Static: voice.StaticTerms},
		},
		"k8s-probe-wrong-port": {
			Scenario: "k8s-probe-wrong-port",
			Queries: map[string]string{
				"en-IN": "Why is pod web-7f6d5c4b3-z9y8x in namespace shop failing its livenessProbe?",
				"hi-IN": "shop namespace में pod web-7f6d5c4b3-z9y8x का livenessProbe क्यों fail हो रहा है?",
				"ta-IN": "shop namespace இல் pod web-7f6d5c4b3-z9y8x இன் livenessProbe ஏன் fail ஆகிறது?",
			},
			MangledSTT: map[string]string{
				"en-IN": "Why is pod web in namespace shop failing its liveness probe?",
				"hi-IN": "shop namespace में pod web का liveness probe क्यों fail हो रहा है?",
				"ta-IN": "shop namespace இல் pod web இன் liveness probe ஏன் fail ஆகிறது?",
			},
			ExpectedTerms: []string{"web-7f6d5c4b3-z9y8x", "livenessProbe"},
			Vocab:         voice.Vocabulary{Pods: []string{"web-7f6d5c4b3-z9y8x"}, Deployments: []string{"web"}, Namespaces: []string{"shop"}, Static: voice.StaticTerms},
		},
		"k8s-unschedulable": {
			Scenario: "k8s-unschedulable",
			Queries: map[string]string{
				"en-IN": "Why is pod trainer-8d7c6b5a4-k3j2h in namespace shop stuck in Pending Unschedulable?",
				"hi-IN": "shop namespace में pod trainer-8d7c6b5a4-k3j2h Pending Unschedulable में क्यों फंसा है?",
				"ta-IN": "shop namespace இல் pod trainer-8d7c6b5a4-k3j2h ஏன் Pending Unschedulable இல் உள்ளது?",
			},
			MangledSTT: map[string]string{
				"en-IN": "Why is pod trainer in namespace shop stuck in pending unschedulable?",
				"hi-IN": "shop namespace में pod trainer pending unschedulable में क्यों फंसा है?",
				"ta-IN": "shop namespace இல் pod trainer ஏன் pending unschedulable இல் உள்ளது?",
			},
			ExpectedTerms: []string{"trainer-8d7c6b5a4-k3j2h", "Pending", "Unschedulable"},
			Vocab:         voice.Vocabulary{Pods: []string{"trainer-8d7c6b5a4-k3j2h"}, Deployments: []string{"trainer"}, Namespaces: []string{"shop"}, Static: voice.StaticTerms},
		},
		"k8s-oom-after-rollout": {
			Scenario: "k8s-oom-after-rollout",
			Queries: map[string]string{
				"en-IN": "Why is pod search-6c5b4a3f2-p8q7r in namespace shop hitting CrashLoopBackOff and OOMKilled?",
				"hi-IN": "shop namespace में pod search-6c5b4a3f2-p8q7r CrashLoopBackOff और OOMKilled क्यों दे रहा है?",
				"ta-IN": "shop namespace இல் pod search-6c5b4a3f2-p8q7r ஏன் CrashLoopBackOff மற்றும் OOMKilled ஆகிறது?",
			},
			MangledSTT: map[string]string{
				"en-IN": "Why is pod search in namespace shop hitting crash lube back off and ohm killed?",
				"hi-IN": "shop namespace में pod search crash lube back off और ohm killed क्यों दे रहा है?",
				"ta-IN": "shop namespace இல் pod search ஏன் crash lube back off மற்றும் ohm killed ஆகிறது?",
			},
			ExpectedTerms: []string{"search-6c5b4a3f2-p8q7r", "CrashLoopBackOff", "OOMKilled"},
			Vocab:         voice.Vocabulary{Pods: []string{"search-6c5b4a3f2-p8q7r"}, Deployments: []string{"search"}, Namespaces: []string{"shop"}, Static: voice.StaticTerms},
		},
		"k8s-exit-126": {
			Scenario: "k8s-exit-126",
			Queries: map[string]string{
				"en-IN": "Check kubectl pod cron-runner-4b3a2c1d0-w5v4u in namespace shop crashing with exitCode 126.",
				"hi-IN": "shop namespace में kubectl से pod cron-runner-4b3a2c1d0-w5v4u exitCode 126 क्यों दे रहा है?",
				"ta-IN": "shop namespace இல் kubectl மூலம் pod cron-runner-4b3a2c1d0-w5v4u ஏன் exitCode 126 தருகிறது?",
			},
			MangledSTT: map[string]string{
				"en-IN": "Check cube cuddle pod cron runner in namespace shop crashing with exit code 126.",
				"hi-IN": "shop namespace में cube cuddle से pod cron runner exit code 126 क्यों दे रहा है?",
				"ta-IN": "shop namespace இல் cube cuddle மூலம் pod cron runner ஏன் exit code 126 தருகிறது?",
			},
			ExpectedTerms: []string{"kubectl", "cron-runner-4b3a2c1d0-w5v4u", "exitCode"},
			Vocab:         voice.Vocabulary{Pods: []string{"cron-runner-4b3a2c1d0-w5v4u"}, Deployments: []string{"cron-runner"}, Namespaces: []string{"shop"}, Static: voice.StaticTerms},
		},
		"k8s-no-findable-cause": {
			Scenario: "k8s-no-findable-cause",
			Queries: map[string]string{
				"en-IN": "Why did pod ledger-2e1d0c9b8-a1s2d in namespace shop exit?",
				"hi-IN": "shop namespace में pod ledger-2e1d0c9b8-a1s2d क्यों exit हुआ?",
				"ta-IN": "shop namespace இல் pod ledger-2e1d0c9b8-a1s2d ஏன் exit ஆனது?",
			},
			MangledSTT: map[string]string{
				"en-IN": "Why did pod ledger in namespace shop exit?",
				"hi-IN": "shop namespace में pod ledger क्यों exit हुआ?",
				"ta-IN": "shop namespace இல் pod ledger ஏன் exit ஆனது?",
			},
			ExpectedTerms: []string{"ledger-2e1d0c9b8-a1s2d"},
			Vocab:         voice.Vocabulary{Pods: []string{"ledger-2e1d0c9b8-a1s2d"}, Deployments: []string{"ledger"}, Namespaces: []string{"shop"}, Static: voice.StaticTerms},
		},
	}
}

// VoiceRunResult records the outcome and metrics for one scenario + language + provider.
type VoiceRunResult struct {
	Scenario            string  `json:"scenario"`
	Language            string  `json:"language"`
	Provider            string  `json:"provider"`
	AudioSource         string  `json:"audio_source"` // "recorded" or "tts"
	Pass                bool    `json:"pass"`
	RawTranscript       string  `json:"raw_transcript,omitempty"`
	CorrectedTranscript string  `json:"corrected_transcript,omitempty"`
	TermErrorsBefore    int     `json:"term_errors_before"`
	TermErrorsAfter     int     `json:"term_errors_after"`
	TermTotal           int     `json:"term_total"`
	TERBefore           float64 `json:"ter_before"`
	TERAfter            float64 `json:"ter_after"`
	STTMs               int64   `json:"stt_ms"`
	CorrectionMs        int64   `json:"correction_ms"`
	LLMMs               int64   `json:"llm_ms"`
	TTSMs               int64   `json:"tts_ms"`
	TTFAMs              int64   `json:"ttfa_ms"`
	TotalMs             int64   `json:"total_ms"`
	Error               string  `json:"error,omitempty"`
	Grade               Grade   `json:"grade"`
}

// LanguageEvalStats summarizes pass rate, TER, and stage latencies for one language under a provider.
type LanguageEvalStats struct {
	Passed     int                  `json:"passed"`
	Total      int                  `json:"total"`
	TermErrors int                  `json:"term_errors_before"`
	TermAfter  int                  `json:"term_errors_after"`
	TermTotal  int                  `json:"term_total"`
	TERBefore  float64              `json:"ter_before"`
	TERAfter   float64              `json:"ter_after"`
	STT        voice.LatencySummary `json:"stt,omitempty"`
	LLM        voice.LatencySummary `json:"llm,omitempty"`
	TTS        voice.LatencySummary `json:"tts,omitempty"`
	TTFA       voice.LatencySummary `json:"ttfa,omitempty"`
}

// VoiceProviderSummary summarizes all runs for one provider.
type VoiceProviderSummary struct {
	Provider    string                       `json:"provider"`
	Passed      int                          `json:"passed"`
	Total       int                          `json:"total"`
	ByLanguage  map[string]LanguageEvalStats `json:"by_language"`
	TermErrors  int                          `json:"term_errors_before"`
	TermAfter   int                          `json:"term_errors_after"`
	TermTotal   int                          `json:"term_total"`
	TERBefore   float64                      `json:"ter_before"`
	TERAfter    float64                      `json:"ter_after"`
	STT         voice.LatencySummary         `json:"stt,omitempty"`
	LLM         voice.LatencySummary         `json:"llm,omitempty"`
	TTS         voice.LatencySummary         `json:"tts,omitempty"`
	TTFA        voice.LatencySummary         `json:"ttfa"`
	FailureNote string                       `json:"failure_note,omitempty"`
}

// VoiceEvalReport holds the complete voice evaluation output.
type VoiceEvalReport struct {
	Timestamp string                 `json:"timestamp"`
	Mode      string                 `json:"mode"`
	Providers []VoiceProviderSummary `json:"providers"`
	Runs      []VoiceRunResult       `json:"runs"`
}

// VoiceEvalConfig configures RunVoiceEval.
type VoiceEvalConfig struct {
	ScenarioDir string
	AudioDir    string
	WorkDir     string
	Providers   []string // e.g. ["replay", "sarvam", "local"]
	Languages   []string // defaults to VoiceLanguages
	Live        bool
	SendHints   bool // opt-in: send cluster vocab hints to STT provider (default false)
	LLMConfig   llm.Config
	Factory     ToolFactory
	FindPod     PodFinder
	LocalURL    string
}

// LoadVoiceAudio loads a pre-recorded clip from <audioDir>/<lang>/<scenario>.wav
// if present, or synthesizes one with tts.
func LoadVoiceAudio(ctx context.Context, audioDir, lang, scenario string, tts voice.TextToSpeech, query string) ([]byte, string, error) {
	if audioDir != "" {
		clipPath := filepath.Join(audioDir, lang, scenario+".wav")
		if b, err := os.ReadFile(clipPath); err == nil && len(b) > 0 {
			return b, "recorded", nil
		}
	}
	if tts == nil {
		return voice.GenerateToneWAV(400, 280, 0.45), "tts", nil
	}
	r, err := tts.Synthesize(ctx, query, lang)
	if err != nil {
		return nil, "tts", err
	}
	b, err := io.ReadAll(io.LimitReader(r, 16<<20))
	return b, "tts", err
}

// RunVoiceEval executes all scenarios across languages and providers and
// records actual measured results (or real failure reasons when a provider is
// unavailable or unconfigured).
func RunVoiceEval(ctx context.Context, cfg VoiceEvalConfig) (VoiceEvalReport, error) {
	scs, err := LoadAll(cfg.ScenarioDir)
	if err != nil {
		return VoiceEvalReport{}, err
	}
	langs := cfg.Languages
	if len(langs) == 0 {
		langs = VoiceLanguages
	}
	providers := cfg.Providers
	if len(providers) == 0 {
		providers = []string{"replay"}
	}
	specs := DefaultVoiceSpecs()

	mode := "replay"
	if cfg.Live {
		mode = "live"
	}
	rep := VoiceEvalReport{
		Timestamp: time.Now().UTC().Format(time.RFC3339),
		Mode:      mode,
	}

	for _, provName := range providers {
		sum := VoiceProviderSummary{
			Provider:   provName,
			ByLanguage: map[string]LanguageEvalStats{},
		}
		var (
			ttfaSamples []int64
			sttSamples  []int64
			llmSamples  []int64
			ttsSamples  []int64
		)

		stt, tts, initErr := buildEvalProvider(provName, cfg.LocalURL)

		for _, lang := range langs {
			ls := LanguageEvalStats{}
			var langSTT, langLLM, langTTS, langTTFA []int64
			for _, sc := range scs {
				spec := specs[sc.Label.Name]
				query := spec.Queries[lang]
				if query == "" {
					query = fmt.Sprintf("Why is %s failing?", sc.Label.Target)
				}
				rawSTT := query
				if m, ok := spec.MangledSTT[lang]; ok && m != "" {
					rawSTT = m
				}

				ls.Total++
				sum.Total++

				if initErr != nil {
					if sum.FailureNote == "" {
						sum.FailureNote = initErr.Error()
					}
					rep.Runs = append(rep.Runs, VoiceRunResult{
						Scenario: sc.Label.Name,
						Language: lang,
						Provider: provName,
						Pass:     false,
						Error:    initErr.Error(),
					})
					continue
				}

				runSTT := stt
				if provName == "replay" {
					runSTT = scriptedVoiceSTT{transcript: rawSTT, lang: lang}
				}

				audioBytes, srcKind, aerr := LoadVoiceAudio(ctx, cfg.AudioDir, lang, sc.Label.Name, tts, query)
				if aerr != nil {
					if sum.FailureNote == "" {
						sum.FailureNote = aerr.Error()
					}
					rep.Runs = append(rep.Runs, VoiceRunResult{
						Scenario:    sc.Label.Name,
						Language:    lang,
						Provider:    provName,
						AudioSource: srcKind,
						Pass:        false,
						Error:       aerr.Error(),
					})
					continue
				}

				rr := runOneVoiceScenario(ctx, cfg, sc, spec, lang, provName, srcKind, audioBytes, runSTT, tts)
				rep.Runs = append(rep.Runs, rr)

				if rr.Pass {
					ls.Passed++
					sum.Passed++
				} else if sum.FailureNote == "" && rr.Error != "" {
					sum.FailureNote = rr.Error
				}
				ls.TermErrors += rr.TermErrorsBefore
				ls.TermAfter += rr.TermErrorsAfter
				ls.TermTotal += rr.TermTotal
				sum.TermErrors += rr.TermErrorsBefore
				sum.TermAfter += rr.TermErrorsAfter
				sum.TermTotal += rr.TermTotal
				if rr.STTMs > 0 || rr.Pass {
					langSTT = append(langSTT, rr.STTMs)
					sttSamples = append(sttSamples, rr.STTMs)
				}
				if rr.LLMMs > 0 || rr.Pass {
					langLLM = append(langLLM, rr.LLMMs)
					llmSamples = append(llmSamples, rr.LLMMs)
				}
				if rr.TTSMs > 0 || rr.Pass {
					langTTS = append(langTTS, rr.TTSMs)
					ttsSamples = append(ttsSamples, rr.TTSMs)
				}
				if rr.TTFAMs > 0 || rr.Pass {
					langTTFA = append(langTTFA, rr.TTFAMs)
					ttfaSamples = append(ttfaSamples, rr.TTFAMs)
				}
			}
			if ls.TermTotal > 0 {
				ls.TERBefore = float64(ls.TermErrors) / float64(ls.TermTotal)
				ls.TERAfter = float64(ls.TermAfter) / float64(ls.TermTotal)
			}
			ls.STT = voice.SummarizeLatency(langSTT)
			ls.LLM = voice.SummarizeLatency(langLLM)
			ls.TTS = voice.SummarizeLatency(langTTS)
			ls.TTFA = voice.SummarizeLatency(langTTFA)
			sum.ByLanguage[lang] = ls
		}

		if sum.TermTotal > 0 {
			sum.TERBefore = float64(sum.TermErrors) / float64(sum.TermTotal)
			sum.TERAfter = float64(sum.TermAfter) / float64(sum.TermTotal)
		}
		sum.STT = voice.SummarizeLatency(sttSamples)
		sum.LLM = voice.SummarizeLatency(llmSamples)
		sum.TTS = voice.SummarizeLatency(ttsSamples)
		sum.TTFA = voice.SummarizeLatency(ttfaSamples)
		rep.Providers = append(rep.Providers, sum)
	}

	return rep, nil
}

func buildEvalProvider(name, localURL string) (voice.SpeechToText, voice.TextToSpeech, error) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "replay":
		return nil, &recordingTTS{}, nil
	case "sarvam":
		return voice.NewProviders(voice.Config{STTProvider: voice.ProviderSarvam, TTSProvider: voice.ProviderSarvam})
	case "local", "whisper", "piper":
		return voice.NewProviders(voice.Config{STTProvider: voice.ProviderWhisper, TTSProvider: voice.ProviderPiper, LocalURL: localURL})
	default:
		return nil, nil, fmt.Errorf("unknown voice eval provider %q", name)
	}
}

func runOneVoiceScenario(
	ctx context.Context,
	cfg VoiceEvalConfig,
	sc Scenario,
	spec VoiceQuerySpec,
	lang, provName, srcKind string,
	audioBytes []byte,
	stt voice.SpeechToText,
	tts voice.TextToSpeech,
) VoiceRunResult {
	out := VoiceRunResult{
		Scenario:    sc.Label.Name,
		Language:    lang,
		Provider:    provName,
		AudioSource: srcKind,
	}

	var evalRes Result
	corrector := voice.NewTermCorrector(spec.Vocab, 0)

	vp := &voice.Pipeline{
		STT:       stt,
		TTS:       tts,
		VAD:       voice.DefaultVADConfig,
		Corrector: corrector,
		StreamDiagnose: func(ctx context.Context, gw *gateway.Gateway, target model.Target, queryEv model.Evidence, hooks voice.DiagnoseHooks) (*model.Session, error) {
			reqDir := filepath.Join(cfg.WorkDir, provName, lang, sc.Label.Name, "requests")
			workScenario := filepath.Join(cfg.WorkDir, provName, lang)

			if cfg.Live {
				liveSc := sc
				if liveSc.Label.LiveSelector != "" && liveSc.Label.Target.Platform == model.PlatformK8s && cfg.FindPod != nil {
					pod, err := cfg.FindPod(ctx, liveSc.Label.Target.Namespace, liveSc.Label.LiveSelector)
					if err != nil {
						return nil, fmt.Errorf("finding live pod: %w", err)
					}
					liveSc.Label.Target.Pod = pod
					target.Pod = pod
				}
				lcfg := cfg.LLMConfig
				lcfg.Canaries, lcfg.RecordDir = liveSc.Label.Canaries, reqDir
				lcfg.OnFirstToken = hooks.OnLLMFirstToken
				client, err := llm.New(lcfg)
				if err != nil {
					return nil, err
				}
				list, err := cfg.Factory(target)
				if err != nil {
					return nil, err
				}
				reg := tools.NewRegistry(gw, target, list...)
				st, err := store.Open(filepath.Join(workScenario, sc.Label.Name))
				if err != nil {
					return nil, err
				}
				s := pipeline.NewSession(target)
				s.Query = &queryEv
				err = pipeline.New(pipeline.Deps{Tools: reg, LLM: client, Gateway: gw, Store: st, Notify: hooks.OnSessionUpdate}).Run(ctx, s)
				evalRes = Result{Scenario: liveSc, Session: s, RunErr: err, RequestDir: reqDir}
				return s, err
			}

			srv := llm.NewReplay(sc.Script)
			defer srv.Close()
			reg := tools.NewRegistry(gw, target, tools.Replayed(tools.Specs(target.Platform), sc.Dir, sc.Recordings)...)
			client, err := llm.New(llm.Config{
				BaseURL:      srv.URL,
				Model:        "replay",
				Canaries:     sc.Label.Canaries,
				RecordDir:    reqDir,
				OnFirstToken: hooks.OnLLMFirstToken,
			})
			if err != nil {
				return nil, err
			}
			st, err := store.Open(filepath.Join(workScenario, sc.Label.Name))
			if err != nil {
				return nil, err
			}
			s := pipeline.NewSession(target)
			s.Query = &queryEv
			err = pipeline.New(pipeline.Deps{Tools: reg, LLM: client, Gateway: gw, Store: st, Notify: hooks.OnSessionUpdate}).Run(ctx, s)
			srv.Close()
			evalRes = Result{
				Scenario:   sc,
				Session:    s,
				RunErr:     err,
				RequestDir: reqDir,
				Missing:    srv.Missing,
				Unused:     srv.Unused(),
			}
			return s, err
		},
	}

	res, err := vp.Run(ctx, voice.Request{
		AudioWAV:        audioBytes,
		Language:        lang,
		FallbackTarget:  sc.Label.Target,
		SendHints:       cfg.SendHints,
		KnownPods:       spec.Vocab.Pods,
		KnownContainers: spec.Vocab.Containers,
	})
	out.RawTranscript = res.Transcript.Text
	out.CorrectedTranscript = res.CorrectedTranscript
	out.STTMs = res.Timings.STTMs
	out.CorrectionMs = res.Timings.CorrectionMs
	out.LLMMs = res.Timings.DiagnosisMs
	out.TTSMs = res.Timings.TTSMs
	out.TTFAMs = res.Timings.TimeToFirstAudioMs
	out.TotalMs = res.Timings.TotalMs

	bErrs, totalTerms, terB := voice.TermErrorRate(spec.ExpectedTerms, out.RawTranscript)
	aErrs, _, terA := voice.TermErrorRate(spec.ExpectedTerms, out.CorrectedTranscript)
	out.TermErrorsBefore = bErrs
	out.TermErrorsAfter = aErrs
	out.TermTotal = totalTerms
	out.TERBefore = terB
	out.TERAfter = terA

	if err != nil && evalRes.Session == nil {
		out.Error = err.Error()
		return out
	}

	g := GradeResult(evalRes, cfg.Live)
	// Enforce spoken secret redaction check in voice eval as well.
	noSpeechLeak := true
	for _, canary := range sc.Label.Canaries {
		if containsSecretMaterial(res.RedactedSummary, canary) {
			noSpeechLeak = false
		}
	}
	g.Checks = append(g.Checks, Check{Name: "no canary in spoken TTS summary", Pass: noSpeechLeak})
	g = finish(g)

	out.Grade = g
	out.Pass = g.Pass
	if err != nil {
		out.Error = err.Error()
	}
	return out
}

// WriteVoiceMarkdown writes a structured markdown results report (per-provider
// pass rates, TER before/after correction, and TTFA p50/p95).
func WriteVoiceMarkdown(w io.Writer, rep VoiceEvalReport) {
	fmt.Fprintf(w, "# Voice Evaluation Results (%s mode)\n\n", rep.Mode)
	fmt.Fprintf(w, "Timestamp: `%s`\n\n", rep.Timestamp)
	fmt.Fprintln(w, "| Provider | en-IN Pass | hi-IN Pass | ta-IN Pass | Overall | TER Before | TER After | TTFA p50 | TTFA p95 | Status |")
	fmt.Fprintln(w, "|---|---|---|---|---|---|---|---|---|---|")

	for _, p := range rep.Providers {
		en := p.ByLanguage["en-IN"]
		hi := p.ByLanguage["hi-IN"]
		ta := p.ByLanguage["ta-IN"]
		terBefore := "n/a"
		terAfter := "n/a"
		if p.TermTotal > 0 {
			terBefore = fmt.Sprintf("%.1f%%", p.TERBefore*100)
			terAfter = fmt.Sprintf("%.1f%%", p.TERAfter*100)
		}
		p50 := "n/a"
		p95 := "n/a"
		if p.TTFA.Count > 0 {
			p50 = fmt.Sprintf("%d ms", p.TTFA.P50Ms)
			p95 = fmt.Sprintf("%d ms", p.TTFA.P95Ms)
		}
		status := "PASS"
		if p.Passed < p.Total {
			status = "FAIL"
			if p.FailureNote != "" {
				status += ": " + strings.ReplaceAll(p.FailureNote, "|", "/")
			}
		}
		fmt.Fprintf(w, "| %s | %d/%d | %d/%d | %d/%d | %d/%d | %s | %s | %s | %s | %s |\n",
			p.Provider, en.Passed, en.Total, hi.Passed, hi.Total, ta.Passed, ta.Total,
			p.Passed, p.Total, terBefore, terAfter, p50, p95, status)
	}

	fmt.Fprintln(w)
	fmt.Fprintln(w, "### Per-Language Breakdown")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "| Provider | Language | Pass Rate | TER Before (Errors/Terms) | TER After (Errors/Terms) | STT p50/p95 | LLM p50/p95 | TTS p50/p95 | TTFA p50/p95 |")
	fmt.Fprintln(w, "|---|---|---|---|---|---|---|---|---|")
	fmtLatencyPair := func(s voice.LatencySummary) string {
		if s.Count == 0 {
			return "n/a"
		}
		return fmt.Sprintf("%d / %d ms", s.P50Ms, s.P95Ms)
	}
	for _, p := range rep.Providers {
		for _, lang := range VoiceLanguages {
			ls, ok := p.ByLanguage[lang]
			if !ok {
				continue
			}
			tb, ta := "n/a", "n/a"
			if ls.TermTotal > 0 {
				tb = fmt.Sprintf("%.1f%% (%d/%d)", ls.TERBefore*100, ls.TermErrors, ls.TermTotal)
				ta = fmt.Sprintf("%.1f%% (%d/%d)", ls.TERAfter*100, ls.TermAfter, ls.TermTotal)
			}
			fmt.Fprintf(w, "| %s | %s | %d/%d | %s | %s | %s | %s | %s | %s |\n",
				p.Provider, lang, ls.Passed, ls.Total, tb, ta,
				fmtLatencyPair(ls.STT), fmtLatencyPair(ls.LLM), fmtLatencyPair(ls.TTS), fmtLatencyPair(ls.TTFA))
		}
	}

	fmt.Fprintln(w)
	tw := tabwriter.NewWriter(w, 2, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "PROVIDER\tLANG\tSCENARIO\tSOURCE\tTER BEFORE\tTER AFTER\tSTT(ms)\tLLM(ms)\tTTS(ms)\tTTFA(ms)\tRESULT")
	for _, r := range rep.Runs {
		res := "PASS"
		if !r.Pass {
			res = "FAIL"
			if r.Error != "" {
				res += ": " + r.Error
			}
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%.0f%%\t%.0f%%\t%d\t%d\t%d\t%d\t%s\n",
			r.Provider, r.Language, r.Scenario, r.AudioSource, r.TERBefore*100, r.TERAfter*100, r.STTMs, r.LLMMs, r.TTSMs, r.TTFAMs, res)
	}
	tw.Flush()
}

// MarshalVoiceJSON encodes VoiceEvalReport as indented JSON.
func MarshalVoiceJSON(rep VoiceEvalReport) ([]byte, error) {
	return json.MarshalIndent(rep, "", "  ")
}
