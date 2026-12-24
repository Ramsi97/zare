package classify

// New returns the Groq classifier when apiKey is set, otherwise Rules.
func New(apiKey, model string, rpm int) Classifier {
	if apiKey == "" {
		return Rules{}
	}
	return NewGroq(apiKey, model, rpm)
}
