// Package i18n translates the backend's user-facing messages. The Portuguese text is the key;
// en.go maps it to English when the locale is en-US.
package i18n

import (
	"fmt"
	"sync"
)

const (
	PtBR = "pt-BR"
	EnUS = "en-US"
)

var (
	mu     sync.RWMutex
	locale = PtBR
)

// SetLocale sets the current locale; anything other than pt-BR or en-US falls back to pt-BR.
func SetLocale(l string) {
	if l != PtBR && l != EnUS {
		l = PtBR
	}
	mu.Lock()
	locale = l
	mu.Unlock()
}

// Locale returns the current locale.
func Locale() string {
	mu.RLock()
	defer mu.RUnlock()
	return locale
}

// T returns the translation of s for the current locale, or s itself when there is none.
func T(s string) string {
	if Locale() == EnUS {
		if t, ok := en[s]; ok {
			return t
		}
	}
	return s
}

// Sprintf formats the translation of format with args.
func Sprintf(format string, args ...any) string {
	return fmt.Sprintf(T(format), args...)
}

// Error is a sentinel-friendly error whose message is translated when it is read, not at init.
type Error string

func (e Error) Error() string { return T(string(e)) }
