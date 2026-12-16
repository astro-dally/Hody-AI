package voice

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

// WAVFormat describes PCM audio parameters.
type WAVFormat struct {
	SampleRate    int
	Channels      int
	BitsPerSample int
}

// DefaultWAVFormat is 16 kHz mono 16-bit PCM, the standard input for Whisper and Sarvam.
var DefaultWAVFormat = WAVFormat{SampleRate: 16000, Channels: 1, BitsPerSample: 16}

// EncodeWAV wraps signed 16-bit little-endian PCM samples in a standard RIFF WAVE header.
func EncodeWAV(samples []int16, sampleRate, channels int) []byte {
	if sampleRate <= 0 {
		sampleRate = DefaultWAVFormat.SampleRate
	}
	if channels <= 0 {
		channels = 1
	}
	dataBytes := len(samples) * 2
	buf := bytes.NewBuffer(make([]byte, 0, 44+dataBytes))
	buf.WriteString("RIFF")
	_ = binary.Write(buf, binary.LittleEndian, uint32(36+dataBytes))
	buf.WriteString("WAVE")
	buf.WriteString("fmt ")
	_ = binary.Write(buf, binary.LittleEndian, uint32(16)) // PCM fmt chunk size
	_ = binary.Write(buf, binary.LittleEndian, uint16(1))  // AudioFormat = PCM
	_ = binary.Write(buf, binary.LittleEndian, uint16(channels))
	_ = binary.Write(buf, binary.LittleEndian, uint32(sampleRate))
	byteRate := uint32(sampleRate * channels * 2)
	_ = binary.Write(buf, binary.LittleEndian, byteRate)
	_ = binary.Write(buf, binary.LittleEndian, uint16(channels*2)) // BlockAlign
	_ = binary.Write(buf, binary.LittleEndian, uint16(16))         // BitsPerSample
	buf.WriteString("data")
	_ = binary.Write(buf, binary.LittleEndian, uint32(dataBytes))
	for _, s := range samples {
		_ = binary.Write(buf, binary.LittleEndian, s)
	}
	return buf.Bytes()
}

// DecodeWAV parses a PCM16 RIFF/WAVE payload, tolerating extra metadata chunks
// (such as LIST/INFO) before or after fmt/data.
func DecodeWAV(data []byte) ([]int16, WAVFormat, error) {
	if len(data) < 44 || string(data[0:4]) != "RIFF" || string(data[8:12]) != "WAVE" {
		return nil, WAVFormat{}, errors.New("not a valid RIFF/WAVE file")
	}
	var fmtInfo WAVFormat
	var gotFmt bool
	var pcm []byte

	pos := 12
	for pos+8 <= len(data) {
		chunkID := string(data[pos : pos+4])
		chunkSize := int(binary.LittleEndian.Uint32(data[pos+4 : pos+8]))
		pos += 8
		if chunkSize < 0 || pos+chunkSize > len(data) {
			// Truncated data chunk is possible in some streaming headers; clamp for "data".
			if chunkID == "data" && pos < len(data) {
				chunkSize = len(data) - pos
			} else {
				break
			}
		}
		chunk := data[pos : pos+chunkSize]
		switch chunkID {
		case "fmt ":
			if len(chunk) < 16 {
				return nil, WAVFormat{}, errors.New("invalid WAV fmt chunk")
			}
			audioFormat := binary.LittleEndian.Uint16(chunk[0:2])
			if audioFormat != 1 {
				return nil, WAVFormat{}, fmt.Errorf("unsupported WAV format %d (only PCM=1 supported)", audioFormat)
			}
			fmtInfo.Channels = int(binary.LittleEndian.Uint16(chunk[2:4]))
			fmtInfo.SampleRate = int(binary.LittleEndian.Uint32(chunk[4:8]))
			fmtInfo.BitsPerSample = int(binary.LittleEndian.Uint16(chunk[14:16]))
			if fmtInfo.BitsPerSample != 16 {
				return nil, WAVFormat{}, fmt.Errorf("unsupported WAV bit depth %d (only 16-bit supported)", fmtInfo.BitsPerSample)
			}
			gotFmt = true
		case "data":
			pcm = chunk
		}
		pos += chunkSize
		if chunkSize%2 == 1 && pos < len(data) {
			pos++ // RIFF chunks are word-aligned
		}
	}
	if !gotFmt || pcm == nil {
		return nil, WAVFormat{}, errors.New("WAV missing fmt or data chunk")
	}
	n := len(pcm) / 2
	samples := make([]int16, n)
	for i := 0; i < n; i++ {
		samples[i] = int16(binary.LittleEndian.Uint16(pcm[2*i : 2*i+2]))
	}
	return samples, fmtInfo, nil
}

// ConcatWAV concatenates multiple PCM16 WAV clips that share format (or falls
// back to the first clip if formats differ).
func ConcatWAV(clips ...[]byte) ([]byte, error) {
	if len(clips) == 0 {
		return nil, errors.New("no audio clips to concatenate")
	}
	var all []int16
	var outFmt WAVFormat
	for i, c := range clips {
		if len(c) == 0 {
			continue
		}
		samples, f, err := DecodeWAV(c)
		if err != nil {
			if i == 0 {
				return nil, err
			}
			continue
		}
		if outFmt.SampleRate == 0 {
			outFmt = f
		}
		if f.SampleRate == outFmt.SampleRate && f.Channels == outFmt.Channels {
			all = append(all, samples...)
		}
	}
	if len(all) == 0 {
		return clips[0], nil
	}
	return EncodeWAV(all, outFmt.SampleRate, outFmt.Channels), nil
}

