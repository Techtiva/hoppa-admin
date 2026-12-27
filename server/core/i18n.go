package core

import (
	"embed"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Messages shown to people (API errors, default role names) are translated.
// Built-in languages are locales/<code>.json; a brand folder can add
// languages or change any text with locales/<code>.json, whose "server"
// section is merged over the built-in one (docs/translations.md). Messages
// meant for machines (agents, cluster peers) stay English.

//go:embed locales/*.json
var builtinLocales embed.FS

var (
	translations    = map[string]map[string]string{} // language -> dotted key -> text
	defaultLanguage = "en"
	placeholder     = regexp.MustCompile(`\{\{(\w+)\}\}`)
)

// LoadTranslations reads the built-in catalogs and the brand's overrides.
// Called once at startup, before requests are served.
func LoadTranslations(brandDir string) {
	builtin := map[string]map[string]string{}
	entries, _ := builtinLocales.ReadDir("locales")
	for _, e := range entries {
		data, err := builtinLocales.ReadFile("locales/" + e.Name())
		if err != nil {
			continue
		}
		var tree map[string]any
		if err := json.Unmarshal(data, &tree); err != nil {
			log.Printf("i18n: built-in %s: %v", e.Name(), err)
			continue
		}
		builtin[strings.TrimSuffix(e.Name(), ".json")] = flattenMessages("", tree)
	}

	brand := map[string]map[string]string{}
	if brandDir != "" {
		files, _ := filepath.Glob(filepath.Join(brandDir, "locales", "*.json"))
		for _, f := range files {
			code := strings.TrimSuffix(filepath.Base(f), ".json")
			if !languageRe.MatchString(code) {
				continue
			}
			var pack struct {
				Server map[string]any `json:"server"`
			}
			data, err := os.ReadFile(f)
			if err == nil {
				err = json.Unmarshal(data, &pack)
			}
			if err != nil {
				log.Printf("i18n: %s ignored: %v", f, err)
				continue
			}
			brand[code] = flattenMessages("", pack.Server)
		}
		var b struct {
			DefaultLanguage string `json:"defaultLanguage"`
		}
		if data, err := os.ReadFile(filepath.Join(brandDir, "brand.json")); err == nil && json.Unmarshal(data, &b) == nil &&
			languageRe.MatchString(b.DefaultLanguage) {
			defaultLanguage = b.DefaultLanguage
		}
	}

	// English underneath every language, so a missing key shows English, then the
	// language, then the brand's changes (the same order as the web console).
	out := map[string]map[string]string{}
	for _, code := range unionKeys(builtin, brand) {
		m := map[string]string{}
		for _, layer := range []map[string]string{builtin["en"], brand["en"], builtin[code], brand[code]} {
			for k, v := range layer {
				m[k] = v
			}
		}
		out[code] = m
	}
	translations = out
	if _, ok := translations[defaultLanguage]; !ok {
		defaultLanguage = "en"
	}
}

func unionKeys(maps ...map[string]map[string]string) []string {
	seen := map[string]bool{}
	var out []string
	for _, m := range maps {
		for k := range m {
			if !seen[k] {
				seen[k] = true
				out = append(out, k)
			}
		}
	}
	return out
}

func flattenMessages(prefix string, tree map[string]any) map[string]string {
	out := map[string]string{}
	for k, v := range tree {
		if k == "_meta" {
			continue
		}
		key := k
		if prefix != "" {
			key = prefix + "." + k
		}
		switch v := v.(type) {
		case string:
			out[key] = v
		case map[string]any:
			for kk, vv := range flattenMessages(key, v) {
				out[kk] = vv
			}
		}
	}
	return out
}

// requestLanguage picks the best catalog for the Accept-Language header,
// which the console sets to the user's chosen language.
func requestLanguage(r *http.Request) string {
	if r != nil {
		for _, part := range strings.Split(r.Header.Get("Accept-Language"), ",") {
			tag := strings.TrimSpace(strings.SplitN(part, ";", 2)[0])
			if _, ok := translations[tag]; ok {
				return tag
			}
			if len(tag) >= 2 {
				if _, ok := translations[tag[:2]]; ok {
					return tag[:2]
				}
			}
		}
	}
	return defaultLanguage
}

// tr translates key for the request's language; vars are name, value pairs
// for {{name}} placeholders.
func tr(r *http.Request, key string, vars ...any) string {
	return trLang(requestLanguage(r), key, vars...)
}

func trLang(lang, key string, vars ...any) string {
	s, ok := translations[lang][key]
	if !ok {
		if s, ok = translations["en"][key]; !ok {
			return key
		}
	}
	if len(vars) == 0 {
		return s
	}
	values := map[string]string{}
	for i := 0; i+1 < len(vars); i += 2 {
		values[fmt.Sprint(vars[i])] = fmt.Sprint(vars[i+1])
	}
	return placeholder.ReplaceAllStringFunc(s, func(m string) string {
		return values[placeholder.FindStringSubmatch(m)[1]]
	})
}
