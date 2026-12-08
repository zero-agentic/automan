// Package harness is a foundation for AI agents, in layers:
//
//   - golden: golden files for tests
//   - frontmatter: the YAML front matter of Markdown files
//   - schema: JSON Schema validation, with coercion
//   - ai: models, messages, events, streams, costs, and the validation of
//     tool arguments
//   - ai/api: the model APIs
//   - ai/providers: the known providers and their models
//   - models: the providers of the settings, known and added
//   - agent: the agent loop
//   - session: a conversation's file
//   - compaction: summaries of what a conversation outgrew
//   - skills: skills in the Agent Skills format, and the tool that reads them
//   - extensions: the extension runner: events, tools, the API extensions get
//   - runtime: one conversation, its extension runner and system prompt, and the usage log
//
// Each package imports the standard library and the packages
// imports_test.go allows it.
package harness
