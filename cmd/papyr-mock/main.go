package main

import (
	"log"
	"os"

	"papyrwm/internal/mockclient"
)

func main() {
	if err := mockclient.Run(os.Args[1:]); err != nil {
		log.Fatalf("papyr-mock: %v", err)
	}
}
