package view

import (
	"go/scanner"
	"go/token"
	"maps"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo-game/pkg/gameui"
	"github.com/nsgo-dev/nsgo-game/pkg/l10n"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/orbit-academy-game/sim"
)

// sourceTable returns the English string table, which every other language's must match.
func sourceTable(t *testing.T, cat *l10n.Catalog) *l10n.StringTable {
	t.Helper()
	table, ok := cat.StringTable(sourceLocale)
	if !ok || len(table.Strings) == 0 {
		t.Fatal("there is no English string table")
	}
	return table
}

// TestStringTablesMatchTheSource checks every language's string table against English's: the same keys, each a plain string or a plural as it is in English, every placeholder kept, every plural giving exactly the CLDR categories its language uses for whole numbers, and nothing empty.
func TestStringTablesMatchTheSource(t *testing.T) {
	cat, err := loadCatalog(projectFS(t))
	if err != nil {
		t.Fatal(err)
	}
	src := sourceTable(t, cat)
	for _, l := range languages {
		t.Run(l.tag, func(t *testing.T) {
			table, ok := cat.StringTable(l.tag)
			if !ok {
				t.Fatal("no string table")
			}
			for key, text := range src.Strings {
				got, ok := table.Strings[key]
				if !ok {
					t.Errorf("%s is missing", key)
					continue
				}
				if strings.TrimSpace(got) == "" {
					t.Errorf("%s is empty", key)
				}
				if err := l10n.ValidatePlaceholders(text, got); err != nil {
					t.Errorf("%s: %v", key, err)
				}
			}
			for key := range table.Strings {
				if _, ok := src.Strings[key]; !ok {
					t.Errorf("%s is not in the English table", key)
				}
			}
			want := l10n.PluralCategories(l.tag)
			for key, forms := range src.Plurals {
				got, ok := table.Plurals[key]
				if !ok {
					t.Errorf("plural %s is missing", key)
					continue
				}
				for _, c := range l10n.UnusedPluralForms(l.tag, got) {
					t.Errorf("plural %s gives a %s form, which %s never uses", key, c, l.tag)
				}
				// Other is every plural's fallback, so it is always given, even where whole numbers never pick it.
				if !slices.Contains(want, l10n.PluralOther) {
					want = append(want, l10n.PluralOther)
				}
				for _, c := range want {
					text := pluralForm(got, c)
					if strings.TrimSpace(text) == "" {
						t.Errorf("plural %s has no %s form", key, c)
						continue
					}
					if err := l10n.ValidatePlaceholders(forms.Other, text); err != nil {
						t.Errorf("plural %s %s: %v", key, c, err)
					}
				}
			}
			for key := range table.Plurals {
				if _, ok := src.Plurals[key]; !ok {
					t.Errorf("plural %s is not in the English table", key)
				}
			}
		})
	}
}

// pluralForm returns forms' template for category c.
func pluralForm(forms l10n.PluralForms, c l10n.PluralCategory) string {
	switch c {
	case l10n.PluralZero:
		return forms.Zero
	case l10n.PluralOne:
		return forms.One
	case l10n.PluralTwo:
		return forms.Two
	case l10n.PluralFew:
		return forms.Few
	case l10n.PluralMany:
		return forms.Many
	}
	return forms.Other
}

