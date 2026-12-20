package i18n

import (
	"errors"
	"regexp"
	"slices"
	"testing"
)

var verbRe = regexp.MustCompile(`%[-+# 0-9.]*[a-zA-Z]`)

func setLocale(t *testing.T, l string) {
	t.Helper()
	prev := Locale()
	t.Cleanup(func() { SetLocale(prev) })
	SetLocale(l)
}

func TestDefaultLocaleReturnsKey(t *testing.T) {
	setLocale(t, PtBR)
	if got := T("Instância não encontrada"); got != "Instância não encontrada" {
		t.Fatalf("pt-BR T = %q", got)
	}
	if got := Sprintf("Loader não suportado: %s", "x"); got != "Loader não suportado: x" {
		t.Fatalf("pt-BR Sprintf = %q", got)
	}
}

func TestEnUSTranslates(t *testing.T) {
	setLocale(t, EnUS)
	if got := T("Instância não encontrada"); got != "Instance not found" {
		t.Fatalf("en-US T = %q", got)
	}
	if got := Sprintf("Loader não suportado: %s", "fabric"); got != "Unsupported loader: fabric" {
		t.Fatalf("en-US Sprintf = %q", got)
	}
	if got := Error("Mundo inválido").Error(); got != "Invalid world" {
		t.Fatalf("en-US Error = %q", got)
	}
}

func TestUnknownKeyFallsBack(t *testing.T) {
	setLocale(t, EnUS)
	const key = "chave que não existe %d"
	if got := T(key); got != key {
		t.Fatalf("T fallback = %q", got)
	}
}

func TestSetLocaleFallsBackToPtBR(t *testing.T) {
	setLocale(t, EnUS)
	SetLocale("xx")
	if got := Locale(); got != PtBR {
		t.Fatalf("Locale after SetLocale(xx) = %q, want %q", got, PtBR)
	}
}

func TestErrorIsSentinelAndTranslatedLazily(t *testing.T) {
	setLocale(t, PtBR)
	var sentinel error = Error("Mundo inválido")
	setLocale(t, EnUS)
	if !errors.Is(sentinel, Error("Mundo inválido")) {
		t.Fatal("sentinel does not match itself")
	}
	if got := sentinel.Error(); got != "Invalid world" {
		t.Fatalf("sentinel message = %q", got)
	}
}

func TestEnVerbsMatchKeys(t *testing.T) {
	for key, val := range en {
		want := verbRe.FindAllString(key, -1)
		got := verbRe.FindAllString(val, -1)
		if !slices.Equal(want, got) {
			t.Errorf("verbs of %q = %v, translation %q has %v", key, want, val, got)
		}
	}
}
