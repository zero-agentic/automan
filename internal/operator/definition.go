package operator

import (
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"

	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/frontmatter"
	"github.com/zero-agentic/automan/harness/skills"
	"github.com/zero-agentic/automan/internal/mcp"
)

// A definition is an agent's file: the Markdown of agents/<name>.md in the
// data folder, which the person writes in Settings or by hand, or one of
// Automan's own (agents/ here). Its header says which tools the agent has
// and with what limits; its body is the system prompt. Automan's rules, the
// tools a task cannot go without and the schedule's rules are added to what
// the file says (systemPrompt, Definition.tools); what Automan never grants
// is refused (check).

//go:embed agents/*.md
var builtinFiles embed.FS

// The words of a body that Automan fills in.
const (
	rulesMark = "{{rules}}"
	stepsMark = "{{steps}}"
)

// What a definition may ask for.
const (
	maxDescription = 300
	maxBody        = 8000
	maxSteps       = 500
	maxMinutes     = 240
	maxCost        = 50.0
)

// Kind is what a definition does.
type Kind string

// The kinds of definition. An operator does one task on one phone. The
// orchestrator splits a goal and hands tasks to operators (orchestrator.go);
// the desk (KindDesk, desk.go) works with files, datasets and tasks without
// a phone. Both are Automan's own, and a person's file of either kind is
// refused.
const (
	KindOperator     Kind = "operator"
	KindOrchestrator Kind = "orchestrator"
)

// Definition is an agent: how a task is done, as a file says it.
type Definition struct {
	Name        string
	Description string
	Kind        Kind
	// Tools are the patterns of the file: names, with * and ? globs, and
	// -name to take out what an earlier one put in.
	Tools []string
	// Model is a model of the person's service; empty is the person's own.
	Model string
	// Steps, Minutes and Cost are the limits; 0 keeps the person's own.
	Steps, Minutes int
	Cost           float64
	// Skills are the person's skills the agent has; nil is all of them.
	Skills []string
	// Extensions are the names of the agent's extensions, in the order
	// they run: at least one, each of its kind's (ExtensionNames).
	Extensions []string
	// Body is the system prompt, which may hold the words {{rules}} and
	// {{steps}}.
	Body    string
	Builtin bool
	// Path is the person's file; empty for a built-in.
	Path string
}

// DefProblem is a person's file that was refused, and why.
type DefProblem struct {
	File string // the file's name
	Name string // File without .md: what Delete takes; empty for the folder
	Err  error
}

// Errors of the definitions.
var (
	ErrDefinitionExists   = errors.New("an agent of that name exists")
	ErrDefinitionNotFound = errors.New("no such agent file")
)

// Definitions are the agents a task can run: Automan's own and the person's.
type Definitions struct {
	dir string
	mu  sync.Mutex // serves the writers
}

// OpenDefinitions returns the definitions of a folder; "" has the built-ins
// only. The folder is read on each call, so the person's edits show at once.
func OpenDefinitions(dir string) *Definitions { return &Definitions{dir: dir} }

// builtins are the definitions that come with Automan, by name. They are
// never refused: a test parses them all.
var builtins = sync.OnceValue(func() []Definition {
	entries, err := builtinFiles.ReadDir("agents")
	if err != nil {
		panic("harness: " + err.Error())
	}
	var out []Definition
	for _, e := range entries {
		data, err := builtinFiles.ReadFile("agents/" + e.Name())
		if err == nil {
			var d Definition
			if d, err = ParseDefinition(e.Name(), data, true); err == nil {
				out = append(out, d)
			}
		}
		if err != nil {
			panic(fmt.Sprintf("harness: built-in agent %s: %v", e.Name(), err))
		}
	}
	// The operator first, the agent people's own definitions are made like.
	kinds := []Kind{KindOperator, KindOrchestrator, KindDesk}
	slices.SortStableFunc(out, func(a, b Definition) int { return slices.Index(kinds, a.Kind) - slices.Index(kinds, b.Kind) })
	return out
})

// isBuiltin reports whether a built-in has the name: its file is named so.
// It reads the files rather than builtins, which parse them with it.
func isBuiltin(name string) bool {
	_, err := fs.Stat(builtinFiles, "agents/"+name+".md")
	return err == nil
}

