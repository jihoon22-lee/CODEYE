package report

// ProviderAnswer is one answer of the model provider that review calls of
// the report ended with (record.Call's provider detail, A136): the HTTP
// status (0 when OpenCode named none), OpenCode's error type, the calls
// that ended on it and the calls not sent because an earlier call had.
type ProviderAnswer struct {
	Status  int
	Error   string
	Ended   int
	NotSent int
}

// ProviderAnswers groups the review calls that carry provider detail by
// status and error type, in the order the calls are listed. It reads the
// stored calls only, so a report without such calls renders as before.
func (r Report) ProviderAnswers() []ProviderAnswer {
	var out []ProviderAnswer
	for _, c := range r.Coverage.ReviewCalls {
		if c.ProviderStatus == 0 && c.ProviderError == "" && !c.ProviderEarlier {
			continue
		}
		i := 0
		for i < len(out) && (out[i].Status != c.ProviderStatus || out[i].Error != c.ProviderError) {
			i++
		}
		if i == len(out) {
			out = append(out, ProviderAnswer{Status: c.ProviderStatus, Error: c.ProviderError})
		}
		if c.ProviderEarlier {
			out[i].NotSent++
		} else {
			out[i].Ended++
		}
	}
	return out
}
