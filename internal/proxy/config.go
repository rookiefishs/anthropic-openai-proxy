package proxy

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

type Config struct {
	ListenAddr          string `json:"listen_addr"`
	UpstreamMessagesURL string `json:"upstream_messages_url"`
	UpstreamKey         string `json:"upstream_key"`
	LocalAPIKey         string `json:"local_api_key"`
	AllowAnyLocalKey    bool   `json:"allow_any_local_key"`
	DefaultModel        string `json:"default_model"`
	DefaultMaxTokens    int    `json:"default_max_tokens"`
	RequestTimeoutSec   int    `json:"request_timeout_sec"`
}

type SafeConfig struct {
	ListenAddr          string `json:"listen_addr"`
	UpstreamMessagesURL string `json:"upstream_messages_url"`
	HasUpstreamKey      bool   `json:"has_upstream_key"`
	HasLocalAPIKey      bool   `json:"has_local_api_key"`
	AllowAnyLocalKey    bool   `json:"allow_any_local_key"`
	DefaultModel        string `json:"default_model"`
	DefaultMaxTokens    int    `json:"default_max_tokens"`
	RequestTimeoutSec   int    `json:"request_timeout_sec"`
}

type App struct {
	mu         sync.RWMutex
	config     Config
	configPath string
	client     *http.Client
	indexHTML  string
}

func NewApp(configPath string, cfg Config, indexHTML string) *App {
	app := &App{config: cfg, configPath: configPath, indexHTML: indexHTML}
	app.refreshClientLocked()
	return app
}

func LoadConfig(path string) (Config, error) {
	cfg := defaultConfig()
	if b, err := os.ReadFile(path); err == nil && len(bytes.TrimSpace(b)) > 0 {
		if err := json.Unmarshal(b, &cfg); err != nil {
			return cfg, fmt.Errorf("parse config.json: %w", err)
		}
	}

	if v := os.Getenv("SUB2API_KEY"); v != "" {
		cfg.UpstreamKey = v
	}
	if v := os.Getenv("SUB2API_ANTHROPIC_MESSAGES_URL"); v != "" {
		cfg.UpstreamMessagesURL = v
	}
	if v := os.Getenv("OPENAI_PROXY_KEY"); v != "" {
		cfg.LocalAPIKey = v
	}
	if v := os.Getenv("OPENAI_PROXY_ALLOW_ANY_LOCAL_KEY"); v != "" {
		cfg.AllowAnyLocalKey = strings.EqualFold(v, "true") || v == "1" || strings.EqualFold(v, "yes")
	}
	if v := os.Getenv("DEFAULT_MODEL"); v != "" {
		cfg.DefaultModel = v
	}
	if cfg.LocalAPIKey == "" {
		cfg.LocalAPIKey = cfg.UpstreamKey
	}

	cfg = normalizeConfig(cfg)
	return cfg, saveConfig(path, cfg)
}

func defaultConfig() Config {
	return Config{
		ListenAddr:          "127.0.0.1:4000",
		UpstreamMessagesURL: "http://5508.axzt.top:59015/v1/messages",
		DefaultModel:        "gpt-5.5",
		DefaultMaxTokens:    4096,
		RequestTimeoutSec:   120,
		AllowAnyLocalKey:    true,
	}
}

func saveConfig(path string, cfg Config) error {
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0600)
}

func normalizeConfig(cfg Config) Config {
	cfg.ListenAddr = strings.TrimSpace(cfg.ListenAddr)
	cfg.UpstreamMessagesURL = strings.TrimSpace(cfg.UpstreamMessagesURL)
	cfg.DefaultModel = strings.TrimSpace(cfg.DefaultModel)
	cfg.UpstreamKey = strings.TrimSpace(cfg.UpstreamKey)
	cfg.LocalAPIKey = strings.TrimSpace(cfg.LocalAPIKey)

	if cfg.ListenAddr == "" {
		cfg.ListenAddr = "127.0.0.1:4000"
	}
	if cfg.DefaultModel == "" {
		cfg.DefaultModel = "gpt-5.5"
	}
	if cfg.DefaultMaxTokens <= 0 {
		cfg.DefaultMaxTokens = 4096
	}
	if cfg.RequestTimeoutSec <= 0 {
		cfg.RequestTimeoutSec = 120
	}
	if cfg.LocalAPIKey == "" {
		cfg.LocalAPIKey = cfg.UpstreamKey
	}
	return cfg
}

func validateConfig(cfg Config) error {
	if strings.TrimSpace(cfg.ListenAddr) == "" {
		return errors.New("listen_addr is required")
	}
	if strings.TrimSpace(cfg.UpstreamMessagesURL) == "" {
		return errors.New("upstream Anthropic Messages URL is required")
	}
	if strings.TrimSpace(cfg.DefaultModel) == "" {
		return errors.New("default_model is required")
	}
	return nil
}

func (a *App) getConfig() Config {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.config
}

func (a *App) updateConfig(next Config) error {
	next = normalizeConfig(next)
	if err := validateConfig(next); err != nil {
		return err
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	if err := saveConfig(a.configPath, next); err != nil {
		return err
	}
	a.config = next
	a.refreshClientLocked()
	return nil
}

func (a *App) refreshClientLocked() {
	timeout := time.Duration(a.config.RequestTimeoutSec) * time.Second
	if timeout <= 0 {
		timeout = 120 * time.Second
	}
	a.client = &http.Client{Timeout: timeout}
}

func (a *App) safeConfig() SafeConfig {
	cfg := a.getConfig()
	return SafeConfig{
		ListenAddr:          cfg.ListenAddr,
		UpstreamMessagesURL: cfg.UpstreamMessagesURL,
		HasUpstreamKey:      cfg.UpstreamKey != "",
		HasLocalAPIKey:      cfg.LocalAPIKey != "",
		AllowAnyLocalKey:    cfg.AllowAnyLocalKey,
		DefaultModel:        cfg.DefaultModel,
		DefaultMaxTokens:    cfg.DefaultMaxTokens,
		RequestTimeoutSec:   cfg.RequestTimeoutSec,
	}
}