// TestEveryStringIsUsed checks that every key of the English table is used by the game: as a screen's textKey, as a string in the view's code, or as one of the families the code builds keys of from the sim's data (weapon.<id>, monster.<id>, bot.<name>, area.<area>, pickup.<kind>, char.<skin>.name, upgrade.<id>.desc and so on). A string no longer used is left behind for translators to keep translating.
func TestEveryStringIsUsed(t *testing.T) {
	fsys := projectFS(t)
	cat, err := loadCatalog(fsys)
	if err != nil {
		t.Fatal(err)
	}
	used := map[string]bool{}
	for _, name := range screenFiles {
		doc, err := loadScreenDoc(fsys, name)
		if err != nil {
			t.Fatal(err)
		}
		var walk func(n *gameui.ScreenNodeDoc)
		walk = func(n *gameui.ScreenNodeDoc) {
			if n.TextKey != "" {
				used[n.TextKey] = true
			}
			for i := range n.Children {
				walk(&n.Children[i])
			}
		}
		for i := range doc.Nodes {
			walk(&doc.Nodes[i])
		}
	}
	for _, lit := range viewStrings(t) {
		used[lit] = true
	}
	// The keys the code builds from the sim's data and its own lists.
	var built []string
	d := sim.DefaultData()
	for k := range sim.NumWeaponKinds {
		built = append(built, "weapon."+d.Weapon(k).ID, "offer.weapon."+k.String())
	}
	for _, e := range d.Evolutions {
		built = append(built, "weapon."+e.ID, "offer.evolve."+e.ID)
	}
	for _, m := range d.Monsters {
		built = append(built, "monster."+m.ID)
	}
	for _, n := range d.Bots.Names {
		built = append(built, "bot."+n)
	}
	for _, sy := range d.Bots.Syllables {
		built = append(built, "bot."+sy+sy)
	}
	for _, id := range d.ChapterIDs {
		built = append(built, "area."+id)
	}
	for k := range sim.NumPickupKinds {
		built = append(built, "hint.pickup."+k.String())
		_, boost := k.Boost()
		_, passive := k.Passive()
		if boost || passive {
			built = append(built, "pickup."+k.String())
		}
	}
	for k := range sim.NumPassiveKinds {
		built = append(built, "passive."+k.String())
	}
	for _, kind := range []string{sim.ObjectiveAltar, sim.ObjectiveVault} {
		built = append(built, "objective."+kind, "objective."+kind+"In")
	}
	for _, c := range d.Characters {
		built = append(built, "char."+c.Skin+".name", "char."+c.Skin+".trait")
	}
	for _, u := range d.Meta.Upgrades {
		built = append(built, "upgrade."+u.ID+".name", "upgrade."+u.ID+".desc")
	}
	// Each is of something the game has, so each must have its string, or the game would show a key.
	for _, key := range built {
		used[key] = true
		if !cat.Has(sourceLocale, key) {
			t.Errorf("%s has no string", key)
		}
	}
	src := sourceTable(t, cat)
	for _, key := range slices.Sorted(maps.Keys(src.Strings)) {
		if !used[key] {
			t.Errorf("%s is in the string tables but the game never uses it", key)
		}
	}
	for _, key := range slices.Sorted(maps.Keys(src.Plurals)) {
		if !used[key] {
			t.Errorf("plural %s is in the string tables but the game never uses it", key)
		}
	}
}

// viewStrings returns every string literal in the view's code, tests aside.
func viewStrings(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		fset := token.NewFileSet()
		var s scanner.Scanner
		s.Init(fset.AddFile(name, -1, len(src)), src, nil, 0)
		for {
			_, tok, lit := s.Scan()
			if tok == token.EOF {
				break
			}
			if tok == token.STRING {
				if v, err := strconv.Unquote(lit); err == nil {
					out = append(out, v)
				}
			}
		}
	}
	return out
}

// TestLocaleFollowsTheSystem checks which language the game speaks for a system's or a browser's locale: the language itself, the one CLDR matches to a regional or script variant, else English.
func TestLocaleFollowsTheSystem(t *testing.T) {
	for locale, want := range map[string]string{
		"":        "en",
		"en-US":   "en",
		"en-GB":   "en",
		"ja":      "ja",
		"ja-JP":   "ja",
		"zh-CN":   "zh-Hans",
		"zh-SG":   "zh-Hans",
		"zh-Hans": "zh-Hans",
		"zh-TW":   "zh-Hant",
		"zh-HK":   "zh-Hant",
		"ko-KR":   "ko",
		"es-MX":   "es",
		"pt-BR":   "pt-BR",
		"pt-PT":   "pt-BR",
		"fr-CA":   "fr",
		"de-CH":   "de",
		"ru-RU":   "ru",
		"it-IT":   "it",
		"tr-TR":   "tr",
		"id-ID":   "id",
		"vi-VN":   "vi",
		"th-TH":   "th",
		"pl-PL":   "pl",
		"sw-KE":   "en",
	} {
		if got := matchLocale(locale); got != want {
			t.Errorf("locale %q speaks %q, want %q", locale, got, want)
		}
	}

	// A game that has not been told a language follows the system's, and follows it when it changes.
	app, g := startGame(t, phone, nsgotest.Environment(core.Environment{SafeArea: phone.safe, Locale: "de-AT"}))
	if g.ui.locale != "de" {
		t.Fatalf("in de-AT the game speaks %q", g.ui.locale)
	}
	if got, want := button(g.ui.title, "title_settings").Text, g.ui.cat.T("de", "title.settings"); got != want {
		t.Errorf("the settings button reads %q, want %q", got, want)
	}
	app.SetEnvironment(core.Environment{SafeArea: phone.safe, Locale: "ja-JP"})
	app.Advance(stepTime)
	if g.ui.locale != "ja" {
		t.Fatalf("after the system turned Japanese the game speaks %q", g.ui.locale)
	}
	if got, want := button(g.ui.title, "title_settings").Text, g.ui.cat.T("ja", "title.settings"); got != want {
		t.Errorf("the settings button reads %q, want %q", got, want)
	}
}

