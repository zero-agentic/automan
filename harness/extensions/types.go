// Package extensions is the extension runner of an agent session: an
// extension registers handlers for the session's events and tools, and
// the runner calls them in the order the extensions were loaded. The host
// (harness/runtime) fires the events and binds the actions.
package extensions

import (
	"context"
	"time"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/models"
	"github.com/zero-agentic/automan/harness/session"
)

// Extension registers handlers and tools.
type Extension func(api *API)

// UI context

// DialogOptions are the options of a dialog.
type DialogOptions struct {
	// Context dismisses the dialog when done; nil is none.
	Context context.Context
	// Timeout dismisses the dialog after it; 0 is none.
	Timeout time.Duration
}

// WidgetPlacement is where a widget shows.
type WidgetPlacement string

const (
	AboveEditor WidgetPlacement = "aboveEditor"
	BelowEditor WidgetPlacement = "belowEditor"
)

// WidgetOptions are the options of a widget.
type WidgetOptions struct {
	// Placement is AboveEditor when empty.
	Placement WidgetPlacement
}

// NotifyLevel is how a notification reads.
type NotifyLevel string

const (
	NotifyInfo    NotifyLevel = "info"
	NotifyWarning NotifyLevel = "warning"
	NotifyError   NotifyLevel = "error"
)

// UIContext is what an extension asks of the person and shows them. The
// dialogs report false when they were dismissed.
type UIContext interface {
	Select(title string, options []string, o DialogOptions) (string, bool, error)
	Confirm(title, message string, o DialogOptions) (bool, error)
	Input(title, placeholder string, o DialogOptions) (string, bool, error)
	Editor(title, prefill string) (string, bool, error)
	Notify(message string, level NotifyLevel)
	// SetStatus sets the status text under key; empty clears it.
	SetStatus(key, text string)
	// SetWidget shows lines under key; nil removes it.
	SetWidget(key string, lines []string, o WidgetOptions)
	SetTitle(title string)
	SetEditorText(text string)
	EditorText() string
}

// noUI is the UI of a session nobody watches.
type noUI struct{}

func (noUI) Select(string, []string, DialogOptions) (string, bool, error) { return "", false, nil }
func (noUI) Confirm(string, string, DialogOptions) (bool, error)          { return false, nil }
func (noUI) Input(string, string, DialogOptions) (string, bool, error)    { return "", false, nil }
func (noUI) Editor(string, string) (string, bool, error)                  { return "", false, nil }
func (noUI) Notify(string, NotifyLevel)                                   {}
func (noUI) SetStatus(string, string)                                     {}
func (noUI) SetWidget(string, []string, WidgetOptions)                    {}
func (noUI) SetTitle(string)                                              {}
func (noUI) SetEditorText(string)                                         {}
func (noUI) EditorText() string                                           { return "" }

// Extension context

// ContextUsage is how much of the model's window the conversation fills.
type ContextUsage struct {
	// Tokens is nil when unknown.
	Tokens        *int64
	ContextWindow int64
	// Percent is nil when Tokens is.
	Percent *float64
}

// CompactOptions are the options of Context.Compact.
type CompactOptions struct {
	CustomInstructions string
	OnComplete         func(agent.Compaction)
	OnError            func(error)
}

// Context is what a handler or a tool knows of the session. Its
// context.Context is the agent's current signal; Background when idle.
type Context interface {
	context.Context
	UI() UIContext
	// HasUI reports whether dialogs reach a person.
	HasUI() bool
	Cwd() string
	SessionManager() session.ReadonlySessionManager
	// Model is the current model, nil when none.
	Model() *ai.Model
	ThinkingLevel() ai.ThinkingLevel
	ModelRegistry() *models.Store
	IsIdle() bool
	// Abort stops the agent's current operation with cause.
	Abort(cause error)
	HasPendingMessages() bool
	ContextUsage() *ContextUsage
	Compact(o CompactOptions)
	SystemPrompt() string
}

