package core

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestTranslationsFollowRequestLanguageAndBrand(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "locales"), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("brand.json", `{"defaultLanguage": "sv"}`)
	write("locales/en.json", `{"web": {}, "server": {"connect": {"wrongPin": "Incorrect code"}}}`)
	write("locales/nb.json", `{"server": {"device": {"offline": "Enheten er ikke tilkoblet"}}}`)
	LoadTranslations(dir)
	defer LoadTranslations("")

	cases := []struct{ header, key, want string }{
		{"sv-SE,sv;q=0.9", "connect.wrongPin", "Fel PIN-kod"},
		{"en", "connect.wrongPin", "Incorrect code"},            // brand changed the English text
		{"nb", "device.offline", "Enheten er ikke tilkoblet"},   // language added by the brand
		{"nb", "connect.noAnswer", "The device did not answer"}, // not in the pack: English
		{"fr", "connect.noAnswer", "Enheten svarade inte"},      // unknown language: the brand default
		{"en", "connect.locked", "Too many wrong PINs – try again in 4 min"},
	}
	for _, c := range cases {
		r := httptest.NewRequest("GET", "/", nil)
		r.Header.Set("Accept-Language", c.header)
		if got := tr(r, c.key, "minutes", 4); got != c.want {
			t.Errorf("%s %s = %q, want %q", c.header, c.key, got, c.want)
		}
	}
}

// Compares the raw built-in files; after loading, English fills every gap.
func TestBuiltinLanguagesHaveTheSameKeys(t *testing.T) {
	read := func(name string) map[string]string {
		data, err := builtinLocales.ReadFile("locales/" + name)
		if err != nil {
			t.Fatal(err)
		}
		var tree map[string]any
		if err := json.Unmarshal(data, &tree); err != nil {
			t.Fatal(name, err)
		}
		return flattenMessages("", tree)
	}
	en := read("en.json")
	entries, _ := builtinLocales.ReadDir("locales")
	for _, e := range entries {
		other := read(e.Name())
		for k := range en {
			if _, ok := other[k]; !ok {
				t.Errorf("%s lacks %s", e.Name(), k)
			}
		}
		for k := range other {
			if _, ok := en[k]; !ok {
				t.Errorf("%s has %s, which en.json does not", e.Name(), k)
			}
		}
	}
}
