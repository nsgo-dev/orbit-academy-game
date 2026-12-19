package view

import (
	"fmt"
	"io/fs"
	"slices"

	"github.com/nsgo-dev/nsgo-game/pkg/l10n"
	"github.com/nsgo-dev/nsgo-game/pkg/loaderr"
	flags "github.com/nsgo-dev/nsgo-icons-flags"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/i18n"
)

// sourceLocale is the language every string is written in first, and the one a string missing from another language, or a locale the game does not speak, falls back to.
const sourceLocale = "en"

// language is one language the game speaks: its locale tag, its name in itself, which the language menu shows whatever language the game is in, and the flag the menu shows beside the name.
type language struct {
	tag, name string
	flag      func() *core.SVG
}

// languages are the languages the game speaks, in the language menu's order, the source first. Each has its string table, ui/strings.<tag>.yaml. The flags are decoration: the name is the button's text and what screen readers say. Each flag is linked by its own accessor, so the binary carries these sixteen and no others.
var languages = []language{
	{"en", "English", flags.GB},
	{"zh-Hans", "简体中文", flags.CN},
	{"zh-Hant", "繁體中文", flags.HK},
	{"ja", "日本語", flags.JP},
	{"ko", "한국어", flags.KR},
	{"es", "Español", flags.ES},
	{"pt-BR", "Português (Brasil)", flags.BR},
	{"fr", "Français", flags.FR},
	{"de", "Deutsch", flags.DE},
	{"ru", "Русский", flags.RU},
	{"it", "Italiano", flags.IT},
	{"tr", "Türkçe", flags.TR},
	{"id", "Bahasa Indonesia", flags.ID},
	{"vi", "Tiếng Việt", flags.VN},
	{"th", "ไทย", flags.TH},
	{"pl", "Polski", flags.PL},
}

// languageOf returns the language with tag, or false when the game does not speak it.
func languageOf(tag string) (language, bool) {
	i := slices.IndexFunc(languages, func(l language) bool { return l.tag == tag })
	if i < 0 {
		return language{}, false
	}
	return languages[i], true
}

// localeMatch picks, for a system or browser locale, the language of the game that suits it best, by CLDR's rules: zh-TW and zh-HK take Traditional Chinese, zh-CN and zh-SG Simplified, pt-PT Brazilian Portuguese, de-CH German.
var localeMatch = func() *i18n.Catalog {
	tags := make([]string, len(languages))
	for i, l := range languages {
		tags[i] = l.tag
	}
	return i18n.NewCatalog(tags[0], tags[1:]...)
}()

// matchLocale returns the language of the game for a BCP 47 locale such as the system's or the browser's: the one that suits it best, else English.
func matchLocale(locale string) string {
	if _, ok := languageOf(locale); ok {
		return locale
	}
	if tag := localeMatch.Match(locale); tag != "" {
		if _, ok := languageOf(tag); ok {
			return tag
		}
	}
	return sourceLocale
}

// stringsFile is the path of a language's string table from the project root.
func stringsFile(tag string) string { return "ui/strings." + tag + ".yaml" }

// loadCatalog reads the string table of every language the game speaks from files, falling back to English.
func loadCatalog(files fs.FS) (*l10n.Catalog, error) {
	cat := l10n.NewCatalog(sourceLocale)
	for _, l := range languages {
		name := stringsFile(l.tag)
		data, err := fs.ReadFile(files, name)
		if err != nil {
			return nil, err
		}
		table, err := l10n.ParseYAML(data)
		if err != nil {
			return nil, loaderr.WithFile(err, name)
		}
		if table.Locale != l.tag {
			return nil, fmt.Errorf("%s: locale is %q, want %q", name, table.Locale, l.tag)
		}
		if err := cat.ApplyStringTable(table); err != nil {
			return nil, err
		}
	}
	return cat, nil
}
