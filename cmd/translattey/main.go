// Command translattey is the TranslaTTY entry point: with no subcommand it
// runs the translation TUI, and "sync-languages" refreshes the bundled DeepL
// language catalog from the API.
package main

import (
	"context"
	"fmt"
	"os"

	tea "charm.land/bubbletea/v2"

	"github.com/fazaimron27/TranslaTTY/internal/clipboard"
	"github.com/fazaimron27/TranslaTTY/internal/config"
	"github.com/fazaimron27/TranslaTTY/internal/deepl"
	"github.com/fazaimron27/TranslaTTY/internal/languages"
	"github.com/fazaimron27/TranslaTTY/internal/paths"
	"github.com/fazaimron27/TranslaTTY/internal/store"
	"github.com/fazaimron27/TranslaTTY/internal/sync"
	"github.com/fazaimron27/TranslaTTY/internal/translate"
	"github.com/fazaimron27/TranslaTTY/internal/tui"
)

// version is the binary's version. The default is the first release's; the
// release workflow overrides it at tag build time with -ldflags
// -X main.version={{.Version}} (see .goreleaser.yml).
var version = "0.0.1"

func main() {
	arg := ""
	if len(os.Args) > 1 {
		arg = os.Args[1]
	}

	var err error
	switch arg {
	case "":
		err = runTUI()
	case "sync-languages":
		err = runSyncLanguages()
	case "version":
		fmt.Println(versionLine())
	default:
		fmt.Fprintf(os.Stderr, "unknown subcommand: %q\n", arg)
		os.Exit(1)
	}

	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// versionLine is the text the version subcommand prints.
func versionLine() string {
	return "translattey " + version
}

// runTUI loads the config, opens the translation cache, and runs the TUI.
// The config error is rendered through config.FormatError so a missing or
// malformed config.env produces one friendly line instead of a stack trace.
func runTUI() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("%s", config.FormatError(err))
	}

	warnInsecurePermissions()

	dbPath, err := paths.DBFile()
	if err != nil {
		return fmt.Errorf("resolve database path: %w", err)
	}
	st, err := store.Open(dbPath)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer st.Close()

	svc := &translate.Service{
		Config: cfg,
		Store:  st,
		Client: &deepl.Client{
			APIKey: cfg.DeepLAPIKey,
			Tier:   cfg.Tier,
		},
	}

	model := tui.New(cfg, svc, clipboard.New())
	if _, err := tea.NewProgram(model).Run(); err != nil {
		return fmt.Errorf("run TUI: %w", err)
	}
	return nil
}

// runSyncLanguages refreshes internal/languages/catalog.go from the DeepL
// API, mirroring FluenTUI's mix fluentui.sync_languages.
func runSyncLanguages() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("%s", config.FormatError(err))
	}

	client := &deepl.Client{
		APIKey: cfg.DeepLAPIKey,
		Tier:   cfg.Tier,
	}

	ctx := context.Background()
	targets, err := client.FetchLanguages(ctx, languages.KindTarget)
	if err != nil {
		return fmt.Errorf("fetch target languages: %w", err)
	}
	sources, err := client.FetchLanguages(ctx, languages.KindSource)
	if err != nil {
		return fmt.Errorf("fetch source languages: %w", err)
	}

	outPath, err := catalogOutputPath()
	if err != nil {
		return err
	}
	if err := sync.WriteCatalog(outPath, targets, sources); err != nil {
		return err
	}

	fmt.Printf("Updated %s with %d target languages\n", outPath, len(targets))
	return nil
}

// catalogOutputPath is where sync-languages writes the regenerated catalog.
// The default matches the repository layout; TRANSLATTEY_CATALOG lets tests
// and packaging redirect it.
func catalogOutputPath() (string, error) {
	if override := os.Getenv("TRANSLATTEY_CATALOG"); override != "" {
		return override, nil
	}
	return sync.DefaultOutput, nil
}

// warnInsecurePermissions prints a warning when the config file grants group
// or other permissions, because it holds the DeepL API key.
func warnInsecurePermissions() {
	path, err := paths.ConfigFile()
	if err != nil {
		return
	}
	insecure, err := config.InsecurePermissions(path)
	if err != nil || !insecure {
		return
	}
	fmt.Fprintf(os.Stderr,
		"warning: %s is readable by group/other; consider chmod 600\n", path)
}
