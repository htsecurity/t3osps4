package main

import (
	"embed"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
)

//go:embed web
var webFiles embed.FS

const defaultLanguage = "en"

// texts is everything that a person reads, in one language: web/text/LANGUAGE.json.
type texts struct {
	Page   map[string]string `json:"page"`
	Script map[string]string `json:"script"` // the page hands these to its script
	Server map[string]string `json:"server"`
}

var languages = map[string]texts{"en": loadTexts("en"), "es": loadTexts("es")}

func loadTexts(language string) texts {
	raw, err := webFiles.ReadFile("web/text/" + language + ".json")
	if err != nil {
		panic(err) // embedded at build time: only a typo gets here
	}
	var result texts
	if err := json.Unmarshal(raw, &result); err != nil {
		panic(err)
	}
	return result
}

// languageOf picks the language that the browser prefers among those that there are.
func languageOf(r *http.Request) string {
	best, bestWeight := defaultLanguage, 0.0
	for part := range strings.SplitSeq(r.Header.Get("Accept-Language"), ",") {
		tag, parameter, _ := strings.Cut(strings.TrimSpace(part), ";")
		language, _, _ := strings.Cut(strings.ToLower(tag), "-")
		weight := 1.0
		if value, found := strings.CutPrefix(strings.TrimSpace(parameter), "q="); found {
			parsed, err := strconv.ParseFloat(value, 64)
			if err != nil {
				continue
			}
			weight = parsed
		}
		if _, known := languages[language]; known && weight > bestWeight {
			best, bestWeight = language, weight
		}
	}
	return best
}

func serverText(r *http.Request, key string) string { return languages[languageOf(r)].Server[key] }