// Tools

// ToolAnnotations are hints about what a tool does, with MCP's meaning.
// They come from the tool's author and are not verified; permission
// extensions use them to decide which calls to confirm.
type ToolAnnotations struct {
	// ReadOnlyHint: the tool does not change its environment.
	ReadOnlyHint *bool
	// DestructiveHint: it may delete or overwrite, not only add.
	DestructiveHint *bool
	// IdempotentHint: a second call with the same arguments does nothing.
	IdempotentHint *bool
	// OpenWorldHint: it reaches an open world, such as the web.
	OpenWorldHint *bool
}

// ConstrainedSamplingConfig asks the provider to constrain a tool's
// arguments: Type "json_schema" with Strict "prefer" or "require", or
// "grammar" with Variants by grammar format.
type ConstrainedSamplingConfig struct {
	Type     string
	Strict   string
	Variants map[string]string
}

// ToolLoadout is the session's tools as PrepareLoadout sees them.
type ToolLoadout struct {
	// Declared are the active tools, in order.
	Declared []agent.AgentTool
	// Registered are every registered tool.
	Registered []agent.AgentTool
	// PromptGuidelines returns a tool's guidelines.
	PromptGuidelines func(name string) []string
}

// ToolLoadoutChanges are what PrepareLoadout changes of what the model sees.
type ToolLoadoutChanges struct {
	// Descriptions replace declared tools' descriptions, by name.
	Descriptions map[string]string
	// HiddenDeclarations are declared tools requests leave out.
	HiddenDeclarations []string
}

// ToolDefinition is a tool as an extension registers it.
type ToolDefinition struct {
	Name        string
	Label       string
	Description string
	// PromptSnippet is the one line the built system prompt lists the tool
	// with; a tool without one is not listed.
	PromptSnippet string
	// PromptGuidelines are added to the built prompt's rules while the tool
	// is active.
	PromptGuidelines []string
	Annotations      ToolAnnotations
	// Parameters is the JSON Schema of the arguments, an object.
	Parameters       map[string]any
	PrepareArguments func(args map[string]any) map[string]any
	OutputSchema     map[string]any
	// ConstrainedSampling asks the provider to constrain the arguments.
	ConstrainedSampling *ConstrainedSamplingConfig
	// DefaultActive false keeps registering from activating the tool.
	DefaultActive *bool
	// PrepareLoadout changes what the model sees while the tool is active.
	PrepareLoadout func(ToolLoadout) *ToolLoadoutChanges
	ExecutionMode  agent.ExecutionMode
	Execute        func(ctx context.Context, id string, params map[string]any, onUpdate func(agent.AgentToolResult), ec Context) (agent.AgentToolResult, error)
}

// SourceInfo is where a tool comes from: the extension that registered it.
type SourceInfo struct{ Path string }

// RegisteredTool is a tool and the extension that registered it.
type RegisteredTool struct {
	Definition ToolDefinition
	SourceInfo SourceInfo
}

// ToolInfo is a tool as GetAllTools lists it.
type ToolInfo struct {
	Name             string
	Description      string
	Parameters       map[string]any
	OutputSchema     map[string]any
	PromptGuidelines []string
	Annotations      ToolAnnotations
	SourceInfo       SourceInfo
}

// System prompt

// ContextFile is a file of instructions the prompt holds.
type ContextFile struct{ Path, Content string }

// Section is a section of the built prompt, in a tag of its name.
type Section struct{ Name, Content string }