// GenerateToneWAV generates a valid 16 kHz mono PCM16 WAV sine wave for tests
// and offline evaluation harnesses.
func GenerateToneWAV(freqHz float64, durationMs int, amplitude float64) []byte {
	sr := DefaultWAVFormat.SampleRate
	n := sr * durationMs / 1000
	if n <= 0 {
		n = sr / 10
	}
	samples := make([]int16, n)
	for i := 0; i < n; i++ {
		v := amplitude * math.Sin(2*math.Pi*freqHz*float64(i)/float64(sr))
		if v > 1 {
			v = 1
		} else if v < -1 {
			v = -1
		}
		samples[i] = int16(v * 32767)
	}
	return EncodeWAV(samples, sr, 1)
}

// Recorder captures microphone audio until stop is closed or ctx is cancelled.
type Recorder interface {
	Record(ctx context.Context, stop <-chan struct{}) ([]byte, error)
}

// Player plays WAV audio bytes.
type Player interface {
	Play(ctx context.Context, wav io.Reader) error
}

// ExecRecorder records microphone audio via locally installed CLI tools
// (ffmpeg on macOS/Linux, or rec/arecord).
type ExecRecorder struct {
	OS       string
	LookPath func(string) (string, error)
}

// DefaultRecorder returns a platform-appropriate ExecRecorder.
func DefaultRecorder() *ExecRecorder {
	return &ExecRecorder{OS: runtime.GOOS, LookPath: exec.LookPath}
}

// Record captures 16 kHz mono WAV audio until stop is closed or ctx expires.
func (r *ExecRecorder) Record(ctx context.Context, stop <-chan struct{}) ([]byte, error) {
	look := r.LookPath
	if look == nil {
		look = exec.LookPath
	}
	goos := r.OS
	if goos == "" {
		goos = runtime.GOOS
	}

	tmp, err := os.CreateTemp("", "hody-mic-*.wav")
	if err != nil {
		return nil, err
	}
	path := tmp.Name()
	_ = tmp.Close()
	defer os.Remove(path)

	var bin string
	var args []string
	switch {
	case hasBin(look, "rec"):
		bin = "rec"
		args = []string{"-q", "-r", "16000", "-c", "1", "-b", "16", path}
	case goos == "darwin" && hasBin(look, "ffmpeg"):
		bin = "ffmpeg"
		args = []string{"-y", "-loglevel", "error", "-f", "avfoundation", "-i", ":0", "-ar", "16000", "-ac", "1", "-f", "wav", path}
	case goos == "linux" && hasBin(look, "arecord"):
		bin = "arecord"
		args = []string{"-q", "-f", "S16_LE", "-r", "16000", "-c", "1", path}
	case goos == "linux" && hasBin(look, "ffmpeg"):
		bin = "ffmpeg"
		args = []string{"-y", "-loglevel", "error", "-f", "alsa", "-i", "default", "-ar", "16000", "-ac", "1", "-f", "wav", path}
	default:
		return nil, errors.New("no microphone recorder found (install ffmpeg or sox, or pass --file query.wav)")
	}

	cmd := exec.Command(bin, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("starting %s: %w", bin, err)
	}

	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	select {
	case <-stop:
		_ = cmd.Process.Signal(os.Interrupt)
		<-done
	case <-ctx.Done():
		_ = cmd.Process.Kill()
		<-done
		return nil, ctx.Err()
	case err := <-done:
		if err != nil {
			return nil, fmt.Errorf("%s failed: %w (%s)", bin, err, strings.TrimSpace(stderr.String()))
		}
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(data) < 44 {
		return nil, errors.New("recorded audio is empty; check microphone permissions")
	}
	return data, nil
}

// ExecPlayer plays WAV audio using afplay (macOS) or aplay/paplay/ffplay (Linux).
type ExecPlayer struct {
	OS       string
	LookPath func(string) (string, error)
}

// DefaultPlayer returns a platform-appropriate ExecPlayer.
func DefaultPlayer() *ExecPlayer {
	return &ExecPlayer{OS: runtime.GOOS, LookPath: exec.LookPath}
}

// Play writes wav to a temporary file and plays it with the OS audio player.
func (p *ExecPlayer) Play(ctx context.Context, wav io.Reader) error {
	look := p.LookPath
	if look == nil {
		look = exec.LookPath
	}
	goos := p.OS
	if goos == "" {
		goos = runtime.GOOS
	}

	var bin string
	var argsPrefix []string
	switch {
	case goos == "darwin" && hasBin(look, "afplay"):
		bin = "afplay"
	case hasBin(look, "aplay"):
		bin = "aplay"
		argsPrefix = []string{"-q"}
	case hasBin(look, "paplay"):
		bin = "paplay"
	case hasBin(look, "ffplay"):
		bin = "ffplay"
		argsPrefix = []string{"-nodisp", "-autoexit", "-loglevel", "error"}
	default:
		return errors.New("no audio player found (afplay/aplay/paplay/ffplay)")
	}

	tmp, err := os.CreateTemp("", "hody-play-*.wav")
	if err != nil {
		return err
	}
	path := tmp.Name()
	defer os.Remove(path)
	if _, err := io.Copy(tmp, wav); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}

	args := append(argsPrefix, path)
	cmd := exec.CommandContext(ctx, bin, args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%s failed: %w (%s)", bin, err, strings.TrimSpace(string(out)))
	}
	return nil
}

func hasBin(look func(string) (string, error), name string) bool {
	_, err := look(name)
	return err == nil
}
