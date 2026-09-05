package pipeline

import (
	"context"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/keryx/voice/internal/audio"
	"github.com/keryx/voice/internal/config"
	"github.com/keryx/voice/internal/llm"
	"github.com/keryx/voice/internal/mcp"
	"github.com/keryx/voice/internal/stt"
	"github.com/keryx/voice/internal/tts"
)

// State represents the pipeline state for the UI.
type State string

const (
	StateIdle      State = "idle"
	StateListening State = "listening"
	StateThinking  State = "thinking"
	StateSpeaking  State = "speaking"
)

// Event is a message sent to the client.
type Event struct {
	Type  string `json:"type"`
	State State  `json:"state,omitempty"`
	Text  string `json:"text,omitempty"`
}

// Pipeline orchestrates STT -> LLM (+MCP tools) -> TTS streaming.
type Pipeline struct {
	sttBridge *stt.Bridge
	llmClient *llm.Client
	ttsBridge *tts.Bridge
	mcpMgr    *mcp.Manager
	cfg       *config.Config

	conversation []llm.Message
	mu           sync.Mutex

	// Callbacks
	onEvent func(Event)
	onAudio func([]byte)
}

// New creates a new pipeline. mcpMgr may be nil (no tools).
func New(
	sttBridge *stt.Bridge,
	llmClient *llm.Client,
	ttsBridge *tts.Bridge,
	mcpMgr *mcp.Manager,
	cfg *config.Config,
) *Pipeline {
	return &Pipeline{
		sttBridge:    sttBridge,
		llmClient:    llmClient,
		ttsBridge:    ttsBridge,
		mcpMgr:       mcpMgr,
		cfg:          cfg,
		conversation: make([]llm.Message, 0),
	}
}

// SetCallbacks sets the event and audio callbacks.
func (p *Pipeline) SetCallbacks(onEvent func(Event), onAudio func([]byte)) {
	p.onEvent = onEvent
	p.onAudio = onAudio
}

// buildSystemPrompt keeps answers voice-short and tells the model how to use tools.
func (p *Pipeline) buildSystemPrompt() string {
	base := "You are Keryx, a voice assistant. " +
		"Be VERY short: 1-2 sentences, max 40 words. " +
		"Plain text only, no markdown, no lists, no emoji. " +
		"This is spoken aloud, so be conversational."
	if p.mcpMgr != nil && p.mcpMgr.HasTools() {
		base += " You have tools for files, apps, and actions. " +
			"Use them when the user asks to do something, then reply in 1-2 short spoken sentences summarizing the result."
	}
	return base
}

// StartListening begins reading transcripts from the Swift STT bridge
// and feeds them through the LLM -> TTS pipeline.
func (p *Pipeline) StartListening() {
	go func() {
		for {
			transcript, err := p.sttBridge.ReadTranscript()
			if err != nil {
				// Don't kill the loop on transient errors — keep listening.
				log.Printf("[pipeline] STT read error: %v (retrying)", err)
				time.Sleep(200 * time.Millisecond)
				continue
			}

			if transcript.Error != "" {
				p.emitEvent(Event{Type: "error", Text: transcript.Error})
				continue
			}

			if transcript.Final && strings.TrimSpace(transcript.Text) != "" {
				log.Printf("[pipeline] transcript: %s", transcript.Text)
				p.emitEvent(Event{Type: "transcript", Text: transcript.Text})
				go p.processTranscript(transcript.Text)
			}
		}
	}()
}

// FeedAudio receives PCM audio from the client (16kHz mono int16 bytes)
// and forwards it to the Swift STT helper.
func (p *Pipeline) FeedAudio(pcm []byte) {
	p.emitState(StateListening)

	if err := p.sttBridge.SendAudio(pcm); err != nil {
		log.Printf("[pipeline] STT send error: %v", err)
	}
}

func (p *Pipeline) processTranscript(transcript string) {
	p.emitState(StateThinking)

	// Append user turn + trim context.
	p.mu.Lock()
	p.conversation = append(p.conversation, llm.Message{
		Role:    "user",
		Content: transcript,
	})
	maxPairs := p.cfg.LLM.ContextWindow / 4
	if maxPairs < 4 {
		maxPairs = 4
	}
	if len(p.conversation) > maxPairs*2 {
		p.conversation = p.conversation[len(p.conversation)-maxPairs*2:]
	}
	history := make([]llm.Message, len(p.conversation))
	copy(history, p.conversation)
	p.mu.Unlock()

	messages := make([]llm.Message, 0, len(history)+1)
	messages = append(messages, llm.Message{
		Role:    "system",
		Content: p.buildSystemPrompt(),
	})
	messages = append(messages, history...)

	var tools []llm.FunctionTool
	if p.mcpMgr != nil {
		tools = p.mcpMgr.Tools()
	}

	// Fast path: no tools -> stream tokens straight to TTS (lowest latency).
	if len(tools) == 0 {
		p.speakStreaming(messages)
		return
	}

	// Agentic path: tool loop (buffered), then speak final text.
	p.speakWithTools(messages, tools)
}

