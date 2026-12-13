package ui

import (
	"os"
	"os/exec"
	"path/filepath"

	"zk-attendance-admin-recovery/internal/i18n"
)

const languageKey = "language"

// forced is set when the command line picked a language. The saved setting must
// not override it, or -lang would silently do nothing on a machine that has
// already chosen a language once.
var forced bool

// ForceLanguage pins the interface language for this run.
func ForceLanguage(l i18n.Lang) {
	i18n.Set(l)
	forced = true
}

// T is the shorthand the rest of the package uses for i18n.T.
func T(s string) string { return i18n.T(s) }

// Tf translates a format string and then fills it in.
func Tf(format string, args ...any) string { return i18n.Tf(format, args...) }

// syncLanguageButtons greys out the button of the language already in use.
func (a *app) syncLanguageButtons() {
	if a.enBtn != nil {
		a.enBtn.SetEnabled(i18n.Current() != i18n.English)
	}
	if a.faBtn != nil {
		a.faBtn.SetEnabled(i18n.Current() != i18n.Persian)
	}
}

// loadLanguage applies the saved interface language. It runs before the
// window is built, because every label is translated as it is created.
func (a *app) loadLanguage() {
	if forced {
		return
	}
	p, err := a.openProfiles()
	if err != nil {
		return // no database yet: English, the default
	}
	defer p.Close()
	v, ok, err := p.Setting(languageKey)
	if err != nil || !ok {
		return
	}
	i18n.Set(i18n.Parse(v))
}

// setLanguage stores the choice and relaunches. A live switch would have to
// rebuild every control and re-measure the window, so the honest path is a
// restart: the setting is saved first, and the new process reads it at start.
func (a *app) setLanguage(l i18n.Lang) {
	if l == i18n.Current() {
		return
	}
	p, err := a.openProfiles()
	if err != nil {
		a.fail(T("Language"), err)
		return
	}
	err = p.SetSetting(languageKey, string(l))
	p.Close()
	if err != nil {
		a.fail(T("Language"), err)
		return
	}
	i18n.Set(l)
	ReleaseSingleInstance() // the replacement process needs the name
	if err := relaunch(); err != nil {
		// The setting is saved either way; tell the user instead of dying.
		a.info(T("Language"), T("The language was saved. Restart the program to apply it."))
		return
	}
	os.Exit(0)
}

// relaunch starts a second copy of this executable and lets the caller exit.
func relaunch() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(exe)
	cmd.Dir = filepath.Dir(exe)
	return cmd.Start()
}
