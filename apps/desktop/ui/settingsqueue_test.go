package ui

import (
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
)

// TestSettingsQueue applies changes one at a time, in the order they were
// made, and drops a waiting change when its setting changes again.
func TestSettingsQueue(t *testing.T) {
	var q settingsQueue
	var mu sync.Mutex
	var got []string
	add := func(s string) func() {
		return func() {
			mu.Lock()
			got = append(got, s)
			mu.Unlock()
		}
	}
	started, hold := make(chan struct{}), make(chan struct{})
	q.push("a", func() { close(started); <-hold; add("a1")() })
	<-started // a1 is being applied: what follows waits
	q.push("b", add("b1"))
	q.push("a", add("a2"))
	q.push("b", add("b2")) // b1 has not started: dropped
	q.push("c", add("c1"))
	close(hold)
	q.wait()
	if want := []string{"a1", "a2", "b2", "c1"}; !slices.Equal(got, want) {
		t.Errorf("applied %v, want %v", got, want)
	}
	// Idle again, the queue starts over.
	q.push("a", add("a3"))
	q.wait()
	if got[len(got)-1] != "a3" {
		t.Errorf("after idling, applied %v", got)
	}
}

// gatedRecording is a gateway whose first SetRecording waits until the
// test lets it go, as a gateway busy with something else would. It keeps
// what each call set, in the order the calls finished.
type gatedRecording struct {
	*fakeapi.API
	entered chan struct{} // gets a value when the first call starts
	release chan struct{} // closed to let the first call finish

	mu      sync.Mutex
	started int
	set     []bool
}

func (g *gatedRecording) SetRecording(on bool) {
	g.mu.Lock()
	g.started++
	first := g.started == 1
	g.mu.Unlock()
	if first {
		g.entered <- struct{}{}
		<-g.release
	}
	g.API.SetRecording(on)
	g.mu.Lock()
	g.set = append(g.set, on)
	g.mu.Unlock()
}

// TestRecordSwitchKeepsItsOrder turns Record off and quickly on, off and on
// again while the gateway is still busy with the first change. The gateway
// gets the changes in order and ends with the last one; each change used
// to run on a goroutine of its own, so the first could land last.
func TestRecordSwitchKeepsItsOrder(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	g := &gatedRecording{API: ta.api, entered: make(chan struct{}, 1), release: make(chan struct{})}
	ta.app.api = g
	ta.settings.Update(func(s *Settings) { s.Record = true })
	ta.openSettings(secPrivacy)
	tt := newTester(t, ta.view, 1280, 820)
	click := func() {
		t.Helper()
		if err := tt.Click("Record the screen during tasks"); err != nil {
			t.Fatal(err)
		}
	}
	click() // off: the gateway takes it, and is busy with it
	select {
	case <-g.entered:
	case <-time.After(10 * time.Second):
		t.Fatal("the change never reached the gateway")
	}
	click() // on
	click() // off
	click() // on
	if !ta.settings.Peek().Record {
		t.Fatal("Record is off after four changes")
	}
	close(g.release)
	ta.setq.wait()
	g.mu.Lock()
	set := slices.Clone(g.set)
	g.mu.Unlock()
	// The first change, then the last: the two in between never started.
	if want := []bool{false, true}; !slices.Equal(set, want) {
		t.Errorf("the gateway got %v, want %v", set, want)
	}
	if _, rec := ta.api.Retention(); !rec {
		t.Error("the gateway records nothing after Record was turned back on")
	}
}

// TestLanguageSetting picks Chinese in Settings › Advanced, then the
// system's language again.
func TestLanguageSetting(t *testing.T) {
	t.Cleanup(func() { langPicked, langPickedSet = "", false })
	ta := newTestApp(t, fakeapi.OnePhone)
	ta.sync()
	ta.openSettings(secAdvanced)
	tt := newTester(t, ta.view, 1280, 820)
	tt.Frame()
	tags, labels := languageChoices()
	if len(tags) != 4 || tags[0] != "" || labels[0] != "System" {
		t.Fatalf("choices %q %q", tags, labels)
	}
	got := map[string]string{}
	for i := 1; i < len(tags); i++ {
		got[tags[i]] = labels[i]
	}
	want := map[string]string{"en": "English", "ja": i18n.Autonym("ja"), "zh-Hans": i18n.Autonym("zh-Hans")}
	if len(got) != len(want) {
		t.Fatalf("choices %q %q", tags, labels)
	}
	for tag, label := range want {
		if got[tag] != label {
			t.Fatalf("tag %q label %q, want %q (choices %q %q)", tag, got[tag], label, tags, labels)
		}
	}
	if !tt.HasText("Language") || languageNow() != "" {
		t.Fatalf("Settings › Advanced shows no Language row following the system (now %q)", languageNow())
	}
	// The windows hear of the language picked, as mygo.App.SetLocale tells
	// them.
	pick := func(tag string) {
		pickLanguage(tag)
		tt.SetLocale(testLang.Load().(string))
		tt.Frame()
	}
	pick("zh-Hans")
	zh := locales.In("zh-Hans")
	if !tt.HasText(zh.SettingsLanguage()) || !tt.HasText(zh.SettingsAdvancedDevMode()) || languageNow() != "zh-Hans" {
		t.Errorf("after picking Simplified Chinese: Language row %v, now %q", tt.HasText(zh.SettingsLanguage()), languageNow())
	}
	pick("ja")
	ja := locales.In("ja")
	if !tt.HasText(ja.SettingsLanguage()) || !tt.HasText(ja.SettingsAdvancedDevMode()) || languageNow() != "ja" {
		t.Errorf("after picking Japanese: Language row %v, now %q", tt.HasText(ja.SettingsLanguage()), languageNow())
	}
	pick("")
	if !tt.HasText("Language") || languageNow() != "" {
		t.Errorf("after picking System: now %q", languageNow())
	}
}

// TestLanguageFollowsAJapaneseSystem: a computer that prefers Japanese
// reads Automan in Japanese, and Settings › Advanced › Language says it
// follows the system.
func TestLanguageFollowsAJapaneseSystem(t *testing.T) {
	t.Cleanup(func() { langPicked, langPickedSet = "", false })
	prefer := appPreferred
	t.Cleanup(func() { appPreferred = prefer })
	appPreferred = func() []string { return []string{"ja-JP", "en-US"} }
	// MyGo shows the catalog's language that i18n.Match finds for the
	// system's languages.
	if got := i18n.Match(appPreferred(), mygo.App.Languages()); got != "ja" {
		t.Fatalf("a computer that prefers Japanese reads %q", got)
	}
	ta := newTestApp(t, fakeapi.OnePhone)
	ta.sync()
	ta.openSettings(secAdvanced)
	tt := newTester(t, ta.view, 1280, 820)
	inLanguage(t, "ja", tt)
	tt.Frame()
	ja := locales.In("ja")
	if languageNow() != "" || !tt.HasText(ja.SettingsLanguageSystem()) || !tt.HasText(ja.SettingsLanguage()) {
		t.Errorf("on a Japanese system: now %q, %q", languageNow(), tt.Texts())
	}
}
