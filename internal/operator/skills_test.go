package operator

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/zero-agentic/automan/guides"
	"github.com/zero-agentic/automan/harness/skills"
)

// skillText is a SKILL.md; extra is more front matter lines.
func skillText(name, desc, extra, body string) string {
	return "---\nname: " + name + "\ndescription: " + desc + "\n" + extra + "---\n" + body
}

// openSkills returns skills kept in a new folder, and the folder.
func openSkills(t *testing.T) (*skills.Store, string) {
	dir := filepath.Join(t.TempDir(), "skills")
	return OpenSkills(dir), dir
}

// keep puts a skill in the skills folder by hand.
func keep(t *testing.T, dir, name, text string, files map[string]string) {
	t.Helper()
	put := func(rel, content string) {
		p := filepath.Join(dir, name, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put("SKILL.md", text)
	for rel, c := range files {
		put(rel, c)
	}
}

func edit(name, desc, body string) skills.Edit {
	return skills.Edit{Name: name, Description: desc, Body: body}
}

func names(list []skills.Skill) []string {
	var out []string
	for _, sk := range list {
		out = append(out, sk.Name)
	}
	return out
}

// A skill about an app has a short body and app ids without a slash.
func TestAppSkills(t *testing.T) {
	pad := func(n int) string { return strings.Repeat("x", n) }
	app := "metadata:\n  android: com.demo\n"
	for _, c := range []struct {
		name string
		text string
		ok   bool
	}{
		{"app body 4000", skillText("demo", "d", app, strings.Repeat("é", MaxAppSkillBody)), true},
		{"app body 4001", skillText("demo", "d", app, strings.Repeat("é", MaxAppSkillBody+1)), false},
		{"ios body 4001", skillText("demo", "d", "metadata:\n  ios: com.demo\n", pad(MaxAppSkillBody+1)), false},
		{"body 4001 about no app", skillText("demo", "d", "", pad(MaxAppSkillBody+1)), true},
		{"id with slash", skillText("demo", "d", "metadata:\n  android: com/demo\n", ""), false},
	} {
		s, dir := openSkills(t)
		keep(t, dir, "demo", c.text, nil)
		list, problems := s.List()
		if c.ok && len(list) != 1 || !c.ok && (len(problems) != 1 || !errors.Is(problems[0].Err, skills.ErrInvalid)) {
			t.Errorf("%s: list %v, problems %v", c.name, names(list), problems)
		}
	}

	s, _ := openSkills(t)
	for name, e := range map[string]skills.Edit{
		"app id slash": {Name: "demo", Description: "d", Metadata: AppMetadata([]string{"com/demo"}, nil)},
		"app body cap": {Name: "demo", Description: "d", Metadata: AppMetadata([]string{"com.demo"}, nil), Body: pad(MaxAppSkillBody + 1)},
	} {
		if err := s.Write("", e); !errors.Is(err, skills.ErrInvalid) {
			t.Errorf("%s: error = %v", name, err)
		}
	}
}

// The editor's app ids go in the metadata and come back from it; a
// platform with none loses its key.
func TestWriteAppIDs(t *testing.T) {
	s, dir := openSkills(t)
	keep(t, dir, "demo", skillText("demo", "d", "metadata:\n  version: 2\n", "b"), nil)
	android, ios := []string{"com.demo", "com.demo.beta"}, []string{"app.demo"}
	write := func() skills.Skill {
		t.Helper()
		if err := s.Write("demo", skills.Edit{Name: "demo", Description: "d", Metadata: AppMetadata(android, ios), Body: "b"}); err != nil {
			t.Fatal(err)
		}
		list, _ := s.List()
		return list[0]
	}
	if a, i := SkillApps(write()); !slices.Equal(a, android) || !slices.Equal(i, ios) {
		t.Errorf("android %q, ios %q", a, i)
	}
	android = nil
	if a, i := SkillApps(write()); len(a) != 0 || !slices.Equal(i, ios) {
		t.Errorf("android %q, ios %q after clearing android", a, i)
	}
	ios = nil
	if sk := write(); sk.Metadata["version"] != "2" || len(sk.Metadata) != 1 {
		t.Errorf("metadata %q after clearing the ids", sk.Metadata)
	}
}

// A skill may not take a guide's id.
func TestGuideNameClash(t *testing.T) {
	s, dir := openSkills(t)
	id := guides.All()[0].ID
	if err := s.Write("", edit(id, "d", "b")); !errors.Is(err, skills.ErrInvalid) {
		t.Errorf("Write: error = %v", err)
	}
	keep(t, dir, id, skillText(id, "d", "", ""), nil)
	if list, problems := s.List(); len(list) != 0 || len(problems) != 1 {
		t.Errorf("list %v, problems %v", names(list), problems)
	}
}

func TestSkillsForApp(t *testing.T) {
	s, dir := openSkills(t)
	keep(t, dir, "demo", skillText("demo", "d", "metadata:\n  android: com.demo\n  ios: app.demo\n", "body"), nil)
	keep(t, dir, "also", skillText("also", "d", "metadata:\n  android: com.demo.beta com.demo\n", "b"), nil)
	keep(t, dir, "plain", skillText("plain", "d", "", "b"), nil)
	set := s.Snapshot()
	for id, want := range map[string][]string{
		"com.demo":      {"also", "demo"},
		"com.demo.beta": {"also"},
		"app.demo":      {"demo"},
		"com.dem":       nil,
		"com.Demo":      nil,
		"demo":          nil,
		"":              nil,
	} {
		if got := names(skillsForApp(set, id)); !slices.Equal(got, want) {
			t.Errorf("skillsForApp(%q) = %v, want %v", id, got, want)
		}
	}
}

// The store's errors read as Automan's and still match the store's.
func TestSkillErrors(t *testing.T) {
	s, dir := openSkills(t)
	for i := range skills.MaxSkills {
		if err := s.Write("", edit(fmt.Sprintf("s-%02d", i), "d", "b")); err != nil {
			t.Fatal(err)
		}
	}
	err := s.Write("", edit("one-more", "d", "b"))
	if !errors.Is(err, ErrSkillFull) || !errors.Is(err, skills.ErrFull) || err.Error() != "Automan keeps at most 30 skills" {
		t.Errorf("full: %v", err)
	}
	keep(t, dir, "hand-made", skillText("hand-made", "d", "", ""), nil)
	list, problems := s.List()
	if len(list) != skills.MaxSkills || len(problems) != 1 || problems[0].Err != ErrSkillFull {
		t.Errorf("%d skills, problems %v", len(list), problems)
	}
	err = OpenSkills("").Write("", edit("demo", "d", "b"))
	if !errors.Is(err, ErrNoSkillsDir) || !errors.Is(err, skills.ErrNoDir) || err.Error() != "Automan keeps no skills here" {
		t.Errorf("no folder: %v", err)
	}
}
