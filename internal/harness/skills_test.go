package harness

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/zero-agentic/automan/guides"
	"github.com/zero-agentic/automan/internal/frontmatter"
)

// skillText is a SKILL.md; extra is more front matter lines.
func skillText(name, desc, extra, body string) string {
	return "---\nname: " + name + "\ndescription: " + desc + "\n" + extra + "---\n" + body
}

func putFile(t *testing.T, root, rel, content string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// openSkills returns skills kept in a new folder, and the folder.
func openSkills(t *testing.T) (*Skills, string) {
	dir := filepath.Join(t.TempDir(), "skills")
	return OpenSkills(dir), dir
}

// keep puts a skill in the skills folder by hand.
func keep(t *testing.T, dir, name, text string, files map[string]string) {
	t.Helper()
	putFile(t, filepath.Join(dir, name), "SKILL.md", text)
	for rel, c := range files {
		putFile(t, filepath.Join(dir, name), rel, c)
	}
}

func mustPreviewImport(t *testing.T, s *Skills, src string, replace bool) Preview {
	t.Helper()
	p, err := s.Preview(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Import(p, replace); err != nil {
		t.Fatal(err)
	}
	return p
}

func edit(name, desc, body string) SkillEdit {
	return SkillEdit{Name: name, Description: desc, Body: body}
}

func names(list []Skill) []string {
	var out []string
	for _, sk := range list {
		out = append(out, sk.Name)
	}
	return out
}

func TestCheckName(t *testing.T) {
	for _, name := range []string{"pdf-processing", "data-analysis", "code-review", "a", "a1-b2", strings.Repeat("a", 64)} {
		if err := CheckName(name); err != nil {
			t.Errorf("%q: %v", name, err)
		}
	}
	for _, name := range []string{"PDF-Processing", "-pdf", "pdf-", "pdf--processing", "", strings.Repeat("a", 65),
		"pdf_x", "pdf.x", "pdf x", "é", "../x", "a/b"} {
		if err := CheckName(name); err == nil {
			t.Errorf("%q: error = %v", name, err)
		}
	}
}

func TestParseSkill(t *testing.T) {
	pad := func(n int) string { return strings.Repeat("x", n) }
	guide := guides.All()[0].ID
	app := "metadata:\n  android: com.demo\n"
	tests := []struct {
		name   string
		folder string
		text   string
		ok     bool
	}{
		{"minimal", "demo", skillText("demo", "Does x.", "", "Body.\n"), true},
		{"no folder yet", "", skillText("demo", "Does x.", "", ""), true},
		{"folder differs", "other", skillText("demo", "Does x.", "", ""), false},
		{"no front matter", "demo", "just text", false},
		{"broken yaml", "demo", "---\nname: [demo\n---\n", false},
		{"guide name", "", skillText(guide, "Does x.", "", ""), false},
		{"description empty", "demo", skillText("demo", `""`, "", ""), false},
		{"description 1024", "demo", skillText("demo", strings.Repeat("é", 1024), "", ""), true},
		{"description 1025", "demo", skillText("demo", strings.Repeat("é", 1025), "", ""), false},
		{"compatibility 500", "demo", skillText("demo", "d", "compatibility: "+pad(500)+"\n", ""), true},
		{"compatibility 501", "demo", skillText("demo", "d", "compatibility: "+pad(501)+"\n", ""), false},
		{"SKILL.md 32 KB", "demo", skillText("demo", "d", "", pad(MaxSkillText-len(skillText("demo", "d", "", "")))), true},
		{"SKILL.md over 32 KB", "demo", skillText("demo", "d", "", pad(MaxSkillText-len(skillText("demo", "d", "", ""))+1)), false},
		{"not UTF-8", "demo", skillText("demo", "d", "", "\xff"), false},
		{"app body 4000", "demo", skillText("demo", "d", app, strings.Repeat("é", MaxAppSkillBody)), true},
		{"app body 4001", "demo", skillText("demo", "d", app, strings.Repeat("é", MaxAppSkillBody+1)), false},
		{"ios body 4001", "demo", skillText("demo", "d", "metadata:\n  ios: com.demo\n", pad(MaxAppSkillBody+1)), false},
		{"body 4001 about no app", "demo", skillText("demo", "d", "", pad(MaxAppSkillBody+1)), true},
		{"id with slash", "demo", skillText("demo", "d", "metadata:\n  android: com/demo\n", ""), false},
		{"metadata list", "demo", skillText("demo", "d", "metadata:\n  android: [a]\n", ""), false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parseSkill(tc.folder, []byte(tc.text))
			if tc.ok && err != nil {
				t.Fatal(err)
			}
			if !tc.ok && !errors.Is(err, ErrInvalidSkill) {
				t.Fatalf("error = %v, want ErrInvalidSkill", err)
			}
		})
	}
}

func TestParseSkillFields(t *testing.T) {
	text := skillText("demo", "  Does x.  ", "license: MIT\nallowed-tools: Bash(git:*)\nfuture-key: [1, 2]\n"+
		"metadata:\n  version: 2\n  ratio: 1.5\n  on: true\n  android: com.demo com.demo.beta\n  ios: app.demo\n", "\n Body.\n\n")
	sk, err := parseSkill("demo", []byte(text))
	if err != nil {
		t.Fatal(err)
	}
	if sk.Description != "Does x." || sk.Body != "Body." {
		t.Errorf("description %q, body %q", sk.Description, sk.Body)
	}
	if !slices.Equal(sk.Android, []string{"com.demo", "com.demo.beta"}) || !slices.Equal(sk.IOS, []string{"app.demo"}) {
		t.Errorf("android %q, ios %q", sk.Android, sk.IOS)
	}
}

func TestListSkills(t *testing.T) {
	s, dir := openSkills(t)
	keep(t, dir, "zeta", skillText("zeta", "Last.", "", "z"), map[string]string{"references/a.md": "A", "run.sh": "echo"})
	keep(t, dir, "alpha", skillText("alpha", "First.", "", "a"), nil)
	keep(t, dir, "renamed", skillText("other", "Wrong folder.", "", ""), nil)
	putFile(t, dir, "empty/notes.md", "no SKILL.md")
	putFile(t, dir, ".hidden/SKILL.md", skillText("hidden", "d", "", ""))
	putFile(t, dir, "stray.txt", "a file")

	list, problems := s.List()
	if got := names(list); !slices.Equal(got, []string{"alpha", "zeta"}) {
		t.Fatalf("skills %v", got)
	}
	z := list[1]
	if !z.On || z.Dir != filepath.Join(dir, "zeta") || z.Body != "z" || z.Text != skillText("zeta", "Last.", "", "z") {
		t.Errorf("skill %+v", z)
	}
	want := []SkillFile{{"references/a.md", 1}, {"run.sh", 4}}
	if !slices.Equal(z.Files, want) {
		t.Errorf("files %v, want %v", z.Files, want)
	}
	var bad []string
	for _, p := range problems {
		if !errors.Is(p.Err, ErrInvalidSkill) {
			t.Errorf("problem %s: %v", p.Name, p.Err)
		}
		bad = append(bad, p.Name)
	}
	if !slices.Equal(bad, []string{"empty", "renamed"}) {
		t.Errorf("problems %v", bad)
	}
}

func TestSkillFileLimits(t *testing.T) {
	s, _ := openSkills(t)
	src := t.TempDir()
	putFile(t, src, "SKILL.md", skillText("demo", "d", "", ""))
	for i := range MaxSkillFiles {
		putFile(t, src, fmt.Sprintf("f%02d.md", i), "x")
	}
	if _, err := s.Preview(src); err != nil {
		t.Fatalf("%d files: %v", MaxSkillFiles, err)
	}
	putFile(t, src, "one-more.md", "x")
	if _, err := s.Preview(src); !errors.Is(err, ErrInvalidSkill) {
		t.Errorf("%d files: error = %v", MaxSkillFiles+1, err)
	}

	src = t.TempDir()
	putFile(t, src, "SKILL.md", skillText("demo", "d", "", ""))
	for i := range MaxSkillBytes / MaxSkillFileBytes {
		putFile(t, src, fmt.Sprintf("big%d.md", i), strings.Repeat("x", MaxSkillFileBytes))
	}
	if _, err := s.Preview(src); err != nil {
		t.Fatalf("%d bytes: %v", MaxSkillBytes, err)
	}
	putFile(t, src, "one-byte.md", "x")
	if _, err := s.Preview(src); !errors.Is(err, ErrInvalidSkill) {
		t.Errorf("%d bytes: error = %v", MaxSkillBytes+1, err)
	}

	src = t.TempDir()
	putFile(t, src, "SKILL.md", skillText("demo", "d", "", ""))
	for i := range maxSkillEntries {
		putFile(t, src, fmt.Sprintf(".d/%d", i), "x")
	}
	if _, err := s.Preview(src); err != nil {
		t.Fatalf("one hidden folder: %v", err)
	}
	for i := range maxSkillEntries {
		putFile(t, src, fmt.Sprintf(".%d", i), "x")
	}
	if _, err := s.Preview(src); !errors.Is(err, ErrInvalidSkill) {
		t.Errorf("many entries: error = %v", err)
	}
}

// plantedSource is a folder to import that holds one of everything.
func plantedSource(t *testing.T) string {
	src := filepath.Join(t.TempDir(), "demo-main")
	putFile(t, src, "SKILL.md", skillText("demo", "Signs in.", "", "Steps.\n"))
	putFile(t, src, "notes.md", "notes")
	putFile(t, src, "references/a.md", "a")
	putFile(t, src, "edge.txt", strings.Repeat("x", MaxSkillFileBytes))
	putFile(t, src, ".env", "SECRET=1")
	putFile(t, src, ".git/config", "[core]")
	putFile(t, src, "big.txt", strings.Repeat("x", MaxSkillFileBytes+1))
	putFile(t, src, "latin1.txt", "caf\xe9")
	putFile(t, src, "nul.bin", "a\x00b")
	outside := filepath.Join(t.TempDir(), "outside")
	putFile(t, outside, "secret.txt", "secret")
	for link, target := range map[string]string{"link.txt": filepath.Join(outside, "secret.txt"), "linkdir": outside} {
		if err := os.Symlink(target, filepath.Join(src, link)); err != nil {
			t.Fatal(err)
		}
	}
	return src
}

func TestPreviewWritesNothing(t *testing.T) {
	s, dir := openSkills(t)
	src := plantedSource(t)
	p, err := s.Preview(src)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("Preview made the skills folder: %v", err)
	}
	if p.Skill.Name != "demo" || p.Skill.Dir != filepath.Join(dir, "demo") || p.Exists || p.Long {
		t.Errorf("preview %+v", p)
	}
	if !strings.Contains(p.Skill.Text, "Steps.") || p.Skill.Body != "Steps." {
		t.Errorf("text %q, body %q", p.Skill.Text, p.Skill.Body)
	}
	wantFiles := []SkillFile{{"edge.txt", MaxSkillFileBytes}, {"notes.md", 5}, {"references/a.md", 1}}
	if !slices.Equal(p.Skill.Files, wantFiles) {
		t.Errorf("kept %v, want %v", p.Skill.Files, wantFiles)
	}
	wantLeft := []NotKept{{".env", NotKeptHidden}, {".git", NotKeptHidden}, {"big.txt", NotKeptLarge},
		{"latin1.txt", NotKeptNotText}, {"link.txt", NotKeptSymlink}, {"linkdir", NotKeptSymlink}, {"nul.bin", NotKeptNotText}}
	if !slices.Equal(p.NotKept, wantLeft) {
		t.Errorf("not kept %v, want %v", p.NotKept, wantLeft)
	}
}

