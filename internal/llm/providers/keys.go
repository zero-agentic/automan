package providers

// KeyName is the name the API key of a provider is saved under
// (secret.ModelKeyAccount on a computer, the phone apps' own stores): its
// id, or the API's name for the custom entries. Empty is Anthropic.
func KeyName(provider string) string {
	switch provider {
	case CustomOpenAI:
		return OpenAI
	case "", CustomAnthropic:
		return Anthropic
	}
	return provider
}

// KeyOptional reports whether a provider may be used without a key: a
// server on the person's own computer, or a provider the person added,
// whose address may need none.
func KeyOptional(provider string) bool {
	s, ok := lookup(provider)
	return !ok || s.KeyOptional
}
