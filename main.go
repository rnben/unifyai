package main

import (
	"flag"
	"fmt"
	"os"

	"unifyai/internal/tui"
)

func main() {
	headless := flag.Bool("headless", false, "Run in headless mode (no TUI)")
	flag.Parse()

	if *headless {
		if err := tui.RunNonInteractive(); err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}
	} else {
		if err := tui.Run(); err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}
	}
}