func TestPreviewLong(t *testing.T) {
	s, _ := openSkills(t)
	src := t.TempDir()
	putFile(t, src, "SKILL.md", skillText("demo", "d", "", strings.Repeat("line\n", longSkillLines)))
	p, err := s.Preview(src)
	if err != nil || !p.Long {
		t.Errorf("preview long %v, error %v", p.Long, err)
	}
}

func TestImport(t *testing.T) {
	s, dir := openSkills(t)
	src := plantedSource(t)
	p := mustPreviewImport(t, s, src, false)

	list, problems := s.List()
	if len(problems) != 0 || len(list) != 1 {
		t.Fatalf("list %v, problems %v", names(list), problems)
	}
	if !slices.Equal(list[0].Files, p.Skill.Files) {
		t.Errorf("kept %v, previewed %v", list[0].Files, p.Skill.Files)
	}
	for _, rel := range []string{"SKILL.md", "notes.md", "references/a.md"} {
		info, err := os.Stat(filepath.Join(dir, "demo", filepath.FromSlash(rel)))
		if err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v, %v", rel, info, err)
		}
	}
	for _, rel := range []string{".env", ".git", "big.txt", "latin1.txt", "link.txt", "linkdir", "nul.bin"} {
		if _, err := os.Lstat(filepath.Join(dir, "demo", rel)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s was kept: %v", rel, err)
		}
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("skills folder holds %d entries after the import", len(entries))
	}
}