// speakStreaming streams the LLM response token-by-token into TTS.
func (p *Pipeline) speakStreaming(messages []llm.Message) {
	p.emitState(StateSpeaking)

	var sentence strings.Builder
	var full strings.Builder
	var wg sync.WaitGroup

	speak := func(text string) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p.synthesizeChunk(text)
		}()
	}

	res, err := p.llmClient.Stream(messages, nil, func(token string) {
		full.WriteString(token)
		sentence.WriteString(token)
		if hasSentenceBoundary(sentence.String()) {
			speak(sentence.String())
			sentence.Reset()
		}
	})
	if err != nil {
		log.Printf("[pipeline] LLM error: %v", err)
		p.emitEvent(Event{Type: "error", Text: err.Error()})
		p.emitState(StateIdle)
		return
	}

	if remaining := strings.TrimSpace(sentence.String()); remaining != "" {
		speak(remaining)
	}

	// Wait for all TTS audio to be handed to the client before going idle,
	// otherwise the UI stays muted and the second utterance never starts.
	wg.Wait()

	p.saveAssistant(res.Content)
	log.Printf("[pipeline] response: %s", truncate(res.Content, 100))
	p.emitState(StateIdle)
}

// speakWithTools runs up to 5 LLM->tool round trips, then speaks the final text.
func (p *Pipeline) speakWithTools(messages []llm.Message, tools []llm.FunctionTool) {
	turn := make([]llm.Message, len(messages))
	copy(turn, messages)

	var finalText string

	for i := 0; i < 5; i++ {
		res, err := p.llmClient.Complete(turn, tools)
		if err != nil {
			log.Printf("[pipeline] LLM error: %v", err)
			p.emitEvent(Event{Type: "error", Text: err.Error()})
			p.emitState(StateIdle)
			return
		}

		if len(res.ToolCalls) == 0 {
			finalText = res.Content
			turn = append(turn, llm.Message{Role: "assistant", Content: res.Content})
			break
		}

		// Record assistant tool-call turn.
		turn = append(turn, llm.Message{Role: "assistant", Content: res.Content, ToolCalls: res.ToolCalls})

		for _, tc := range res.ToolCalls {
			name := tc.Function.Name
			log.Printf("[pipeline] tool call: %s %s", name, truncate(tc.Function.Arguments, 120))
			p.emitEvent(Event{Type: "tool", Text: name})
			out := p.mcpMgr.Call(context.Background(), name, tc.Function.Arguments)
			log.Printf("[pipeline] tool result: %s", truncate(out, 120))
			turn = append(turn, llm.Message{
				Role:       "tool",
				Content:    out,
				ToolCallID: tc.ID,
			})
		}
	}

	if strings.TrimSpace(finalText) == "" {
		finalText = "Done."
	}

	// Persist the full turn (minus system prompt) to conversation history.
	p.mu.Lock()
	for _, m := range turn[len(messages):] {
		p.conversation = append(p.conversation, m)
	}
	p.mu.Unlock()

	// Speak final text sentence-by-sentence, in order.
	p.emitState(StateSpeaking)
	for _, s := range splitSentences(finalText) {
		p.synthesizeChunk(s)
	}
	log.Printf("[pipeline] response: %s", truncate(finalText, 100))
	p.emitState(StateIdle)
}

func (p *Pipeline) saveAssistant(content string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.conversation = append(p.conversation, llm.Message{
		Role:    "assistant",
		Content: content,
	})
}

func (p *Pipeline) synthesizeChunk(text string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}

	log.Printf("[pipeline] tts chunk: %s", truncate(text, 50))

	audioCh, errCh := p.ttsBridge.Synthesize(text)
	for chunk := range audioCh {
		pcm := audio.Float32ToInt16(chunk)
		if p.onAudio != nil {
			p.onAudio(pcm)
		}
	}

	if err := <-errCh; err != nil {
		log.Printf("[pipeline] TTS error: %v", err)
	}
}

func hasSentenceBoundary(s string) bool {
	s = strings.TrimSpace(s)
	if len(s) == 0 {
		return false
	}
	last := s[len(s)-1]
	return last == '.' || last == '!' || last == '?'
}

// splitSentences splits final tool-loop text into speakable chunks.
func splitSentences(s string) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '.' || s[i] == '!' || s[i] == '?' {
			chunk := strings.TrimSpace(s[start : i+1])
			if chunk != "" {
				out = append(out, chunk)
			}
			start = i + 1
		}
	}
	if rest := strings.TrimSpace(s[start:]); rest != "" {
		out = append(out, rest)
	}
	if len(out) == 0 && strings.TrimSpace(s) != "" {
		out = append(out, strings.TrimSpace(s))
	}
	return out
}

func (p *Pipeline) emitState(state State) {
	if p.onEvent != nil {
		p.onEvent(Event{Type: "state", State: state})
	}
}

func (p *Pipeline) emitEvent(evt Event) {
	if p.onEvent != nil {
		p.onEvent(evt)
	}
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

// Reset clears conversation history.
func (p *Pipeline) Reset() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.conversation = p.conversation[:0]
}
