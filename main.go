package main

import (
	"log"

	"github.com/misfitdev/secureframe-slack-nag/internal/app"
)

func main() {
	if err := app.Run(); err != nil {
		log.Fatalf("error: %v", err)
	}
}