func TestImportNeedsPreview(t *testing.T) {
	s, dir := openSkills(t)
	if err := s.Import(Preview{}, false); err == nil {
		t.Error("Import of no preview")
	}
	src := plantedSource(t)
	p, err := s.Preview(src)
	if err != nil {
		t.Fatal(err)
	}
	putFile(t, src, "SKILL.md", skillText("demo", "Changed since.", "", "Steps.\n"))
	if err := s.Import(p, false); !errors.Is(err, ErrSkillChanged) {
		t.Errorf("changed text: error = %v", err)
	}
	putFile(t, src, "SKILL.md", p.Skill.Text)
	putFile(t, src, "added.md", "x")
	if err := s.Import(p, false); !errors.Is(err, ErrSkillChanged) {
		t.Errorf("changed files: error = %v", err)
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a refused import wrote: %v", err)
	}
}

func TestImportReplace(t *testing.T) {
	s, dir := openSkills(t)
	keep(t, dir, "demo", skillText("demo", "Old.", "", "old"), map[string]string{"old-only.md": "x"})
	if err := s.SetOn("demo", false); err != nil {
		t.Fatal(err)
	}
	src := t.TempDir()
	putFile(t, src, "SKILL.md", skillText("demo", "New.", "", "new"))
	putFile(t, src, "new-only.md", "y")

	p, err := s.Preview(src)
	if err != nil || !p.Exists {
		t.Fatalf("preview exists %v, error %v", p.Exists, err)
	}
	if err := s.Import(p, false); !errors.Is(err, ErrSkillExists) {
		t.Fatalf("without replace: error = %v", err)
	}
	if sk := onlySkill(t, s); sk.Description != "Old." {
		t.Errorf("a refused import changed the skill: %+v", sk)
	}
	if err := s.Import(p, true); err != nil {
		t.Fatal(err)
	}
	sk := onlySkill(t, s)
	if sk.Description != "New." || !slices.Equal(sk.Files, []SkillFile{{"new-only.md", 1}}) {
		t.Errorf("skill %+v", sk)
	}
	if sk.On {
		t.Error("replacing switched the skill on")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 2 { // demo, off.json
		t.Errorf("skills folder holds %d entries", len(entries))
	}
}

func onlySkill(t *testing.T, s *Skills) Skill {
	t.Helper()
	list, problems := s.List()
	if len(list) != 1 || len(problems) != 0 {
		t.Fatalf("list %v, problems %v", names(list), problems)
	}
	return list[0]
}

func TestWriteCreates(t *testing.T) {
	s, dir := openSkills(t)
	if err := s.Write("", edit("demo", "Signs in.", "\nSteps.\n\n")); err != nil {
		t.Fatal(err)
	}
	sk := onlySkill(t, s)
	if sk.Name != "demo" || sk.Description != "Signs in." || sk.Body != "Steps." || !sk.On || len(sk.Files) != 0 {
		t.Errorf("skill %+v", sk)
	}
	info, err := os.Stat(filepath.Join(dir, "demo", "SKILL.md"))
	if err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("SKILL.md: %v, %v", info, err)
	}
}

