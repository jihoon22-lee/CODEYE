package domain

import "slices"

// ModelEfforts are the reasoning effort levels an operator may set for model
// calls (docs/REVIEW.md#역할별-모델-설정). Which of them a model accepts is the
// provider's rule: OpenAI's Responses models take minimal to high (some
// xhigh), Anthropic's take low to max. A level the provider refuses fails the
// call; it is never replaced by another level.
var ModelEfforts = []string{"minimal", "low", "medium", "high", "xhigh", "max"}

// ValidModelEffort reports whether s is one of ModelEfforts.
func ValidModelEffort(s string) bool { return slices.Contains(ModelEfforts, s) }
