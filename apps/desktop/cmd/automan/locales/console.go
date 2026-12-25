package locales

import (
	"encoding/json"
	"io/fs"
	"strings"
	"sync"

	"github.com/egoist/mygo/i18n"
)

// consoleKeys are the keys of the web console's messages, those that
// start with "console".
var consoleKeys = sync.OnceValue(func() []string {
	// mygo build makes files a zip archive.
	data, err := fs.ReadFile(files, "en.json")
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
// key, in the language the app shows (i18n.Locale), and that language's
// tag.
func Console() (lang string, msgs map[string]string) {
	msgs = map[string]string{}
	for _, k := range consoleKeys() {
		m, l, ok := Catalog.Message(i18n.Locale(), k)
		if !ok {
			continue
		}
		msgs[k] = m.String()
		if k == "consoleNavPhones" {
			lang = l
		}
	}
	return lang, msgs
}
