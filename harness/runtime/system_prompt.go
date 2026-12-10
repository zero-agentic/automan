package runtime

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/zero-agentic/automan/harness/extensions"
)

// Preamble is the built prompt's first section when neither CustomPrompt
// nor the options' own Preamble replaces it.
const Preamble = "You are a coding assistant running inside Automan, an agent harness. Help people inspect files and get their work done."

var sectionName = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)

// BuildSystemPrompt is the system prompt of o: ForceSystemPrompt as it is,
// or the sections of BuildSystemPromptSections joined by a blank line.
func BuildSystemPrompt(o extensions.BuildSystemPromptOptions) (string, error) {
	if o.ForceSystemPrompt != nil {
		return *o.ForceSystemPrompt, nil
	}
	sections, err := BuildSystemPromptSections(o)
	if err != nil {
		return "", err
	}
	texts := make([]string, len(sections))
	for i, s := range sections {
		texts[i] = s.Content
	}
	return strings.Join(texts, "\n\n"), nil
}

// BuildSystemPromptSections are the prompt's sections in order: the
// preamble as it is, every other one wrapped in a tag of its name.
func BuildSystemPromptSections(input extensions.BuildSystemPromptOptions) ([]extensions.Section, error) {
	o := extensions.NormalizeBuildSystemPromptOptions(input)
	for _, s := range o.Sections {
		if !sectionName.MatchString(s.Name) || s.Name == "preamble" {
			return nil, fmt.Errorf("invalid system prompt section name: %s", s.Name)
		}
	}
	declared := slices.DeleteFunc(slices.Clone(o.SelectedTools), func(n string) bool { return slices.Contains(o.HiddenTools, n) })
	var out []extensions.Section
	add := func(name, content string) {
		if i := slices.IndexFunc(out, func(s extensions.Section) bool { return s.Name == name }); i >= 0 {
			out[i].Content = content
			return
		}
		out = append(out, extensions.Section{Name: name, Content: content})
	}
	if o.CustomPrompt != "" {
		add("preamble", o.CustomPrompt)
	} else {
		preamble := Preamble
		if o.Preamble != "" {
			preamble = o.Preamble
		}
		add("preamble", preamble)
		var lines []string
		for _, name := range declared {
			if s := o.ToolSnippets[name]; s != "" {
				lines = append(lines, "- "+name+": "+s)
			}
		}
		tools := "(none)"
		if len(lines) > 0 {
			tools = strings.Join(lines, "\n")
		}
		add("tools", tools+"\n\nAdditional tools may be available.")
		add("rules", buildRules(declared, o.ToolGuidelines, o.PromptGuidelines))
	}
	if o.AppendSystemPrompt != "" {
		add("addendum", o.AppendSystemPrompt)
	}
	if len(o.ContextFiles) > 0 {
		add("project_context", renderProjectContext(o.ContextFiles))
	}
	if len(o.Skills) > 0 {
		var reader string
		for _, r := range []string{"read", "bash"} {
			if slices.Contains(declared, r) {
				reader = r
				break
			}
		}
		if reader == "" && (slices.Contains(o.SelectedTools, "read") || slices.Contains(o.SelectedTools, "bash")) {
			reader = "indirect"
		}
		if reader != "" {
			if p := strings.TrimSpace(FormatSkillsForPrompt(o.Skills, reader)); p != "" {
				add("skills", p)
			}
		}
	}
	if o.Cwd != "" {
		// A session with no folder has no cwd section.
		add("cwd", strings.ReplaceAll(o.Cwd, `\`, "/"))
	}
	for _, s := range o.Sections {
		if s.Content != "" {
			add(s.Name, s.Content)
		}
	}
	for i := range out {
		if out[i].Name != "preamble" {
			out[i].Content = "<" + out[i].Name + ">\n" + out[i].Content + "\n</" + out[i].Name + ">"
		}
	}
	return out, nil
}

func renderProjectContext(files []extensions.ContextFile) string {
	parts := []string{"Project-specific instructions and guidelines:"}
	for _, f := range files {
		parts = append(parts, `<project_instructions path="`+f.Path+`">`+"\n"+f.Content+"\n</project_instructions>")
	}
	return strings.Join(parts, "\n\n")
}

func buildRules(selected []string, toolGuidelines map[string][]string, promptGuidelines []string) string {
	var rules []string
	seen := map[string]bool{}
	addRule := func(r string) {
		r = strings.TrimSpace(r)
		if r == "" || seen[r] {
			return
		}
		seen[r] = true
		rules = append(rules, r)
	}
	hasBash, hasPowerShell := slices.Contains(selected, "bash"), slices.Contains(selected, "powershell")
	if (hasBash || hasPowerShell) && !slices.Contains(selected, "grep") && !slices.Contains(selected, "find") && !slices.Contains(selected, "ls") {
		switch {
		case hasBash && hasPowerShell:
			addRule("Use bash or PowerShell for file operations like listing, searching, and finding files")
		case hasPowerShell:
			addRule("Use PowerShell for file operations like listing, searching, and finding files")
		default:
			addRule("Use bash for file operations like ls, rg, find")
		}
	}
	for _, name := range selected {
		for _, r := range toolGuidelines[name] {
			addRule(r)
		}
	}
	for _, r := range promptGuidelines {
		addRule(r)
	}
	addRule("Be concise in your responses")
	addRule("Show file paths clearly when working with files")
	for i, r := range rules {
		rules[i] = "- " + r
	}
	return strings.Join(rules, "\n")
}

// FormatSkillsForPrompt lists the skills the model may load, with how it
// loads them: reader is "read", "bash" or "indirect".
func FormatSkillsForPrompt(skills []extensions.PromptSkill, reader string) string {
	var visible []extensions.PromptSkill
	for _, s := range skills {
		if !s.DisableModelInvocation {
			visible = append(visible, s)
		}
	}
	if len(visible) == 0 {
		return ""
	}
	how := "Load a skill's file when the task matches its description."
	switch reader {
	case "read":
		how = "Use the read tool to load a skill's file when the task matches its description."
	case "bash":
		how = "Use bash to load a skill's file when the task matches its description."
	}
	lines := []string{
		"\n\nThe following skills provide specialized instructions for specific tasks.",
		how,
		"Resolve relative paths against the skill's directory (parent of SKILL.md). Use absolute paths in tool calls.",
		"",
		"<available_skills>",
	}
	for _, s := range visible {
		lines = append(lines, "  <skill>",
			"    <name>"+escapeXML(s.Name)+"</name>",
			"    <description>"+escapeXML(s.Description)+"</description>",
			"    <location>"+escapeXML(s.FilePath)+"</location>",
			"  </skill>")
	}
	lines = append(lines, "</available_skills>")
	return strings.Join(lines, "\n")
}

var xmlEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&apos;")

func escapeXML(s string) string { return xmlEscaper.Replace(s) }
