package main

import (
	"log"
	"os"

	"github.com/kyree/darkweb-intel-pipeline/internal/llmanalyzer"
)

func main() {
	log.Println("Starting LLM Analyzer service...")
	
	service := llmanalyzer.NewService()
	if err := service.Run(); err != nil {
		log.Fatalf("LLM Analyzer failed: %v", err)
		os.Exit(1)
	}
	
	log.Println("LLM Analyzer completed successfully")
}