func TestWriteRefuses(t *testing.T) {
	s, dir := openSkills(t)
	for name, e := range map[string]SkillEdit{
		"bad name":       edit("Demo", "d", "b"),
		"no description": edit("demo", " ", "b"),
		"guide name":     edit(guides.All()[0].ID, "d", "b"),
		"too long":       edit("demo", "d", strings.Repeat("x", MaxSkillText)),
		"app id space":   {Name: "demo", Description: "d", IOS: []string{"app demo"}},
		"app id slash":   {Name: "demo", Description: "d", Android: []string{"com/demo"}},
		"app body cap":   {Name: "demo", Description: "d", Android: []string{"com.demo"}, Body: strings.Repeat("x", MaxAppSkillBody+1)},
	} {
		if err := s.Write("", e); !errors.Is(err, ErrInvalidSkill) {
			t.Errorf("%s: error = %v", name, err)
		}
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a refused write left the skills folder: %v", err)
	}
}

func TestWriteNeedsTheRightOld(t *testing.T) {
	s, dir := openSkills(t)
	keep(t, dir, "demo", skillText("demo", "d", "", ""), nil)
	if err := s.Write("", edit("demo", "d", "b")); !errors.Is(err, ErrSkillExists) {
		t.Errorf("create over a skill: error = %v", err)
	}
	for _, old := range []string{"missing", "../demo"} {
		if err := s.Write(old, edit("demo", "d", "b")); !errors.Is(err, ErrSkillNotFound) {
			t.Errorf("edit of %q: error = %v", old, err)
		}
	}
}

