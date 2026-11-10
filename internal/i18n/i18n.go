package i18n

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"

	"github.com/nicksnyder/go-i18n/v2/i18n"
	"golang.org/x/text/language"
)

//go:embed catalogs/*.json
var catalogsFS embed.FS

type Bundle struct {
	bundle        *i18n.Bundle
	defaultLocale string
}

func New(defaultLocale string) (*Bundle, error) {
	b := i18n.NewBundle(language.BrazilianPortuguese)
	b.RegisterUnmarshalFunc("json", json.Unmarshal)

	entries, err := fs.ReadDir(catalogsFS, "catalogs")
	if err != nil {
		return nil, fmt.Errorf("read catalogs: %w", err)
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if _, err := b.LoadMessageFileFS(catalogsFS, "catalogs/"+entry.Name()); err != nil {
			return nil, fmt.Errorf("load catalog %s: %w", entry.Name(), err)
		}
	}
	return &Bundle{bundle: b, defaultLocale: defaultLocale}, nil
}

func (b *Bundle) T(locale, key string) string {
	if locale == "" {
		locale = b.defaultLocale
	}
	loc := i18n.NewLocalizer(b.bundle, locale, b.defaultLocale)
	msg, err := loc.Localize(&i18n.LocalizeConfig{MessageID: key})
	if err != nil {
		return key
	}
	return msg
}

// Func devolve uma função de tradução pronta para templates.
func (b *Bundle) Func(locale string) func(string) string {
	return func(key string) string { return b.T(locale, key) }
}

func (b *Bundle) DefaultLocale() string { return b.defaultLocale }
