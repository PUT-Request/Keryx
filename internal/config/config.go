package config

import (
	"os"

	"gopkg.in/yaml.v3"
)

type Config struct {
	LLM    LLMConfig    `yaml:"llm"`
	STT    STTConfig    `yaml:"stt"`
	TTS    TTSConfig    `yaml:"tts"`
	Server ServerConfig `yaml:"server"`
	MCP    []MCPConfig  `yaml:"mcp"`
}

type LLMConfig struct {
	Endpoint      string `yaml:"endpoint"`
	Model         string `yaml:"model"`
	APIKey        string `yaml:"api_key"`
	ContextWindow int    `yaml:"context_window"`
	MaxTokens     int    `yaml:"max_tokens"`
}

type STTConfig struct {
	Language string `yaml:"language"`
}

type TTSConfig struct {
	Voice string  `yaml:"voice"`
	Speed float32 `yaml:"speed"`
}

type ServerConfig struct {
	Port int `yaml:"port"`
}

type MCPConfig struct {
	Name    string            `yaml:"name"`
	Command string            `yaml:"command"`
	Args    []string          `yaml:"args"`
	Env     map[string]string `yaml:"env"`
}

func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	cfg := &Config{
		LLM: LLMConfig{
			ContextWindow: 4096,
			MaxTokens:     512,
		},
		STT: STTConfig{
			Language: "en",
		},
		TTS: TTSConfig{
			Voice: "af_heart",
			Speed: 1.0,
		},
		Server: ServerConfig{
			Port: 8080,
		},
	}

	if err := yaml.Unmarshal(data, cfg); err != nil {
		return nil, err
	}

	return cfg, nil
}
