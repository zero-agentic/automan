package locales

import (
	"encoding/json"
	"strings"
	"sync"

	"github.com/egoist/mygo/i18n"
	"golang.org/x/text/language"
)

// consoleKeys are the keys of the web console's messages, those that
// start with "console".
var consoleKeys = sync.OnceValue(func() []string {
	data, err := files.ReadFile("en.json")
	if err != nil {
		panic(err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		panic(err)
	}
	var out []string
	for k := range raw {
		if strings.HasPrefix(k, "console") {
			out = append(out, k)
		}
	}
	return out
})

// Console returns the web console's messages in ICU MessageFormat, by
// key, in the catalog's language that best suits a browser's
// Accept-Language, as "fr-FR,fr;q=0.9,ja;q=0.8", and that language's tag.
func Console(acceptLanguage string) (lang string, msgs map[string]string) {
	var preferred []string
	tags, _, _ := language.ParseAcceptLanguage(acceptLanguage)
	for _, t := range tags {
		preferred = append(preferred, t.String())
	}
	locale := i18n.Match(preferred, Catalog.Languages())
	msgs = map[string]string{}
	for _, k := range consoleKeys() {
		m, l, ok := Catalog.Message(locale, k)
		if !ok {
			continue
		}
		msgs[k] = m.String()
		if k == "consoleNavPhones" {
			lang = l
		}
	}
	if lang == "" {
		lang = "en"
	}
	return lang, msgs
}
