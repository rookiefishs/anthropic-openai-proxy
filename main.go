package main

import (
	_ "embed"
	"log"
	"os"
	"path/filepath"

	"anthropic-openai-proxy/internal/proxy"
)

//go:embed web/index.html
var indexHTML string

func main() {
	workDir, err := os.Getwd()
	if err != nil {
		log.Fatal(err)
	}

	configPath := filepath.Join(workDir, "config.json")
	cfg, err := proxy.LoadConfig(configPath)
	if err != nil {
		log.Fatal(err)
	}

	if err := proxy.Run(cfg, configPath, workDir, indexHTML); err != nil {
		log.Fatal(err)
	}
}
