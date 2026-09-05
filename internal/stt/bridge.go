package stt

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

// Bridge manages a long-running Swift SpeechAnalyzer subprocess.
type Bridge struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout *bufio.Reader
	mu     sync.Mutex
	cfg    config.STTConfig
}

// NewBridge spawns the Swift STT helper.
func NewBridge(helperPath string, cfg config.STTConfig) (*Bridge, error) {
	cmd := exec.Command(helperPath)

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("stt stdin pipe: %w", err)
	}

	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("stt stdout pipe: %w", err)
	}

	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		return nil, fmt.Errorf("stt stderr pipe: %w", err)
	}

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("stt start: %w", err)
	}

	// Log stderr in background
	go func() {
		scanner := bufio.NewScanner(stderrPipe)
		for scanner.Scan() {
			log.Printf("[stt-worker] %s", scanner.Text())
		}
	}()

	b := &Bridge{
		cmd:    cmd,
		stdin:  stdin,
		stdout: bufio.NewReaderSize(stdoutPipe, 1024*1024),
		cfg:    cfg,
	}

	// Wait for ready signal
	if err := b.readReady(); err != nil {
		return nil, fmt.Errorf("stt worker not ready: %w", err)
	}

	log.Printf("[stt] swift helper ready")
	return b, nil
}

func (b *Bridge) readReady() error {
	msgType, err := b.readFrame()
	if err != nil {
		return err
	}

	var msg struct {
		Type  string `json:"type"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(msgType, &msg); err != nil {
		return fmt.Errorf("invalid ready message: %w", err)
	}

	if msg.Type == "error" {
		return fmt.Errorf("stt init error: %s", msg.Error)
	}
	if msg.Type != "ready" {
		return fmt.Errorf("expected ready, got: %s", msg.Type)
	}
	return nil
}

func (b *Bridge) readFrame() ([]byte, error) {
	var length uint32
	if err := binary.Read(b.stdout, binary.BigEndian, &length); err != nil {
		return nil, fmt.Errorf("read frame length: %w", err)
	}

	if length > 10*1024*1024 {
		return nil, fmt.Errorf("frame too large: %d", length)
	}

	data := make([]byte, length)
	if _, err := io.ReadFull(b.stdout, data); err != nil {
		return nil, fmt.Errorf("read frame data: %w", err)
	}

	return data, nil
}

// SendAudio sends PCM16 audio (16kHz mono) to the Swift helper.
func (b *Bridge) SendAudio(pcm []byte) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	// Write 4-byte big-endian length
	if err := binary.Write(b.stdin, binary.BigEndian, uint32(len(pcm))); err != nil {
		return err
	}
	_, err := b.stdin.Write(pcm)
	return err
}

// Transcript result from the Swift helper.
type Transcript struct {
	Text  string `json:"text"`
	Final bool   `json:"final"`
	Error string `json:"error"`
}

// ReadTranscript reads the next transcript result from stdout (blocking).
func (b *Bridge) ReadTranscript() (*Transcript, error) {
	data, err := b.readFrame()
	if err != nil {
		return nil, err
	}

	var msg struct {
		Type  string `json:"type"`
		Text  string `json:"text"`
		Final bool   `json:"final"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(data, &msg); err != nil {
		return nil, fmt.Errorf("invalid transcript frame: %w", err)
	}

	if msg.Type == "error" {
		return nil, fmt.Errorf("stt error: %s", msg.Error)
	}

	return &Transcript{
		Text:  msg.Text,
		Final: msg.Final,
	}, nil
}

// Close terminates the Swift subprocess.
func (b *Bridge) Close() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.stdin.Close()
	return b.cmd.Process.Kill()
}
