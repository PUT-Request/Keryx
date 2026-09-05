package tts

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os/exec"
	"sync"

	"github.com/keryx/voice/internal/config"
)

// Bridge manages a long-running Python subprocess for Kokoro TTS.
type Bridge struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout *bufio.Reader
	stderr io.ReadCloser
	mu     sync.Mutex
	cfg    config.TTSConfig
}

// NewBridge spawns the Python TTS worker.
func NewBridge(pythonPath, workerScript string, cfg config.TTSConfig) (*Bridge, error) {
	cmd := exec.Command(pythonPath, workerScript)

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("tts stdin pipe: %w", err)
	}

	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("tts stdout pipe: %w", err)
	}

	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		return nil, fmt.Errorf("tts stderr pipe: %w", err)
	}

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("tts start: %w", err)
	}

	// Log stderr in background
	go func() {
		scanner := bufio.NewScanner(stderrPipe)
		for scanner.Scan() {
			log.Printf("[tts-worker] %s", scanner.Text())
		}
	}()

	b := &Bridge{
		cmd:    cmd,
		stdin:  stdin,
		stdout: bufio.NewReaderSize(stdoutPipe, 1024*1024),
		stderr: stderrPipe,
		cfg:    cfg,
	}

	// Wait for ready signal
	if err := b.readReady(); err != nil {
		return nil, fmt.Errorf("tts worker not ready: %w", err)
	}

	log.Printf("[tts] python worker ready (voice=%s)", cfg.Voice)
	return b, nil
}

type ttsRequest struct {
	Text  string  `json:"text"`
	Voice string  `json:"voice"`
	Speed float32 `json:"speed"`
}

func (b *Bridge) readReady() error {
	msgType, err := b.readFrame()
	if err != nil {
		return err
	}

	var msg struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(msgType, &msg); err != nil {
		return fmt.Errorf("invalid ready message: %w", err)
	}

	if msg.Type != "ready" {
		return fmt.Errorf("expected ready, got: %s", msg.Type)
	}
	return nil
}

func (b *Bridge) readFrame() ([]byte, error) {
	// Read 4-byte big-endian length
	var length uint32
	if err := binary.Read(b.stdout, binary.BigEndian, &length); err != nil {
		return nil, fmt.Errorf("read frame length: %w", err)
	}

	if length > 10*1024*1024 { // 10MB max
		return nil, fmt.Errorf("frame too large: %d", length)
	}

	data := make([]byte, length)
	if _, err := io.ReadFull(b.stdout, data); err != nil {
		return nil, fmt.Errorf("read frame data: %w", err)
	}

	return data, nil
}

// Synthesize sends text to Kokoro and returns audio PCM chunks via channel.
// Returns a channel that yields float32 PCM at 24kHz, closed when done.
func (b *Bridge) Synthesize(text string) (<-chan []float32, <-chan error) {
	audioCh := make(chan []float32, 16)
	errCh := make(chan error, 1)

	go func() {
		defer close(audioCh)
		defer close(errCh)

		b.mu.Lock()
		defer b.mu.Unlock()

		// Send request
		req := ttsRequest{
			Text:  text,
			Voice: b.cfg.Voice,
			Speed: b.cfg.Speed,
		}

		reqBytes, _ := json.Marshal(req)
		if err := b.writeFrame(reqBytes); err != nil {
			errCh <- fmt.Errorf("send request: %w", err)
			return
		}

		// Read audio chunks until "done"
		for {
			data, err := b.readFrame()
			if err != nil {
				errCh <- fmt.Errorf("read frame: %w", err)
				return
			}

			// Check if it's a JSON control frame
			if len(data) > 0 && data[0] == '{' {
				var control struct {
					Type string `json:"type"`
				}
				if json.Unmarshal(data, &control) == nil && control.Type == "done" {
					return
				}
				// Could be error
				var errResp struct {
					Type  string `json:"type"`
					Error string `json:"error"`
				}
				if json.Unmarshal(data, &errResp) == nil && errResp.Error != "" {
					errCh <- fmt.Errorf("tts error: %s", errResp.Error)
					return
				}
				continue
			}

			// Convert int16 PCM bytes to float32
			samples := make([]float32, len(data)/2)
			for i := range samples {
				s := int16(binary.LittleEndian.Uint16(data[i*2:]))
				samples[i] = float32(s) / 32768.0
			}

			audioCh <- samples
		}
	}()

	return audioCh, errCh
}

func (b *Bridge) writeFrame(data []byte) error {
	// Write 4-byte big-endian length
	if err := binary.Write(b.stdin, binary.BigEndian, uint32(len(data))); err != nil {
		return err
	}
	_, err := b.stdin.Write(data)
	return err
}

// Close terminates the Python subprocess.
func (b *Bridge) Close() error {
	b.mu.Lock()
	defer b.mu.Unlock()

	// Send quit signal
	quitMsg, _ := json.Marshal(map[string]string{"type": "quit"})
	b.writeFrame(quitMsg)

	b.stdin.Close()
	return b.cmd.Process.Kill()
}