// List returns the definitions, the built-ins first (the orchestrator among
// them), then the person's by name, and the person's files that were refused.
func (d *Definitions) List() (defs []Definition, problems []DefProblem) {
	defs = slices.Clone(builtins())
	if d.dir == "" {
		return defs, nil
	}
	entries, err := os.ReadDir(d.dir)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			problems = append(problems, DefProblem{File: d.dir, Err: err})
		}
		return defs, problems
	}
	first := len(defs)
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".md") || strings.HasPrefix(name, ".") {
			continue
		}
		file := filepath.Join(d.dir, name)
		def, err := readDefinition(file)
		if err != nil {
			problems = append(problems, DefProblem{File: name, Name: strings.TrimSuffix(name, ".md"), Err: err})
			continue
		}
		defs = append(defs, def)
	}
	slices.SortFunc(defs[first:], func(a, b Definition) int { return strings.Compare(a.Name, b.Name) })
	return defs, problems
}

func readDefinition(file string) (Definition, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return Definition{}, err
	}
	return ParseDefinition(file, data, false)
}

// Get returns the definition with the name; false when there is none or the
// person's file was refused.
func (d *Definitions) Get(name string) (Definition, bool) {
	def, err := d.load(name)
	return def, err == nil
}

// load is Get with the reason; the empty name is the built-in operator.
func (d *Definitions) load(name string) (Definition, error) {
	if name == "" {
		name = operatorName
	}
	if i := slices.IndexFunc(builtins(), func(b Definition) bool { return b.Name == name }); i >= 0 {
		return builtins()[i], nil
	}
	if d.dir == "" || skills.CheckName(name) != nil {
		return Definition{}, fmt.Errorf("no agent named %q", name)
	}
	def, err := readDefinition(filepath.Join(d.dir, name+".md"))
	if errors.Is(err, fs.ErrNotExist) {
		return Definition{}, fmt.Errorf("no agent named %q", name)
	}
	return def, err
}

