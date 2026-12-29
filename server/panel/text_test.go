package main

import (
	"io"
	"maps"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestBothLanguagesHaveTheSameTexts(t *testing.T) {
	english, spanish := languages["en"], languages["es"]
	for name, pair := range map[string][2]map[string]string{
		"page": {english.Page, spanish.Page}, "script": {english.Script, spanish.Script}, "server": {english.Server, spanish.Server},
	} {
		first, second := slices.Sorted(maps.Keys(pair[0])), slices.Sorted(maps.Keys(pair[1]))
		if !slices.Equal(first, second) || len(first) == 0 {
			t.Errorf("%s: the keys differ:\n%v\n%v", name, first, second)
		}
		placeholder := regexp.MustCompile(`\{\w+\}`)
		for key, text := range pair[0] {
			other := pair[1][key]
			if text == "" || other == "" {
				t.Errorf("%s.%s is empty", name, key)
			}
			if !slices.Equal(placeholder.FindAllString(text, -1), placeholder.FindAllString(other, -1)) {
				t.Errorf("%s.%s: the placeholders differ: %q, %q", name, key, text, other)
			}
		}
	}
}

// A text that nobody shows, or a name that nobody wrote, is a mistake in either file.
func TestEveryTextIsUsedAndExists(t *testing.T) {
	read := func(name string) string {
		raw, err := webFiles.ReadFile("web/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	used := func(content, pattern string) []string {
		var names []string
		for _, match := range regexp.MustCompile(pattern).FindAllStringSubmatch(content, -1) {
			names = append(names, match[1])
		}
		slices.Sort(names)
		return slices.Compact(names)
	}
	html := read("index.html") + read("stats.html") + read("login.html") + read("welcome.html")
	if got, want := used(html, `\.Text\.(\w+)`), slices.Sorted(maps.Keys(languages["en"].Page)); !slices.Equal(got, want) {
		t.Errorf("the pages use\n%v\nand the texts are\n%v", got, want)
	}
	script := read("panel.js") + read("words.js") + read("stats.js")
	if got, want := used(script, `\btext\.(\w+)`), slices.Sorted(maps.Keys(languages["en"].Script)); !slices.Equal(got, want) {
		t.Errorf("the scripts use\n%v\nand the texts are\n%v", got, want)
	}
}

func TestLanguageOfTheBrowser(t *testing.T) {
	for header, want := range map[string]string{
		"": "en", "es": "es", "es-ES,es;q=0.9,en;q=0.8": "es", "en-GB,en;q=0.9,es;q=0.8": "en", "ES-mx": "es",
		"fr-FR,fr;q=0.9,es;q=0.5,en;q=0.4": "es", "de": "en", "en;q=0.2, es;q=0.7": "es", "es;q=x": "en", "es;q=0": "en", ",;,": "en",
	} {
		request := httptest.NewRequest("GET", "/", nil)
		request.Header.Set("Accept-Language", header)
		if got := languageOf(request); got != want {
			t.Errorf("Accept-Language %q = %q, want %q", header, got, want)
		}
	}
}

func TestPagesAndErrorsSpeakTheLanguageOfTheBrowser(t *testing.T) {
	p := newTestPanel(t)
	for language, words := range map[string][3]string{
		"en-US": {`<html lang="en">`, "Type the code", "Enter with your code first."},
		"es-ES": {`<html lang="es">`, "Escribe el código", "Entra primero con tu código."},
	} {
		headers := map[string]string{"Accept-Language": language}
		body := func(path string, headers map[string]string) string {
			raw, err := io.ReadAll(p.send("GET", path, "", headers).Body)
			if err != nil {
				t.Fatal(err)
			}
			return string(raw)
		}
		if got := body("/login", headers); !strings.Contains(got, words[0]) || !strings.Contains(got, words[1]) {
			t.Errorf("%s: login page = %s", language, got)
		}
		if got := body("/api/status", headers); !strings.Contains(got, words[2]) {
			t.Errorf("%s: error = %s", language, got)
		}
		home := body("/", with(headers, "Cookie", p.cookie()))
		for _, want := range []string{words[0], "smb://ps4.local/shared", `\\ps4.local\shared`, `<code>ps4</code>`, `"liveTitle":"`} {
			if !strings.Contains(home, want) {
				t.Errorf("%s: the page does not have %q", language, want)
			}
		}
	}
}