func TestWriteEditKeepsTheRest(t *testing.T) {
	s, dir := openSkills(t)
	keep(t, dir, "demo", skillText("demo", "Old.", "license: MIT\nmetadata:\n  version: 2\n  android: com.demo\n", "old body"),
		map[string]string{"references/a.md": "a"})
	desc := `Signs in: "Demo" # not a comment`
	if err := s.Write("demo", SkillEdit{Name: "demo", Description: desc, Android: []string{"com.demo"}, Body: "new body"}); err != nil {
		t.Fatal(err)
	}
	sk := onlySkill(t, s)
	if sk.Description != desc || sk.Body != "new body" || !slices.Equal(sk.Android, []string{"com.demo"}) ||
		!slices.Equal(sk.Files, []SkillFile{{"references/a.md", 1}}) {
		t.Errorf("skill %+v", sk)
	}
	data, err := os.ReadFile(filepath.Join(dir, "demo", "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	head, _, _ := frontmatter.Split(data)
	var f struct {
		License  string
		Metadata map[string]string
	}
	if err := frontmatter.Decode(head, &f, false); err != nil {
		t.Fatal(err)
	}
	if f.License != "MIT" || f.Metadata["version"] != "2" {
		t.Errorf("front matter %q", head)
	}
	if err := s.Write("demo", SkillEdit{Name: "demo", Description: "d", Android: []string{"com.demo"}, Body: strings.Repeat("x", MaxAppSkillBody+1)}); !errors.Is(err, ErrInvalidSkill) {
		t.Errorf("an app skill grew past its cap: %v", err)
	}
	if got := onlySkill(t, s).Body; got != "new body" {
		t.Errorf("a refused edit changed the body: %q", got)
	}
}

func TestWriteAppIDs(t *testing.T) {
	s, dir := openSkills(t)
	keep(t, dir, "demo", skillText("demo", "d", "metadata:\n  version: 2\n", "b"), nil)
	e := SkillEdit{Name: "demo", Description: "d", Android: []string{"com.demo", "com.demo.beta"}, IOS: []string{"app.demo"}, Body: "b"}
	if err := s.Write("demo", e); err != nil {
		t.Fatal(err)
	}
	sk := onlySkill(t, s)
	if !slices.Equal(sk.Android, e.Android) || !slices.Equal(sk.IOS, e.IOS) {
		t.Errorf("android %q, ios %q", sk.Android, sk.IOS)
	}
	e.Android = nil
	if err := s.Write("demo", e); err != nil {
		t.Fatal(err)
	}
	if sk := onlySkill(t, s); len(sk.Android) != 0 || !slices.Equal(sk.IOS, e.IOS) {
		t.Errorf("android %q, ios %q after clearing android", sk.Android, sk.IOS)
	}
	e.IOS = nil
	if err := s.Write("demo", e); err != nil {
		t.Fatal(err)
	}
	if sk := onlySkill(t, s); len(sk.IOS) != 0 {
		t.Errorf("ios %q after clearing it", sk.IOS)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "demo", "SKILL.md")); !strings.Contains(string(data), "version: 2") {
		t.Errorf("the other metadata is gone: %s", data)
	}

	// With no other key, clearing the ids leaves no empty metadata.
	if err := s.Write("", SkillEdit{Name: "solo", Description: "d", Android: []string{"com.solo"}}); err != nil {
		t.Fatal(err)
	}
	if err := s.Write("solo", edit("solo", "d", "")); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "solo", "SKILL.md")); strings.Contains(string(data), "metadata") {
		t.Errorf("empty metadata is left: %s", data)
	}
}

func TestWriteRename(t *testing.T) {
	s, dir := openSkills(t)
	keep(t, dir, "old-name", skillText("old-name", "Old.", "license: MIT\n", "old"), map[string]string{"references/a.md": "a"})
	keep(t, dir, "other", skillText("other", "d", "", ""), nil)
	if err := s.SetOn("old-name", false); err != nil {
		t.Fatal(err)
	}
	if err := s.Write("old-name", edit("new-name", "New.", "new")); err != nil {
		t.Fatal(err)
	}
	list, problems := s.List()
	if len(problems) != 0 || !slices.Equal(names(list), []string{"new-name", "other"}) {
		t.Fatalf("list %v, problems %v", names(list), problems)
	}
	sk := list[0]
	if sk.Description != "New." || sk.Body != "new" || sk.On || !list[1].On ||
		!slices.Equal(sk.Files, []SkillFile{{"references/a.md", 1}}) {
		t.Errorf("skill %+v", sk)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "new-name", "SKILL.md")); !strings.Contains(string(data), "license: MIT") {
		t.Errorf("license is gone: %s", data)
	}
	if _, err := os.Stat(filepath.Join(dir, "old-name")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the old folder is left: %v", err)
	}
	if off, _ := os.ReadFile(filepath.Join(dir, "off.json")); strings.Contains(string(off), "old-name") || !strings.Contains(string(off), "new-name") {
		t.Errorf("off.json: %s", off)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 3 { // new-name, other, off.json
		t.Errorf("skills folder holds %d entries", len(entries))
	}
}