// Write checks def as ParseDefinition checks a file, and saves it as the
// person's <name>.md. old is the file's name before the edit: "" creates it,
// the same name edits it in place, and another name renames it, keeping the
// old file when that fails. A name that is taken, by a refused file too, is
// refused, and so is a built-in's.
func (d *Definitions) Write(old string, def Definition) error {
	def.Builtin = false
	def, err := check(def)
	if err != nil {
		return err
	}
	if d.dir == "" {
		return errors.New("no folder to keep agents in")
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	dest := filepath.Join(d.dir, def.Name+".md")
	_, err = os.Lstat(dest)
	if taken := err == nil; taken && old != def.Name {
		return ErrDefinitionExists
	}
	var from string
	if old != "" {
		if from, err = d.file(old); err != nil {
			return err
		}
	}
	text, err := fileText(def)
	if err != nil {
		return err
	}
	if err := replaceFile(dest, text); err != nil {
		return err
	}
	if from != "" && from != dest {
		if err := os.Remove(from); err != nil {
			os.Remove(dest)
			return err
		}
	}
	return nil
}

// RenameSkill renames the skill old to name in every agent that lists it. A
// refused file is left as it is; a file that cannot be written does not stop
// the others, and the errors are joined.
func (d *Definitions) RenameSkill(old, name string) error {
	if d.dir == "" {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	defs, _ := d.List()
	var errs []error
	for _, def := range defs {
		if def.Builtin || !slices.Contains(def.Skills, old) {
			continue
		}
		var list []string
		for _, s := range def.Skills {
			if s == old {
				s = name
			}
			if !slices.Contains(list, s) {
				list = append(list, s)
			}
		}
		def.Skills = list
		text, err := fileText(def)
		if err == nil {
			err = replaceFile(def.Path, text)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("agent %s: %w", def.Name, err))
		}
	}
	return errors.Join(errs...)
}

// Delete removes a file of the person's agents: a definition, or a refused
// file, by the name List gives (DefProblem.Name).
func (d *Definitions) Delete(name string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	file, err := d.file(name)
	if err != nil {
		if isBuiltin(name) {
			return fmt.Errorf("%q is built in", name)
		}
		return err
	}
	return os.Remove(file)
}

// file returns the path of the file <name>.md of the folder, whatever is in
// it, for a name that is one file's: a refused file has no valid name.
func (d *Definitions) file(name string) (string, error) {
	if d.dir == "" || name == "" || strings.HasPrefix(name, ".") || strings.ContainsAny(name, "/\\\x00") {
		return "", ErrDefinitionNotFound
	}
	file := filepath.Join(d.dir, name+".md")
	if info, err := os.Lstat(file); err != nil || !info.Mode().IsRegular() {
		return "", ErrDefinitionNotFound
	}
	return file, nil
}

// defFile is the header of a definition's file.
type defFile struct {
	Name        string     `yaml:"name"`
	Kind        string     `yaml:"kind,omitempty"`
	Description string     `yaml:"description"`
	Tools       []string   `yaml:"tools,omitempty"`
	Model       string     `yaml:"model,omitempty"`
	Limits      *defLimits `yaml:"limits,omitempty"`
	// A pointer, so that skills: [] (none) is told from no skills: (all).
	Skills     *[]string `yaml:"skills,omitempty"`
	Extensions []string  `yaml:"extensions,omitempty"`
}

// fileText is the file of a definition: its header and its prompt.
func fileText(def Definition) ([]byte, error) {
	head, err := yaml.Marshal(fileOf(def))
	if err != nil {
		return nil, err
	}
	return []byte("---\n" + string(head) + "---\n" + def.Body + "\n"), nil
}

// defLimits is limits: inherit, or the mapping.
type defLimits struct {
	Steps   int     `yaml:"steps,omitempty"`
	Minutes int     `yaml:"minutes,omitempty"`
	Cost    float64 `yaml:"cost,omitempty"`
}

func (l *defLimits) UnmarshalYAML(n *yaml.Node) error {
	switch {
	case n.Kind == yaml.ScalarNode && n.Value == "inherit":
		*l = defLimits{}
		return nil
	case n.Kind != yaml.MappingNode:
		return errors.New("limits: want inherit, or steps, minutes and cost")
	}
	// A node decodes loosely, so the keys are checked here.
	for i := 0; i < len(n.Content); i += 2 {
		if k := n.Content[i].Value; k != "steps" && k != "minutes" && k != "cost" {
			return fmt.Errorf("limits: unknown field %q", k)
		}
	}
	type plain defLimits
	return n.Decode((*plain)(l))
}

func fileOf(d Definition) defFile {
	f := defFile{Name: d.Name, Kind: string(d.Kind), Description: d.Description, Tools: d.Tools, Model: d.Model, Extensions: d.Extensions}
	if d.Steps != 0 || d.Minutes != 0 || d.Cost != 0 {
		f.Limits = &defLimits{Steps: d.Steps, Minutes: d.Minutes, Cost: d.Cost}
	}
	if d.Skills != nil {
		f.Skills = &d.Skills
	}
	return f
}

// ParseDefinition reads a definition from the bytes of a file, named
// <name>.md, and refuses it when it asks for what Automan never grants. A
// built-in is Automan's own and may be named what a person's may not.
func ParseDefinition(file string, data []byte, builtin bool) (Definition, error) {
	head, body, err := frontmatter.Split(data)
	if err != nil {
		return Definition{}, err
	}
	var f defFile
	if err := frontmatter.Decode(head, &f, true); err != nil {
		return Definition{}, err
	}
	def := Definition{Name: f.Name, Kind: Kind(f.Kind), Description: f.Description, Tools: f.Tools, Model: f.Model,
		Extensions: f.Extensions, Body: string(body), Builtin: builtin}
	if f.Limits != nil {
		def.Steps, def.Minutes, def.Cost = f.Limits.Steps, f.Limits.Minutes, f.Limits.Cost
	}
	if f.Skills != nil {
		def.Skills = slices.Clone(*f.Skills)
	}
	if def, err = check(def); err != nil {
		return Definition{}, err
	}
	if want := strings.TrimSuffix(filepath.Base(file), ".md"); def.Name != want {
		return Definition{}, fmt.Errorf("name %q is not the file's name %q", def.Name, want)
	}
	if !builtin {
		def.Path = file
	}
	return def, nil
}

// check is where a definition is judged, whether it was read from a file or
// written in Settings. It returns the definition tidied (trimmed, "inherit"
// as empty, the kind as the operator when it says none), or why it is
// refused.
func check(d Definition) (Definition, error) {
	d.Name, d.Description = strings.TrimSpace(d.Name), strings.TrimSpace(d.Description)
	d.Model, d.Body = strings.TrimSpace(d.Model), strings.TrimSpace(d.Body)
	if err := skills.CheckName(d.Name); err != nil {
		return d, err
	}
	if !d.Builtin && isBuiltin(d.Name) {
		return d, fmt.Errorf("name %q is built in", d.Name)
	}
	switch d.Kind {
	case "":
		d.Kind = KindOperator
	case KindOperator:
	case KindOrchestrator, KindDesk:
		if !d.Builtin {
			return d, fmt.Errorf("kind %s is Automan's own", d.Kind)
		}
	default:
		return d, fmt.Errorf("kind %q: only operator", d.Kind)
	}
	switch n := utf8.RuneCountInString(d.Description); {
	case n == 0:
		return d, errors.New("no description")
	case n > maxDescription:
		return d, fmt.Errorf("description has %d characters, %d at most", n, maxDescription)
	}
	switch n := utf8.RuneCountInString(d.Body); {
	case n == 0:
		return d, errors.New("no prompt")
	case n > maxBody:
		return d, fmt.Errorf("the prompt has %d characters, %d at most", n, maxBody)
	case strings.Count(d.Body, rulesMark) > 1:
		return d, fmt.Errorf("the prompt has %s more than once", rulesMark)
	}
	d.Tools = slices.Clone(d.Tools)
	for i, p := range d.Tools {
		d.Tools[i] = strings.TrimSpace(p)
		if err := checkTool(d.Kind, d.Tools[i]); err != nil {
			return d, err
		}
	}
	d.Extensions = slices.Clone(d.Extensions)
	for i, e := range d.Extensions {
		d.Extensions[i] = strings.TrimSpace(e)
	}
	if d.Model == "inherit" {
		d.Model = ""
	}
	switch {
	case d.Steps < 0 || d.Steps > maxSteps:
		return d, fmt.Errorf("steps: 1 to %d", maxSteps)
	case d.Minutes < 0 || d.Minutes > maxMinutes:
		return d, fmt.Errorf("minutes: 1 to %d", maxMinutes)
	case !(d.Cost >= 0 && d.Cost <= maxCost): // also true for NaN
		return d, fmt.Errorf("cost: up to US$%.0f", maxCost)
	}
	if err := checkExtensions(d.Kind, d.Extensions); err != nil {
		return d, err
	}
	return d, nil
}

// checkTool refuses a pattern of a definition's tools that names what
// Automan never grants, or a tool the kind does not have: an operator has the
// MCP server's tools and its own three, an orchestrator its own
// (orchestratorNames) and skill and finish. A glob never matches what is
// never granted: the task leaves it out (Definition.tools).
func checkTool(kind Kind, p string) error {
	name := strings.TrimPrefix(p, "-")
	if name == "" {
		return errors.New("tools: an empty entry")
	}
	if _, err := path.Match(name, ""); err != nil {
		return fmt.Errorf("tools: %q is not a pattern", p)
	}
	switch {
	case kind == KindDesk:
		return errors.New("tools: a desk's tools are its extensions'")
	case strings.ContainsAny(name, `*?[\`):
		return nil
	case kind == KindOrchestrator:
		if name != skillName && name != finishName && !slices.Contains(orchestratorNames, name) {
			return fmt.Errorf("tools: no tool named %q", name)
		}
	case forbidden(name) && !strings.HasPrefix(p, "-"):
		return fmt.Errorf("tools: Automan never gives %s to a task", name)
	case name != rememberName && name != skillName && name != finishName && !slices.Contains(mcp.ToolNames(), name):
		return fmt.Errorf("tools: no tool named %q", name)
	}
	return nil
}

// tools are the tools a task of d has, from those the MCP server offers (in
// its order): what the patterns pick, less what Automan never grants
// (forbiddenFor); then remember when the task uses notes and d picked it, which
// a row of a batch job never does: nobody goes through 20 rows of suggestions;
// skill and finish, which every task has, last.
func (d Definition) tools(server []ai.Tool, sch *Scheduled, job *jobRef, memory bool) []ai.Tool {
	names := make([]string, 0, len(server)+1)
	for _, t := range server {
		names = append(names, t.Name)
	}
	names = append(names, rememberName)
	picked := map[string]bool{}
	for _, p := range d.Tools {
		name, drop := strings.CutPrefix(p, "-")
		for _, n := range names {
			if ok, _ := path.Match(name, n); ok {
				picked[n] = !drop
			}
		}
	}
	var out []ai.Tool
	for _, t := range server {
		if picked[t.Name] && !forbiddenFor(sch, job, t.Name) {
			out = append(out, t)
		}
	}
	if memory && job == nil && picked[rememberName] {
		out = append(out, rememberTool)
	}
	return append(out, skillTool, finishFor(sch, job))
}

// resolveModel is the model ref names, if model knows it.
func resolveModel(model func(string) (ai.Model, bool), ref string) (ai.Model, bool) {
	if model == nil {
		return ai.Model{}, false
	}
	return model(ref)
}

// apply is cfg with the model and limits d sets, for a task that starts.
// model resolves the definition's model, provider/model (Options.Model);
// one that is not on in Settings › Providers is an error.
func (d Definition) apply(cfg Config, model func(string) (ai.Model, bool)) (Config, error) {
	if d.Model != "" {
		m, ok := resolveModel(model, d.Model)
		if !ok {
			return cfg, fmt.Errorf("agent %s: model %s is not on in Settings › Providers", d.Name, d.Model)
		}
		cfg = cfg.withModel(m)
	}
	if d.Steps > 0 {
		cfg.MaxSteps = d.Steps
	}
	if d.Minutes > 0 {
		cfg.MaxTime = time.Duration(d.Minutes) * time.Minute
	}
	if d.Cost > 0 {
		cfg.MaxCost = d.Cost
	}
	return cfg, nil
}
