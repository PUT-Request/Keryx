package main

import (
	"flag"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/keryx/voice/internal/config"
	"github.com/keryx/voice/internal/llm"
	"github.com/keryx/voice/internal/mcp"
	"github.com/keryx/voice/internal/pipeline"
	"github.com/keryx/voice/internal/server"
	"github.com/keryx/voice/internal/stt"
	"github.com/keryx/voice/internal/tts"
)

func main() {
	configPath := flag.String("config", "config.yaml", "Path to config file")
	flag.Parse()

	// Load config
	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Fatalf("failed to load config: %v", err)
	}

	log.Println("Keryx voice harness starting...")

	// Find Swift STT helper binary
	sttBinary := findSTTBinary()

	// Initialize STT (SpeechAnalyzer via Swift helper)
	sttBridge, err := stt.NewBridge(sttBinary, cfg.STT)
	if err != nil {
		log.Fatalf("failed to init STT bridge: %v", err)
	}
	defer sttBridge.Close()

	// Initialize LLM client
	llmClient := llm.NewClient(cfg.LLM)
	log.Printf("[llm] endpoint=%s model=%s", cfg.LLM.Endpoint, cfg.LLM.Model)

	// Find Python and TTS worker
	pythonPath := findPython()
	workerScript := filepath.Join("internal", "tts", "worker.py")

	// Prefer venv Python if it exists
	venvPython := filepath.Join(".venv", "bin", "python")
	if _, err := os.Stat(venvPython); err == nil {
		pythonPath = venvPython
		log.Printf("[tts] using venv python: %s", pythonPath)
	}

	ttsBridge, err := tts.NewBridge(pythonPath, workerScript, cfg.TTS)
	if err != nil {
		log.Fatalf("failed to init TTS bridge: %v", err)
	}
	defer ttsBridge.Close()

	// Initialize MCP tool servers (optional; failures are non-fatal)
	var mcpMgr *mcp.Manager
	if len(cfg.MCP) > 0 {
		mcpMgr, _ = mcp.NewManager(cfg.MCP)
		defer mcpMgr.Close()
	} else {
		mcpMgr, _ = mcp.NewManager(nil)
	}

	// Create pipeline
	pipe := pipeline.New(sttBridge, llmClient, ttsBridge, mcpMgr, cfg)

	// Start reading STT transcripts
	pipe.StartListening()

	// Create server
	srv := server.NewServer(&cfg.Server, pipe)

	// Handle graceful shutdown
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigCh
		log.Println("shutting down...")
		ttsBridge.Close()
		sttBridge.Close()
		os.Exit(0)
	}()

	// Start server
	if err := srv.ListenAndServe(); err != nil {
		log.Fatalf("server error: %v", err)
	}
}

func findSTTBinary() string {
	// Check for built binary
	candidates := []string{
		"bin/keryx-stt",
		filepath.Join("internal", "stt", "swift", ".build", "release", "keryx-stt"),
		filepath.Join("internal", "stt", "swift", ".build", "debug", "keryx-stt"),
	}

	for _, path := range candidates {
		if _, err := os.Stat(path); err == nil {
			abs, _ := filepath.Abs(path)
			return abs
		}
	}

	// Try to build it
	log.Println("[stt] binary not found, attempting swift build...")
	buildCmd := exec.Command("swift", "build", "-c", "release")
	buildCmd.Dir = filepath.Join("internal", "stt", "swift")
	buildCmd.Stdout = os.Stdout
	buildCmd.Stderr = os.Stderr

	if err := buildCmd.Run(); err != nil {
		log.Fatalf("failed to build STT helper: %v\nRun manually: cd internal/stt/swift && swift build -c release", err)
	}

	abs, _ := filepath.Abs(filepath.Join("internal", "stt", "swift", ".build", "release", "keryx-stt"))
	return abs
}

func findPython() string {
	for _, p := range []string{"python3", "python"} {
		if path, err := exec.LookPath(p); err == nil {
			return path
		}
	}
	log.Fatal("python not found in PATH")
	return ""
}