// BuildSystemPromptOptions are what the system prompt is built of.
type BuildSystemPromptOptions struct {
	// CustomPrompt replaces the default preamble, tools and rules.
	CustomPrompt string
	// Preamble replaces the default preamble alone; the tools and rules
	// stay.
	Preamble string
	// ForceSystemPrompt, when set, is the whole prompt.
	ForceSystemPrompt *string
	// SelectedTools are the active tools; nil is read, bash, edit, write.
	SelectedTools []string
	// HiddenTools are selected tools whose declarations requests leave out.
	HiddenTools      []string
	ToolSnippets     map[string]string
	ToolGuidelines   map[string][]string
	PromptGuidelines []string
	// AppendSystemPrompt comes before the project context.
	AppendSystemPrompt string
	// Sections are added after the cwd, in order.
	Sections     []Section
	Cwd          string
	ContextFiles []ContextFile
	Skills       []PromptSkill
}

// PromptSkill is a skill as the built prompt lists it.
type PromptSkill struct {
	Name, Description, FilePath string
	DisableModelInvocation      bool
}

// NormalizeBuildSystemPromptOptions is o with its defaults and copies of
// its lists, which handlers may change.
func NormalizeBuildSystemPromptOptions(o BuildSystemPromptOptions) BuildSystemPromptOptions {
	n := o
	if o.SelectedTools == nil {
		n.SelectedTools = []string{"read", "bash", "edit", "write"}
	} else {
		n.SelectedTools = append([]string{}, o.SelectedTools...)
	}
	n.HiddenTools = append([]string{}, o.HiddenTools...)
	n.ToolSnippets = map[string]string{}
	for k, v := range o.ToolSnippets {
		n.ToolSnippets[k] = v
	}
	n.ToolGuidelines = map[string][]string{}
	for k, v := range o.ToolGuidelines {
		n.ToolGuidelines[k] = append([]string{}, v...)
	}
	n.PromptGuidelines = append([]string{}, o.PromptGuidelines...)
	n.Sections = append([]Section{}, o.Sections...)
	n.ContextFiles = append([]ContextFile{}, o.ContextFiles...)
	n.Skills = append([]PromptSkill{}, o.Skills...)
	return n
}

// Messages

// CustomMessage is a message an extension adds to the conversation: the
// model reads Content; Display says the person sees it; Details are the
// app's.
type CustomMessage struct {
	CustomType string
	Content    []ai.Content
	Display    bool
	Details    any
}

// DeliverAs is how SendMessage delivers a message while the agent runs.
type DeliverAs string

const (
	Steer    DeliverAs = "steer"
	FollowUp DeliverAs = "followUp"
	NextTurn DeliverAs = "nextTurn"
)

// SendOptions are SendMessage's options.
type SendOptions struct {
	// TriggerTurn nil is the default: queue while the agent runs, append
	// while it is idle.
	TriggerTurn *bool
	// DeliverAs is Steer when empty.
	DeliverAs DeliverAs
}

// SendUserOptions are SendUserMessage's options.
type SendUserOptions struct {
	// DeliverAs is Steer or FollowUp while the agent runs; Steer when empty.
	DeliverAs DeliverAs
}

// UsageRecord is what a model spent outside the session's own messages.
type UsageRecord struct {
	Kind     string
	Provider string
	Model    string
	Usage    ai.Usage
	Note     string
}

// Settings are the session's settings as a copy.
type Settings map[string]any

// ProviderConfig registers or overrides a provider.
type ProviderConfig struct {
	Name    string
	BaseURL string
	APIKey  string
	API     ai.API
	Headers map[string]string
	// Models replace the provider's models when set.
	Models []ai.Model
}

// VirtualModel is a selectable model that routes each request to another.
type VirtualModel struct {
	Provider, ID, Name string
	Route              func(ctx Context, m ai.Model) (ai.Model, error)
}

// McpServerConfig is how an MCP server is reached: a command or a URL.
type McpServerConfig struct {
	Command string
	Args    []string
	Env     map[string]string
	URL     string
	Headers map[string]string
}

// RegisteredMcpServer is an MCP server an extension registered.
type RegisteredMcpServer struct {
	Name          string
	Config        McpServerConfig
	ExtensionPath string
}

// ExtensionError is an error of a handler.
type ExtensionError struct {
	ExtensionPath string
	Event         string
	Error         string
}
