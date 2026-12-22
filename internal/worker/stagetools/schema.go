package stagetools

import "encoding/json"

// props are an input schema's properties by name.
type props map[string]map[string]any

// object is the input schema of a tool with those properties.
func object(required []string, p props) json.RawMessage {
	if required == nil {
		required = []string{}
	}
	b, err := json.Marshal(map[string]any{"type": "object", "properties": p, "required": required})
	if err != nil {
		panic(err)
	}
	return b
}

func str(text string) map[string]any { return map[string]any{"type": "string", "description": text} }

func boolean(text string) map[string]any {
	return map[string]any{"type": "boolean", "description": text}
}

// integer is an integer property; a zero most leaves it open above.
func integer(least, most int, text string) map[string]any {
	m := map[string]any{"type": "integer", "minimum": least, "description": text}
	if most > 0 {
		m["maximum"] = most
	}
	return m
}

func choice(text string, values ...string) map[string]any {
	return map[string]any{"type": "string", "enum": values, "description": text}
}
