package main

import (
	"log"

	"github.com/0xtonytr/gopro/internal/shared"
)

func main() {
	cfg := shared.DefaultCLIConfig()
	if err := cfg.Validate(); err != nil {
		log.Fatalf("invalid cli config: %v", err)
	}

	log.Printf("gopro cli scaffold ready for %s", cfg.ServerURL)
}
