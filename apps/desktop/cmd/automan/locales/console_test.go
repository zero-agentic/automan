package locales

import "testing"

func TestConsole(t *testing.T) {
	for accept, want := range map[string]string{
		"zh-CN,zh;q=0.9,en;q=0.8": "zh-Hans",
		"fr-FR,fr;q=0.9,ja;q=0.8": "ja",
		"en-US":                   "en",
		"":                        "en",
		"fr":                      "en",
	} {
		lang, msgs := Console(accept)
		if lang != want || msgs["consoleNavPhones"] == "" {
			t.Errorf("Console(%q) = %q, %d messages; want %q", accept, lang, len(msgs), want)
		}
	}
}