// TestLanguageChoiceIsSavedAndApplied picks a language in the settings' language menu, checks that the game speaks it at once, keeps speaking it whatever the system says and after a restart, and then follows the system again once the player asks it to.
func TestLanguageChoiceIsSavedAndApplied(t *testing.T) {
	app, g := startGame(t, phone)
	if g.ui.locale != testLocale || g.prof.Locale != "" {
		t.Fatalf("a new game speaks %q, chosen %q", g.ui.locale, g.prof.Locale)
	}
	tap(t, app, g.ui.title, "title_settings")
	tap(t, app, g.ui.settings, "language")
	if !g.languageOpen {
		t.Fatal("the language menu did not open")
	}
	for _, l := range languages {
		if b := button(g.ui.language, languageButton(l.tag)); b == nil || b.Text != l.name {
			t.Errorf("the %s button is %+v", l.tag, b)
		}
	}
	nodes := canvasNodes(t, app)
	if n := nodeByID(nodes, languageButton("ja")); n == nil || n.Label != "日本語" {
		t.Errorf("screen readers read the Japanese button as %+v", n)
	}
	tap(t, app, g.ui.language, languageButton("ja"))
	if g.languageOpen || !g.settingsOpen {
		t.Fatalf("choosing a language left the menu open %v, settings open %v", g.languageOpen, g.settingsOpen)
	}
	if g.ui.locale != "ja" || g.prof.Locale != "ja" {
		t.Fatalf("after choosing Japanese the game speaks %q, chosen %q", g.ui.locale, g.prof.Locale)
	}
	if got, want := button(g.ui.settings, "language").Text, g.ui.t("settings.language", l10n.Param("name", "日本語")); got != want {
		t.Errorf("the settings' language button reads %q, want %q", got, want)
	}
	if got, want := button(g.ui.settings, "settings_back").Text, g.ui.cat.T("ja", "settings.back"); got != want {
		t.Errorf("the settings' back button reads %q, want %q", got, want)
	}
	// The player's choice outlasts the system's language changing.
	app.SetEnvironment(core.Environment{SafeArea: phone.safe, Locale: "fr-FR"})
	app.Advance(stepTime)
	if g.ui.locale != "ja" {
		t.Fatalf("the system turning French made the game speak %q", g.ui.locale)
	}

	app2, g2 := startGame(t, phone, nsgotest.Storage(keep(app)))
	if g2.ui.locale != "ja" || g2.prof.Locale != "ja" {
		t.Fatalf("after a restart the game speaks %q, chosen %q", g2.ui.locale, g2.prof.Locale)
	}
	tap(t, app2, g2.ui.title, "title_settings")
	tap(t, app2, g2.ui.settings, "language")
	tap(t, app2, g2.ui.language, languageSystem)
	if g2.ui.locale != testLocale || g2.prof.Locale != "" {
		t.Fatalf("following the system again, the game speaks %q, chosen %q", g2.ui.locale, g2.prof.Locale)
	}
	_, g3 := startGame(t, phone, nsgotest.Storage(keep(app2)))
	if g3.ui.locale != testLocale || g3.prof.Locale != "" {
		t.Fatalf("after another restart the game speaks %q, chosen %q", g3.ui.locale, g3.prof.Locale)
	}
}

// rawText matches what a screen shows when it lacks a string: a key such as "hud.kills", or a placeholder left unfilled.
var rawText = regexp.MustCompile(`^[a-z]+(\.[a-zA-Z]+)+$|\{[a-zA-Z]+\}`)

// TestEveryLocaleRenders plays the title, the settings, the language menu and the start of a run in every language and checks that nothing the screens show or name for screen readers is a key or an unfilled placeholder.
func TestEveryLocaleRenders(t *testing.T) {
	for _, l := range languages {
		t.Run(l.tag, func(t *testing.T) {
			app, g := startGame(t, phone, nsgotest.Environment(core.Environment{SafeArea: phone.safe, Locale: l.tag}))
			if g.ui.locale != l.tag {
				t.Fatalf("the game speaks %q", g.ui.locale)
			}
			check := func(where string) {
				t.Helper()
				for _, n := range canvasNodes(t, app) {
					if rawText.MatchString(n.Label) {
						t.Errorf("%s: %s reads %q", where, n.NodeID(), n.Label)
					}
				}
			}
			check("title")
			g.openSettings()
			check("settings")
			g.openLanguages()
			check("language")
			g.closeSettings()
			g.startRun()
			app.Advance(stepTime * 30)
			check("play")
			if b := button(g.ui.hud, g.ui.hudID("pause")); b == nil || b.Text != g.ui.t("hud.pause") {
				t.Errorf("the pause button is named %+v", b)
			}
		})
	}
}
