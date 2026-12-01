package domain

import "slices"

// ModelEfforts are the reasoning effort levels an operator may set for model
// calls (docs/REVIEW.md#역할별-모델-설정). Which of them a model accepts is the
// provider's rule and is not checked here; OpenCode passes the value through
// and the Anthropic SDK refuses a level outside its own list before sending.
// A level that is refused fails the call; it is never replaced by another level.
var ModelEfforts = []string{"minimal", "low", "medium", "high", "xhigh", "max"}

// ValidModelEffort reports whether s is one of ModelEfforts.
func ValidModelEffort(s string) bool { return slices.Contains(ModelEfforts, s) }
