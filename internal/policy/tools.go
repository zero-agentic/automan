package policy

// ToolAct is a call of a tool that is not the phone's (a file, dataset or
// task tool), as the tool's annotations describe it.
type ToolAct struct {
	// ReadOnly is the tool's readOnlyHint: it changes nothing.
	ReadOnly bool
	// Destructive is the tool's destructiveHint: it may delete or overwrite.
	// Nil counts as true, as MCP reads a missing hint.
	Destructive *bool
	// OpenWorld is the tool's openWorldHint: it starts work outside the
	// conversation, on the person's phones.
	OpenWorld bool
	// Scratch says the call writes only inside the conversation's own folder.
	Scratch bool
}

// ToolVerdict is what mode m does with the call a: Allow, Ask, or Deny
// for a tool Read only does not offer.
//
//	Mode          read-only  not destructive (or scratch)  open world  destructive
//	Read only     allow      deny                          deny        deny
//	Rules         allow      allow                         ask         ask
//	Auto          allow      allow                         allow       ask
//	Full access   allow      allow                         allow       allow
//
// An empty mode is Auto, as in the rules file.
func ToolVerdict(m Mode, a ToolAct) Decision {
	switch {
	case a.ReadOnly:
		return Allow
	case m == ModeReadOnly:
		return Deny
	case m == ModeRules && a.OpenWorld:
		return Ask
	case m == ModeFull || a.Scratch || a.Destructive != nil && !*a.Destructive:
		return Allow
	}
	return Ask
}
