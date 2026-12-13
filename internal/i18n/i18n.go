// Package i18n carries the interface strings and the active language.
//
// English is the source language: every string in the UI is written in English
// and passed through T, which swaps it for the Persian entry when that language
// is active. A missing entry falls back to English, so an untranslated label
// shows English text instead of a blank control.
package i18n

import "fmt"

// Lang is a supported interface language.
type Lang string

const (
	English Lang = "en"
	Persian Lang = "fa"
)

var current = English

// Current reports the active language.
func Current() Lang { return current }

// Set activates a language. Anything other than Persian selects English.
func Set(l Lang) {
	if l == Persian {
		current = Persian
		return
	}
	current = English
}

// Parse maps a stored setting to a language, defaulting to English.
func Parse(s string) Lang {
	if s == string(Persian) {
		return Persian
	}
	return English
}

// IsPersian reports whether the Persian interface is active. Layout code uses
// it to decide on right-to-left mirroring and the font family.
func IsPersian() bool { return current == Persian }

// T translates one interface string.
func T(s string) string {
	if current == English {
		return s
	}
	if fa, ok := persian[s]; ok {
		return fa
	}
	return s
}

// Tf translates a format string and then fills it in.
func Tf(format string, args ...any) string { return fmt.Sprintf(T(format), args...) }
