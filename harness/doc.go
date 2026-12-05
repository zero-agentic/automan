// Package harness is a foundation for AI agents, in layers:
//
//   - golden: golden files for tests
//   - frontmatter: the YAML front matter of Markdown files
//   - ai: models, messages, events, streams and costs
//   - ai/api: the model APIs
//   - ai/providers: the known providers and their models
//   - models: the providers of the settings, known and added
//   - agent: the agent loop
//   - session: a conversation's file
//   - compaction: summaries of what a conversation outgrew
//   - skills: skills in the Agent Skills format, and the tool that reads them
//   - runtime: one conversation, and the usage log
//
// Each package imports the standard library and the packages
// imports_test.go allows it.
package harness
