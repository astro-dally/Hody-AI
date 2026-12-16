package voice

import (
	"errors"
	"math"
)

// ErrNoSpeech is returned when VAD detects no speech above the energy threshold.
var ErrNoSpeech = errors.New("no speech detected in audio")

// VADConfig configures energy-based Voice Activity Detection.
type VADConfig struct {
	EnergyThreshold float64 // normalized RMS threshold in [0, 1]; default 0.008
	FrameMs         int     // frame duration in ms; default 20
	MinSpeechMs     int     // minimum active speech duration; default 120
	PadMs           int     // silence padding kept before/after speech; default 150
}

// DefaultVADConfig uses conservative thresholds suited for speech recordings.
var DefaultVADConfig = VADConfig{
	EnergyThreshold: 0.008,
	FrameMs:         20,
	MinSpeechMs:     120,
	PadMs:           150,
}

// VADStats reports what TrimSilence observed and kept.
type VADStats struct {
	InputDurationMs  int     `json:"input_duration_ms"`
	OutputDurationMs int     `json:"output_duration_ms"`
	SpeechFrames     int     `json:"speech_frames"`
	TotalFrames      int     `json:"total_frames"`
	PeakRMS          float64 `json:"peak_rms"`
}

// TrimSilence applies energy-based VAD to a PCM16 WAV clip, trimming leading
// and trailing silence while keeping PadMs of context around speech.
func TrimSilence(wavData []byte, cfg VADConfig) ([]byte, VADStats, error) {
	if cfg.EnergyThreshold <= 0 {
		cfg.EnergyThreshold = DefaultVADConfig.EnergyThreshold
	}
	if cfg.FrameMs <= 0 {
		cfg.FrameMs = DefaultVADConfig.FrameMs
	}
	if cfg.MinSpeechMs <= 0 {
		cfg.MinSpeechMs = DefaultVADConfig.MinSpeechMs
	}
	if cfg.PadMs < 0 {
		cfg.PadMs = 0
	}

	samples, fmtInfo, err := DecodeWAV(wavData)
	if err != nil {
		return nil, VADStats{}, err
	}
	if len(samples) == 0 || fmtInfo.SampleRate <= 0 || fmtInfo.Channels <= 0 {
		return nil, VADStats{}, ErrNoSpeech
	}

	samplesPerFrame := (fmtInfo.SampleRate * cfg.FrameMs / 1000) * fmtInfo.Channels
	if samplesPerFrame <= 0 {
		samplesPerFrame = 1
	}

	totalFrames := (len(samples) + samplesPerFrame - 1) / samplesPerFrame
	stats := VADStats{
		InputDurationMs: len(samples) * 1000 / (fmtInfo.SampleRate * fmtInfo.Channels),
		TotalFrames:     totalFrames,
	}

	firstActive, lastActive := -1, -1
	activeFrames := 0
	for f := 0; f < totalFrames; f++ {
		start := f * samplesPerFrame
		end := start + samplesPerFrame
		if end > len(samples) {
			end = len(samples)
		}
		rms := frameRMS(samples[start:end])
		if rms > stats.PeakRMS {
			stats.PeakRMS = rms
		}
		if rms >= cfg.EnergyThreshold {
			activeFrames++
			if firstActive == -1 {
				firstActive = f
			}
			lastActive = f
		}
	}

	stats.SpeechFrames = activeFrames
	speechMs := activeFrames * cfg.FrameMs
	if firstActive == -1 || speechMs < cfg.MinSpeechMs {
		return nil, stats, ErrNoSpeech
	}

	padFrames := (cfg.PadMs + cfg.FrameMs - 1) / cfg.FrameMs
	startFrame := max(0, firstActive-padFrames)
	endFrame := min(totalFrames, lastActive+1+padFrames)

	startIdx := startFrame * samplesPerFrame
	endIdx := min(len(samples), endFrame*samplesPerFrame)
	trimmed := samples[startIdx:endIdx]
	stats.OutputDurationMs = len(trimmed) * 1000 / (fmtInfo.SampleRate * fmtInfo.Channels)
	return EncodeWAV(trimmed, fmtInfo.SampleRate, fmtInfo.Channels), stats, nil
}

func frameRMS(frame []int16) float64 {
	if len(frame) == 0 {
		return 0
	}
	var sum float64
	for _, s := range frame {
		n := float64(s) / 32768.0
		sum += n * n
	}
	return math.Sqrt(sum / float64(len(frame)))
}
