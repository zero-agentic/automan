package home

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

func TestResolve(t *testing.T) {
	user := filepath.Join(t.TempDir(), "person")
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct{ env, want string }{
		{"", filepath.Join(user, ".automan")},
		{"~", user},
		{"~/dev/automan", filepath.Join(user, "dev", "automan")},
		{"rel/h", filepath.Join(cwd, "rel", "h")},
		{filepath.Join(user, "abs") + string(filepath.Separator), filepath.Join(user, "abs")},
	}
	if runtime.GOOS == "windows" {
		cases = append(cases,
			struct{ env, want string }{`~\dev\automan`, filepath.Join(user, "dev", "automan")},
			struct{ env, want string }{`D:\automan\`, `D:\automan`})
	}
	for _, c := range cases {
		got, err := resolve(c.env, user)
		if err != nil || got != c.want {
			t.Errorf("resolve(%q) = %q, %v; want %q", c.env, got, err, c.want)
		}
	}

	t.Setenv(Env, "")
	h, err := Resolve()
	if err != nil {
		t.Fatal(err)
	}
	if mine, _ := os.UserHomeDir(); h.Root() != filepath.Join(mine, ".automan") {
		t.Errorf("default home %s", h.Root())
	}
	if h.Fake().Socket() != filepath.Join(h.Root(), "fake", "run", "automan.sock") {
		t.Errorf("fake socket %s", h.Fake().Socket())
	}
}

func TestEnsurePrivate(t *testing.T) {
	h := At(filepath.Join(t.TempDir(), ".automan"))
	if err := h.Ensure(); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		return
	}
	for _, dir := range []string{h.Root(), h.Run(), h.Cache(), h.Logs()} {
		if fi, err := os.Stat(dir); err != nil || fi.Mode().Perm() != 0o700 {
			t.Errorf("%s: %v %v", dir, fi.Mode(), err)
		}
	}
}

func TestWriteFileFailureKeepsOld(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("needs a folder the user cannot write")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "pins.json")
	if err := WriteFile(path, []byte(`{"a":"1234"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o700) })
	if err := WriteFile(path, []byte(`{"a":"1234","b":"5678"}`), 0o600); err == nil {
		t.Fatal("wrote into a read-only folder")
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != `{"a":"1234"}` {
		t.Errorf("after the failed write: %q, %v", b, err)
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", fi.Mode())
	}
}

func TestFindOld(t *testing.T) {
	user := t.TempDir()
	mk := func(parts ...string) string {
		dir := filepath.Join(append([]string{user}, parts...)...)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	env := map[string]string{}
	getenv := func(k string) string { return env[k] }
	never := func(string) bool { return false }

	mac := mk("Library", "Application Support", "Automan")
	got := findOld("darwin", user, getenv, never)
	if len(got.Folders) != 1 || got.Folders[0] != mac || got.Sockets[0] != filepath.Join(mac, "automan.sock") {
		t.Errorf("macOS: %+v", got)
	}

	env["APPDATA"], env["LOCALAPPDATA"] = mk("AppData", "Roaming"), filepath.Join(user, "AppData", "Local")
	roaming := mk("AppData", "Roaming", "Automan")
	got = findOld("windows", user, getenv, never)
	if len(got.Folders) != 1 || got.Folders[0] != roaming || got.Sockets[0] != filepath.Join(user, "AppData", "Local", "Automan", "automan.sock") {
		t.Errorf("Windows: %+v", got)
	}

	env["XDG_DATA_HOME"], env["XDG_RUNTIME_DIR"] = filepath.Join(user, "data"), filepath.Join(user, "rt")
	data := mk("data", "automan")
	got = findOld("linux", user, getenv, never)
	want := []string{filepath.Join(user, "rt", "automan", "automan.sock"), filepath.Join(user, ".local", "state", "automan", "automan.sock")}
	if len(got.Folders) != 1 || got.Folders[0] != data || !slices.Equal(got.Sockets, want) {
		t.Errorf("Linux: %+v", got)
	}
	if got := findOld("linux", filepath.Join(user, "nobody"), func(string) string { return "" }, never); len(got.Folders) != 0 {
		t.Errorf("no old folders: %+v", got)
	}
}
