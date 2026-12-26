package main

import (
	"fmt"
	"os"
)

func main() {
	arg := ""
	if len(os.Args) > 1 {
		arg = os.Args[1]
	}

	switch arg {
	case "":
		runTUI()
	case "sync-languages":
		runSyncLanguages()
	default:
		fmt.Fprintf(os.Stderr, "unknown subcommand: %q\n", arg)
		os.Exit(1)
	}
}

func runTUI() {
	fmt.Println("translattey: TUI mode (not implemented yet)")
}

func runSyncLanguages() {
	fmt.Println("translattey: sync-languages mode (not implemented yet)")
}
