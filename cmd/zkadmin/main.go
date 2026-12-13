package main

import (
	"flag"
	"fmt"
	"os"

	"zk-attendance-admin-recovery/internal/i18n"
	"zk-attendance-admin-recovery/internal/ui"
)

func main() {
	// -lang forces the interface language for this run without touching the
	// saved setting, which is what a shortcut with a fixed language needs.
	lang := flag.String("lang", "", "interface language: en or fa (default: the saved setting)")
	flag.Parse()
	if *lang != "" {
		ui.ForceLanguage(i18n.Parse(*lang))
	}
	// One copy only: a second launch brings the running window forward instead
	// of leaving another hidden process behind.
	if !ui.ClaimSingleInstance() {
		ui.FocusExistingWindow()
		return
	}
	if err := ui.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "zk-attendance-admin-recovery:", err)
		os.Exit(1)
	}
	// Not a bare return: this guarantees the process is gone the moment the
	// window closes, whatever goroutine is still winding down.
	os.Exit(0)
}
