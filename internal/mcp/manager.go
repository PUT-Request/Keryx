package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/keryx/voice/internal/config"
	"github.com/keryx/voice/internal/llm"
)

// Manager aggregates tools from multiple MCP servers and dispatches calls.
// It maps "server__tool" -> (client, original tool name) so the LLM sees
// a flat, uniquely-named tool list (OpenAI requires unique function names).
type Manager struct {
	mu      sync.RWMutex
	clients map[string]*Client // server name -> client
	tools   []llm.FunctionTool
	// qualified name -> server + original tool
	route map[string]route
}

type route struct {
	server string
	tool   string
	client *Client
}

// NewManager spawns all configured MCP servers, lists their tools, and builds
// the flat OpenAI-compatible tool list. Servers that fail to start are logged
// and skipped so one bad server never kills the voice harness.
func NewManager(cfgs []config.MCPConfig) (*Manager, error) {
	m := &Manager{
		clients: make(map[string]*Client),
		route:   make(map[string]route),
	}

	for _, sc := range cfgs {
		if sc.Command == "" {
			continue
		}
		c, err := NewClient(sc.Command, sc.Args, sc.Env)
		if err != nil {
			log.Printf("[mcp] %s failed to start: %v (skipped)", sc.Name, err)
			continue
		}
		m.clients[sc.Name] = c

		tools, err := c.ListTools()
		if err != nil {
			log.Printf("[mcp] %s list tools failed: %v (skipped)", sc.Name, err)
			c.Close()
			delete(m.clients, sc.Name)
			continue
		}

		for _, t := range tools {
			qname := sc.Name + "__" + t.Name
			params := t.InputSchema
			if len(params) == 0 {
				params = json.RawMessage(`{"type":"object","properties":{}}`)
			}
			m.tools = append(m.tools, llm.FunctionTool{
				Type: "function",
				Function: llm.FunctionDef{
					Name:        qname,
					Description: fmt.Sprintf("[%s] %s", sc.Name, t.Description),
					Parameters:  params,
				},
			})
			m.route[qname] = route{server: sc.Name, tool: t.Name, client: c}
		}
		log.Printf("[mcp] %s: %d tools", sc.Name, len(tools))
	}

	log.Printf("[mcp] total %d tools from %d servers", len(m.tools), len(m.clients))
	return m, nil
}

// Tools returns the flat OpenAI-compatible tool list (nil when no servers).
func (m *Manager) Tools() []llm.FunctionTool {
	if m == nil || len(m.tools) == 0 {
		return nil
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.tools
}

// HasTools reports whether any MCP tools are available.
func (m *Manager) HasTools() bool {
	return m != nil && len(m.tools) > 0
}

// Call dispatches a qualified "server__tool" call to the right MCP server.
// Arguments arrive as a JSON string from the LLM; unparseable args become {}.
func (m *Manager) Call(ctx context.Context, qualifiedName, argsJSON string) string {
	if m == nil {
		return "error: mcp not configured"
	}
	m.mu.RLock()
	r, ok := m.route[qualifiedName]
	m.mu.RUnlock()
	if !ok {
		return fmt.Sprintf("error: unknown tool %q", qualifiedName)
	}

	var args map[string]any
	if argsJSON == "" {
		args = map[string]any{}
	} else if err := json.Unmarshal([]byte(argsJSON), &args); err != nil {
		// Some models emit bare strings; wrap them.
		args = map[string]any{"input": argsJSON}
	}
	if args == nil {
		args = map[string]any{}
	}

	callCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	res, err := r.client.CallTool(callCtx, r.tool, args)
	if err != nil {
		return fmt.Sprintf("error calling %s: %v", qualifiedName, err)
	}

	out := ""
	for _, c := range res.Content {
		if c.Text != "" {
			if out != "" {
				out += "\n"
			}
			out += c.Text
		}
	}
	if out == "" {
		out = "(tool returned no text)"
	}
	if res.IsError {
		out = "tool error: " + out
	}

	// Cap tool output so a huge result can't blow the context window.
	const maxToolChars = 4000
	if len(out) > maxToolChars {
		out = out[:maxToolChars] + "\n...[truncated]"
	}
	return out
}

// Close shuts down all MCP servers.
func (m *Manager) Close() {
	if m == nil {
		return
	}
	for name, c := range m.clients {
		if err := c.Close(); err != nil {
			log.Printf("[mcp] close %s: %v", name, err)
		}
	}
}
