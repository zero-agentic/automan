package ui

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/internal/gateway"
)

// recDirAPI is the fake API with the gateway's check of a recordings
// folder: one in own is refused.
type recDirAPI struct {
	*fakeapi.API
	own string
}

func (r recDirAPI) CheckRecordingsDir(dir string) error {
	if rel, err := filepath.Rel(r.own, dir); err == nil && filepath.IsLocal(rel) {
		return gateway.ErrRecordingsDirInside
	}
	return nil
}

// TestChooseRecordingsFolderRefused checks that Settings › Privacy does not
// keep a recordings folder the gateway would refuse: it says why, and the
// setting stays as it was.
func TestChooseRecordingsFolderRefused(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	own := filepath.Join(t.TempDir(), "recordings")
	ta.app.api = recDirAPI{API: ta.api, own: own}
	var reported []Settings
	ta.opt.OnSettings = func(_, s Settings) { reported = append(reported, s) }
	ta.openSettings(secPrivacy)
	tt := newTester(t, ta.view, 1280, 900)
	frameUntil(t, ta, tt, locales.SettingsPrivacyRecordFolderChoose())

	pick := ""
	ta.openDialog = func(mygo.OpenDialogOptions) ([]string, error) { return []string{pick}, nil }

	pick = filepath.Join(own, "mine")
	press(t, tt, locales.SettingsPrivacyRecordFolderChoose())
	frameUntil(t, ta, tt, locales.SettingsPrivacyRecordFolderInside())
	if ta.settings.Peek().RecordingsDir != "" || len(reported) != 0 {
		t.Errorf("a refused folder was kept: %q, reported %v", ta.settings.Peek().RecordingsDir, reported)
	}

	elsewhere := filepath.Join(t.TempDir(), "elsewhere")
	pick = elsewhere
	press(t, tt, locales.SettingsPrivacyRecordFolderChoose())
	ta.waitFor(t, "the good folder", func() bool { tt.Frame(); return ta.settings.Peek().RecordingsDir == elsewhere })
	if len(reported) != 1 || reported[0].RecordingsDir != elsewhere {
		t.Errorf("a good folder was not kept: %q, reported %v", ta.settings.Peek().RecordingsDir, reported)
	}
}