func TestWriteRenameRefused(t *testing.T) {
	s, dir := openSkills(t)
	keep(t, dir, "a", skillText("a", "A.", "", "a"), map[string]string{"x.md": "x"})
	keep(t, dir, "b", skillText("b", "B.", "", "b"), nil)
	for name, e := range map[string]SkillEdit{
		"taken":      edit("b", "d", "b"),
		"guide name": edit(guides.All()[0].ID, "d", "b"),
		"bad name":   edit("A", "d", "b"),
	} {
		if err := s.Write("a", e); err == nil {
			t.Errorf("%s: renamed", name)
		}
	}
	if err := s.Write("a", edit("b", "d", "b")); !errors.Is(err, ErrSkillExists) {
		t.Errorf("onto an existing name: error = %v", err)
	}
	list, problems := s.List()
	if len(problems) != 0 || len(list) != 2 || list[0].Description != "A." || list[1].Description != "B." ||
		len(list[0].Files) != 1 {
		t.Errorf("list %+v, problems %v", list, problems)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 2 {
		t.Errorf("skills folder holds %d entries", len(entries))
	}
}

func TestWriteRepairsBrokenFrontMatter(t *testing.T) {
	s, dir := openSkills(t)
	keep(t, dir, "demo", "no front matter", map[string]string{"a.md": "a"})
	if err := s.Write("demo", edit("demo", "Fixed.", "body")); err != nil {
		t.Fatal(err)
	}
	if sk := onlySkill(t, s); sk.Description != "Fixed." || len(sk.Files) != 1 {
		t.Errorf("skill %+v", sk)
	}
}

func TestWriteNumericName(t *testing.T) {
	s, _ := openSkills(t)
	if err := s.Write("", edit("123", "true", "b")); err != nil {
		t.Fatal(err)
	}
	if sk := onlySkill(t, s); sk.Name != "123" || sk.Description != "true" {
		t.Errorf("skill %+v", sk)
	}
}

func TestDelete(t *testing.T) {
	s, dir := openSkills(t)
	keep(t, dir, "demo", skillText("demo", "d", "", ""), map[string]string{"a.md": "a"})
	keep(t, dir, "keep", skillText("keep", "d", "", ""), nil)
	putFile(t, dir, "broken/notes.md", "x")
	putFile(t, filepath.Dir(dir), "outside/file", "x")
	if err := s.SetOn("demo", false); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"missing", "", ".", "..", "../outside", "demo/a.md", "off.json"} {
		if err := s.Delete(name); !errors.Is(err, ErrSkillNotFound) {
			t.Errorf("Delete(%q) = %v", name, err)
		}
	}
	for _, name := range []string{"demo", "broken"} {
		if err := s.Delete(name); err != nil {
			t.Errorf("Delete(%q) = %v", name, err)
		}
	}
	list, problems := s.List()
	if !slices.Equal(names(list), []string{"keep"}) || len(problems) != 0 {
		t.Errorf("list %v, problems %v", names(list), problems)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "outside", "file")); err != nil {
		t.Error(err)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "off.json")); strings.Contains(string(data), "demo") {
		t.Errorf("off.json still names the deleted skill: %s", data)
	}
	// A skill made again under that name is on.
	if err := s.Write("", edit("demo", "d", "b")); err != nil {
		t.Fatal(err)
	}
	if list, _ := s.List(); !list[0].On {
		t.Error("a new skill took the deleted one's Off state")
	}
}

func TestOff(t *testing.T) {
	s, dir := openSkills(t)
	for _, n := range []string{"a", "b"} {
		keep(t, dir, n, skillText(n, "d", "", ""), nil)
	}
	if err := s.SetOn("missing", false); !errors.Is(err, ErrSkillNotFound) {
		t.Errorf("SetOn of a missing skill: %v", err)
	}
	if err := s.SetOn("b", false); err != nil {
		t.Fatal(err)
	}
	list, _ := s.List()
	if len(list) != 2 || !list[0].On || list[1].On {
		t.Errorf("list %+v", list)
	}
	if got := names(s.Snapshot().List()); !slices.Equal(got, []string{"a"}) {
		t.Errorf("snapshot %v", got)
	}
	info, err := os.Stat(filepath.Join(dir, "off.json"))
	if err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("off.json: %v, %v", info, err)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "b", "SKILL.md")); strings.Contains(string(data), "off") {
		t.Errorf("the state is in SKILL.md: %s", data)
	}
	if got := names(OpenSkills(dir).Snapshot().List()); !slices.Equal(got, []string{"a"}) {
		t.Errorf("snapshot after reopening %v", got)
	}
	if err := s.SetOn("b", true); err != nil {
		t.Fatal(err)
	}
	if got := names(s.Snapshot().List()); !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("snapshot after switching on %v", got)
	}
}

