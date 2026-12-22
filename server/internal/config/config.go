package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

type Config struct {
	Listen   string `yaml:"listen"`
	DevToken string `yaml:"dev_token"`
	DB       DB     `yaml:"db"`
	LLM      LLM    `yaml:"llm"`
	TTS      TTS    `yaml:"tts"`
	Path     string `yaml:"-"`
}

type DB struct {
	Path string `yaml:"path"`
}

type LLM struct {
	Provider    string  `yaml:"provider"`
	BaseURL     string  `yaml:"base_url"`
	Model       string  `yaml:"model"`
	APIKey      string  `yaml:"api_key"`
	MaxTokens   int     `yaml:"max_tokens"`
	Temperature float64 `yaml:"temperature"`
	Draft       Draft   `yaml:"draft"`
}

// Draft 正文起草字数与分批。未填时用 WithDefaults。
type Draft struct {
	MinChars     int `yaml:"min_chars"`
	DefaultChars int `yaml:"default_chars"`
	BatchChars   int `yaml:"batch_chars"`
	MaxTokens    int `yaml:"max_tokens"`
}

func (c LLM) DraftLimits() Draft {
	return c.Draft.WithDefaults(c.MaxTokens)
}

func (d Draft) WithDefaults(llmMaxTokens int) Draft {
	if d.MinChars <= 0 {
		d.MinChars = 400
	}
	if d.DefaultChars <= 0 {
		d.DefaultChars = 1800
	}
	if d.MaxTokens <= 0 {
		d.MaxTokens = 8192
		if llmMaxTokens > d.MaxTokens {
			d.MaxTokens = llmMaxTokens
		}
	}
	if d.BatchChars <= 0 {
		d.BatchChars = 8000
	}
	return d
}

// TTS 朗读：默认走 Microsoft Edge Read Aloud 神经音色（无需 API Key）。
type TTS struct {
	Enabled      *bool  `yaml:"enabled"`
	DefaultVoice string `yaml:"default_voice"`
	MaxRunes     int    `yaml:"max_runes"`
}

func (t TTS) EnabledOn() bool {
	if t.Enabled != nil && !*t.Enabled {
		return false
	}
	return true
}

func Load() (Config, error) {
	path, err := locate()
	if err != nil {
		return Config{}, err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("读取配置 %s: %w", path, err)
	}
	var cfg Config
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		return Config{}, fmt.Errorf("解析配置 %s: %w", path, err)
	}
	cfg.Path = path
	cfg.applyDefaults()
	return cfg, nil
}

func (c *Config) applyDefaults() {
	if strings.TrimSpace(c.Listen) == "" {
		c.Listen = ":18080"
	}
	if strings.TrimSpace(c.DB.Path) == "" {
		c.DB.Path = "./data/app.db"
	}
	if strings.TrimSpace(c.LLM.Provider) == "" {
		c.LLM.Provider = "deepseek"
	}
	c.LLM.Provider = strings.ToLower(strings.TrimSpace(c.LLM.Provider))
	c.LLM.BaseURL = strings.TrimRight(strings.TrimSpace(c.LLM.BaseURL), "/")
	c.LLM.APIKey = strings.TrimSpace(c.LLM.APIKey)
	c.LLM.Model = strings.TrimSpace(c.LLM.Model)
	if c.LLM.BaseURL == "" && c.LLM.Provider == "deepseek" {
		c.LLM.BaseURL = "https://api.deepseek.com/v1"
	}
	if c.LLM.Model == "" && c.LLM.Provider == "deepseek" {
		c.LLM.Model = "deepseek-chat"
	}
	if c.LLM.MaxTokens <= 0 {
		c.LLM.MaxTokens = 4096
	}
	c.TTS.DefaultVoice = strings.TrimSpace(c.TTS.DefaultVoice)
	if c.TTS.DefaultVoice == "" {
		c.TTS.DefaultVoice = "zh-CN-XiaoxiaoNeural"
	}
	if c.TTS.MaxRunes <= 0 {
		c.TTS.MaxRunes = 600
	}
}

func locate() (string, error) {
	candidates := []string{"config.yaml"}
	if cwd, err := os.Getwd(); err == nil {
		candidates = append(candidates,
			filepath.Join(cwd, "config.yaml"),
			filepath.Join(cwd, "server", "config.yaml"),
		)
	}
	if exe, err := os.Executable(); err == nil {
		candidates = append(candidates, filepath.Join(filepath.Dir(exe), "config.yaml"))
	}
	seen := map[string]bool{}
	for _, p := range candidates {
		abs, err := filepath.Abs(p)
		if err != nil {
			continue
		}
		if seen[abs] {
			continue
		}
		seen[abs] = true
		if st, err := os.Stat(abs); err == nil && !st.IsDir() {
			return abs, nil
		}
	}
	return "", fmt.Errorf("找不到 config.yaml，请复制 server/config.example.yaml 为 server/config.yaml 并填写 llm.api_key")
}
