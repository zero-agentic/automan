package runtime

import (
	"strings"
	"testing"

	"github.com/zero-agentic/automan/harness/extensions"
)

var testSkill = extensions.PromptSkill{Name: "test-skill", Description: "A test skill.", FilePath: "/skills/test-skill/SKILL.md"}

func build(t *testing.T, o extensions.BuildSystemPromptOptions) string {
	t.Helper()
	p, err := BuildSystemPrompt(o)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestBuildSystemPrompt(t *testing.T) {
	none := []string{}
	t.Run("empty tools", func(t *testing.T) {
		p := build(t, extensions.BuildSystemPromptOptions{SelectedTools: none, Cwd: "/tmp"})
		if !strings.Contains(p, "<tools>\n(none)\n") || !strings.Contains(p, "Show file paths clearly") {
			t.Errorf("prompt:\n%s", p)
		}
	})
	t.Run("prefixes", func(t *testing.T) {
		def := build(t, extensions.BuildSystemPromptOptions{SelectedTools: none, Cwd: "/tmp"})
		custom := build(t, extensions.BuildSystemPromptOptions{CustomPrompt: "You are Exact.", SelectedTools: none, Cwd: "/tmp"})
		if !strings.HasPrefix(def, Preamble) || !strings.HasPrefix(custom, "You are Exact.\n\n<cwd>") {
			t.Errorf("default:\n%s\ncustom:\n%s", def, custom)
		}
	})
	t.Run("own preamble", func(t *testing.T) {
		p := build(t, extensions.BuildSystemPromptOptions{Preamble: "You are the assistant.", SelectedTools: []string{"read"},
			ToolSnippets: map[string]string{"read": "Read file contents"}, Cwd: "/tmp"})
		if !strings.HasPrefix(p, "You are the assistant.\n\n<tools>\n- read: Read file contents") || !strings.Contains(p, "<rules>") {
			t.Errorf("prompt:\n%s", p)
		}
	})
	t.Run("forced", func(t *testing.T) {
		exact := "exact"
		if p := build(t, extensions.BuildSystemPromptOptions{ForceSystemPrompt: &exact, Cwd: "/tmp"}); p != "exact" {
			t.Errorf("prompt = %q", p)
		}
	})
	t.Run("sections", func(t *testing.T) {
		p := build(t, extensions.BuildSystemPromptOptions{CustomPrompt: "You are Exact.", AppendSystemPrompt: "Additional instructions.",
			ContextFiles: []extensions.ContextFile{{Path: "/tmp/AGENTS.md", Content: "Project instructions."}}, SelectedTools: none, Cwd: "/tmp",
			Sections: []extensions.Section{{Name: "house", Content: "House."}}})
		for _, want := range []string{"<addendum>\nAdditional instructions.\n</addendum>",
			"<project_context>\nProject-specific instructions and guidelines:\n\n<project_instructions path=\"/tmp/AGENTS.md\">",
			"<cwd>\n/tmp\n</cwd>\n\n<house>\nHouse.\n</house>"} {
			if !strings.Contains(p, want) {
				t.Errorf("no %q in:\n%s", want, p)
			}
		}
		if _, err := BuildSystemPrompt(extensions.BuildSystemPromptOptions{Sections: []extensions.Section{{Name: "preamble", Content: "x"}}}); err == nil {
			t.Error("a section named preamble")
		}
	})
	t.Run("default tools", func(t *testing.T) {
		p := build(t, extensions.BuildSystemPromptOptions{ToolSnippets: map[string]string{"read": "Read file contents", "bash": "Execute bash commands",
			"edit": "Make surgical edits", "write": "Create or overwrite files"}, Cwd: "/tmp"})
		for _, want := range []string{"- read:", "- bash:", "- edit:", "- write:"} {
			if !strings.Contains(p, want) {
				t.Errorf("no %q", want)
			}
		}
	})
	for _, c := range []struct {
		tools []string
		want  string
	}{{[]string{"powershell"}, "Use PowerShell for file operations"}, {[]string{"bash", "powershell"}, "Use bash or PowerShell for file operations"}} {
		if p := build(t, extensions.BuildSystemPromptOptions{SelectedTools: c.tools, Cwd: "/tmp"}); !strings.Contains(p, c.want) {
			t.Errorf("%v: no %q", c.tools, c.want)
		}
	}
	t.Run("snippets", func(t *testing.T) {
		with := build(t, extensions.BuildSystemPromptOptions{SelectedTools: []string{"read", "dynamic_tool"},
			ToolSnippets: map[string]string{"dynamic_tool": "Run dynamic test behavior"}, Cwd: "/tmp"})
		without := build(t, extensions.BuildSystemPromptOptions{SelectedTools: []string{"read", "dynamic_tool"}, Cwd: "/tmp"})
		if !strings.Contains(with, "- dynamic_tool: Run dynamic test behavior") || strings.Contains(without, "dynamic_tool") {
			t.Errorf("with:\n%s\nwithout:\n%s", with, without)
		}
	})
	t.Run("guidelines", func(t *testing.T) {
		p := build(t, extensions.BuildSystemPromptOptions{SelectedTools: []string{"read", "dynamic_tool"},
			PromptGuidelines: []string{"Use dynamic_tool for summaries.", "  Use dynamic_tool for summaries.  ", "   "}, Cwd: "/tmp"})
		if strings.Count(p, "- Use dynamic_tool for summaries.") != 1 {
			t.Errorf("prompt:\n%s", p)
		}
	})
	t.Run("skills", func(t *testing.T) {
		for _, custom := range []string{"", "Custom system prompt"} {
			p := build(t, extensions.BuildSystemPromptOptions{CustomPrompt: custom, SelectedTools: []string{"bash"}, Skills: []extensions.PromptSkill{testSkill},
				Cwd: "/tmp"})
			for _, want := range []string{"<skills>", "<available_skills>", "<name>test-skill</name>", "Use bash to load a skill's file",
				"Resolve relative paths against the skill's directory (parent of SKILL.md). Use absolute paths in tool calls."} {
				if !strings.Contains(p, want) {
					t.Errorf("custom %q: no %q", custom, want)
				}
			}
		}
		if p := build(t, extensions.BuildSystemPromptOptions{SelectedTools: []string{"write"}, Skills: []extensions.PromptSkill{testSkill}, Cwd: "/tmp"}); strings.Contains(p, "<available_skills>") {
			t.Error("skills without read or bash")
		}
	})
	t.Run("hidden tools", func(t *testing.T) {
		build := func(hidden []string) string {
			return build(t, extensions.BuildSystemPromptOptions{SelectedTools: []string{"read", "bash", "run"}, HiddenTools: hidden,
				ToolSnippets:   map[string]string{"read": "Read files", "bash": "Run commands", "run": "Run a task"},
				ToolGuidelines: map[string][]string{"read": {"Use read for files."}, "run": {"Prefer run."}},
				Skills:         []extensions.PromptSkill{testSkill}, Cwd: "/tmp"})
		}
		p := build([]string{"read", "bash"})
		if !strings.Contains(p, "<tools>\n- run: Run a task\n") || strings.Contains(p, "- read: ") || strings.Contains(p, "Use read for files.") ||
			strings.Contains(p, "Use bash for file operations") || !strings.Contains(p, "- Prefer run.") {
			t.Errorf("prompt:\n%s", p)
		}
		if !strings.Contains(p, "\nLoad a skill's file when the task matches its description.") ||
			!strings.Contains(build([]string{"read"}), "Use bash to load a skill's file") ||
			!strings.Contains(build(nil), "Use the read tool to load a skill's file") {
			t.Error("skills with a hidden reader")
		}
	})
}
