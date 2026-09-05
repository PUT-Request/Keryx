package server

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"sync"

	"github.com/keryx/voice/internal/config"
	"github.com/keryx/voice/internal/pipeline"
	"nhooyr.io/websocket"
)

// Server is the WebSocket + static file server.
type Server struct {
	cfg      *config.ServerConfig
	pipeline *pipeline.Pipeline
}

// NewServer creates a new server.
func NewServer(cfg *config.ServerConfig, p *pipeline.Pipeline) *Server {
	return &Server{
		cfg:      cfg,
		pipeline: p,
	}
}

// ListenAndServe starts the server.
func (s *Server) ListenAndServe() error {
	mux := http.NewServeMux()

	// WebSocket endpoint
	mux.HandleFunc("/ws", s.handleWebSocket)

	// Static files
	fs := http.FileServer(http.Dir("web"))
	mux.Handle("/", fs)

	addr := fmt.Sprintf(":%d", s.cfg.Port)
	log.Printf("[server] listening on http://localhost%s", addr)
	return http.ListenAndServe(addr, mux)
}

func (s *Server) handleWebSocket(w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		CompressionMode: websocket.CompressionDisabled,
	})
	if err != nil {
		log.Printf("[server] websocket accept error: %v", err)
		return
	}
	defer conn.Close(websocket.StatusNormalClosure, "closed")

	log.Printf("[server] client connected")

	// Set up pipeline callbacks
	var sendMu sync.Mutex

	s.pipeline.SetCallbacks(
		func(evt pipeline.Event) {
			sendMu.Lock()
			defer sendMu.Unlock()
			data, _ := json.Marshal(evt)
			conn.Write(r.Context(), websocket.MessageText, data)
		},
		func(audio []byte) {
			sendMu.Lock()
			defer sendMu.Unlock()
			conn.Write(r.Context(), websocket.MessageBinary, audio)
		},
	)

	// Reset pipeline for new session
	s.pipeline.Reset()

	// Send initial state
	stateMsg, _ := json.Marshal(pipeline.Event{Type: "state", State: pipeline.StateIdle})
	conn.Write(r.Context(), websocket.MessageText, stateMsg)

	// Read loop: browser sends binary PCM, we forward to STT bridge
	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		msgType, data, err := conn.Read(ctx)
		if err != nil {
			if websocket.CloseStatus(err) == websocket.StatusNormalClosure {
				log.Printf("[server] client disconnected gracefully")
			} else {
				log.Printf("[server] read error: %v", err)
			}
			return
		}

		switch msgType {
		case websocket.MessageBinary:
			// Binary = raw PCM16 audio from browser mic
			s.pipeline.FeedAudio(data)

		case websocket.MessageText:
			// JSON control messages
			var msg struct {
				Type string `json:"type"`
			}
			if err := json.Unmarshal(data, &msg); err != nil {
				continue
			}

			switch msg.Type {
			case "reset":
				s.pipeline.Reset()
			}
		}
	}
}