// A file of the switched-off skills that cannot be read fails closed: every
// skill is off and the file is a problem, until a SetOn writes it anew from
// that state.
func TestOffFileCorrupt(t *testing.T) {
	s, dir := openSkills(t)
	keep(t, dir, "a", skillText("a", "d", "", ""), nil)
	keep(t, dir, "b", skillText("b", "d", "", ""), nil)
	putFile(t, dir, "off.json", "{")
	list, problems := s.List()
	if len(list) != 2 || list[0].On || list[1].On || len(problems) != 1 || problems[0].Name != "off.json" {
		t.Errorf("list %+v, problems %v", list, problems)
	}
	if got := s.Snapshot().List(); len(got) != 0 {
		t.Errorf("snapshot %v", names(got))
	}
	if err := s.SetOn("a", true); err != nil {
		t.Fatal(err)
	}
	list, problems = s.List()
	if !list[0].On || list[1].On || len(problems) != 0 {
		t.Errorf("after SetOn: list %+v, problems %v", list, problems)
	}
}

func TestSkillCap(t *testing.T) {
	s, dir := openSkills(t)
	for i := range MaxSkills {
		if err := s.Write("", edit(fmt.Sprintf("s-%02d", i), "d", "b")); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Write("", edit("one-more", "d", "b")); !errors.Is(err, ErrSkillFull) {
		t.Errorf("Write: error = %v", err)
	}
	src := t.TempDir()
	putFile(t, src, "SKILL.md", skillText("one-more", "d", "", ""))
	if _, err := s.Preview(src); !errors.Is(err, ErrSkillFull) {
		t.Errorf("Preview: error = %v", err)
	}
	if err := s.Write("s-00", edit("s-00", "changed", "b")); err != nil {
		t.Errorf("editing a skill at the cap: %v", err)
	}
	putFile(t, dir, "hand-made/SKILL.md", skillText("hand-made", "d", "", ""))
	list, problems := s.List()
	if len(list) != MaxSkills || len(problems) != 1 || problems[0].Name != "s-29" || !errors.Is(problems[0].Err, ErrSkillFull) {
		t.Errorf("%d skills, problems %v", len(list), problems)
	}
}

func TestGuideNameClash(t *testing.T) {
	s, dir := openSkills(t)
	id := guides.All()[0].ID
	src := t.TempDir()
	putFile(t, src, "SKILL.md", skillText(id, "d", "", ""))
	if _, err := s.Preview(src); !errors.Is(err, ErrInvalidSkill) {
		t.Errorf("Preview: error = %v", err)
	}
	keep(t, dir, id, skillText(id, "d", "", ""), nil)
	if list, problems := s.List(); len(list) != 0 || len(problems) != 1 {
		t.Errorf("list %v, problems %v", names(list), problems)
	}
}

func TestSnapshotIsStable(t *testing.T) {
	s, dir := openSkills(t)
	keep(t, dir, "demo", skillText("demo", "d", "metadata:\n  android: com.demo\n  ios: app.demo\n", "body"), map[string]string{"a.md": "a"})
	keep(t, dir, "also", skillText("also", "d", "metadata:\n  android: com.demo.beta com.demo\n", "b"), nil)
	keep(t, dir, "plain", skillText("plain", "d", "", "b"), nil)
	set := s.Snapshot()

	if err := s.Delete("demo"); err != nil {
		t.Fatal(err)
	}
	if err := s.Write("", edit("late", "d", "b")); err != nil {
		t.Fatal(err)
	}
	if sk, ok := set.Get("demo"); !ok || sk.Body != "body" {
		t.Errorf("Get after the delete: %+v, %v", sk, ok)
	}
	if _, ok := set.Get("late"); ok {
		t.Error("the snapshot got a skill made after it")
	}
	if got := names(set.List()); !slices.Equal(got, []string{"also", "demo", "plain"}) {
		t.Errorf("list %v", got)
	}
	if _, err := set.Read("demo", "a.md"); !errors.Is(err, ErrSkillFileNotFound) {
		t.Errorf("Read after the delete: error = %v", err)
	}

	for id, want := range map[string][]string{
		"com.demo":      {"also", "demo"},
		"com.demo.beta": {"also"},
		"app.demo":      {"demo"},
		"com.dem":       nil,
		"com.Demo":      nil,
		"demo":          nil,
		"":              nil,
	} {
		if got := names(set.ForApp(id)); !slices.Equal(got, want) {
			t.Errorf("ForApp(%q) = %v, want %v", id, got, want)
		}
	}
	if _, ok := set.Get("nope"); ok {
		t.Error("Get found a skill that is not there")
	}
}

func TestSkillSetRead(t *testing.T) {
	s, dir := openSkills(t)
	keep(t, dir, "demo", skillText("demo", "d", "", "body"), map[string]string{
		"references/a.md": "hello",
		"exact.txt":       strings.Repeat("x", MaxSkillRead),
		"over.txt":        strings.Repeat("x", MaxSkillRead+1),
		"euro.txt":        strings.Repeat("€", 12000),
	})
	keep(t, dir, "other", skillText("other", "d", "", "secret body"), nil)
	keep(t, dir, "off", skillText("off", "d", "", "b"), map[string]string{"a.md": "a"})
	if err := s.SetOn("off", false); err != nil {
		t.Fatal(err)
	}
	set := s.Snapshot()
	// Planted after the import: the snapshot's folder is all there is.
	if err := os.Symlink("/etc/passwd", filepath.Join(dir, "demo", "leak")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "other"), filepath.Join(dir, "demo", "other-dir")); err != nil {
		t.Fatal(err)
	}
	putFile(t, filepath.Join(dir, "demo"), "blob", "caf\xe9")

	tests := []struct {
		name, file string
		want       string
		err        error
	}{
		{"demo", "references/a.md", "hello", nil},
		{"demo", "./references/../references/a.md", "hello", nil},
		{"demo", "exact.txt", strings.Repeat("x", MaxSkillRead), nil},
		{"demo", "", "", ErrSkillPath},
		{"demo", ".", "", ErrSkillPath},
		{"demo", "..", "", ErrSkillPath},
		{"demo", "../", "", ErrSkillPath},
		{"demo", "../other/SKILL.md", "", ErrSkillPath},
		{"demo", "a/../../other/SKILL.md", "", ErrSkillPath},
		{"demo", "/etc/passwd", "", ErrSkillPath},
		{"demo", "references\\a.md", "", ErrSkillPath},
		{"demo", "references/a.md\x00.png", "", ErrSkillPath},
		{"demo", "leak", "", ErrSkillPath},
		{"demo", "other-dir/SKILL.md", "", ErrSkillPath},
		{"demo", "blob", "", ErrSkillNotText},
		{"demo", "other/SKILL.md", "", ErrSkillFileNotFound},
		{"demo", "missing.md", "", ErrSkillFileNotFound},
		{"demo", "references", "", ErrSkillFileNotFound},
		{"missing", "references/a.md", "", ErrSkillNotFound},
		{"off", "a.md", "", ErrSkillNotFound},
		{"demo/../other", "SKILL.md", "", ErrSkillNotFound},
		{"../other", "SKILL.md", "", ErrSkillNotFound},
		{dir + "/other", "SKILL.md", "", ErrSkillNotFound},
	}
	for _, tc := range tests {
		got, err := set.Read(tc.name, tc.file)
		if !errors.Is(err, tc.err) || got != tc.want {
			t.Errorf("Read(%q, %q) = %q, %v; want %q, %v", tc.name, tc.file, got, err, tc.want, tc.err)
		}
	}

	const note = "\n[cut at 32 KB]"
	got, err := set.Read("demo", "over.txt")
	if err != nil || got != strings.Repeat("x", MaxSkillRead)+note {
		t.Errorf("over.txt: %d bytes, %v", len(got), err)
	}
	got, err = set.Read("demo", "euro.txt")
	body, cut := strings.CutSuffix(got, note)
	if err != nil || !cut || !utf8.ValidString(body) || len(body) != 3*(MaxSkillRead/3) {
		t.Errorf("euro.txt: %d bytes, cut %v, valid %v, %v", len(body), cut, utf8.ValidString(body), err)
	}
}

func TestNoSkills(t *testing.T) {
	for name, s := range map[string]*Skills{"nil": nil, "empty": OpenSkills("")} {
		list, problems := s.List()
		if len(list) != 0 || len(problems) != 0 || len(s.Snapshot().List()) != 0 {
			t.Errorf("%s: list %v, problems %v", name, list, problems)
		}
		for what, err := range map[string]error{
			"Write":  s.Write("", edit("demo", "d", "b")),
			"Delete": s.Delete("demo"),
			"SetOn":  s.SetOn("demo", false),
			"Import": s.Import(Preview{}, false),
		} {
			if !errors.Is(err, ErrNoSkillsDir) {
				t.Errorf("%s %s: error = %v", name, what, err)
			}
		}
	}
}

func TestMissingSkillsFolder(t *testing.T) {
	s := OpenSkills(filepath.Join(t.TempDir(), "none"))
	if list, problems := s.List(); len(list) != 0 || len(problems) != 0 {
		t.Errorf("list %v, problems %v", list, problems)
	}
}
