package opencode

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// An OpenCode configuration file has two provider forms. OpenCode 1.x writes
// `provider` (npm, options, models with limit). OpenCode 2.x writes
// `providers` (package, settings, headers, compatibility, models with
// modelID, limit, cost and capabilities) and still reads the first. Both are
// read into the same nativeEntry, which the one managed profile is built
// from. Only connection fields are read: a file's mcp, lsp, plugins, agents,
// commands, permissions, instructions and a model's capabilities never
// reach a call.

// nativeEntry is the selected provider and model of a configuration file in
// the form the managed profile is built from.
type nativeEntry struct {
	provider nativeProvider
	options  nativeOptions
	selected nativeModel
	// compat is the merged compatibility of a 2.x entry; nil for 1.x.
	compat map[string]any
	// providerOK says the provider entry itself could be read (also when it
	// does not exist); ok says the options and the model entry could too.
	providerOK, ok bool
}

// defaultModel is the file's model as PROVIDER/MODEL: a string, or the
// providerID and model of OpenCode 2.x's object form. A variant ("#name") is
// dropped: CODEYE sets the reasoning effort itself.
func (cfg nativeConfig) defaultModel() string {
	if len(cfg.Model) == 0 {
		return ""
	}
	var text string
	if json.Unmarshal(cfg.Model, &text) == nil {
		name, _, _ := strings.Cut(text, "#")
		return name
	}
	var ref struct {
		ProviderID string `json:"providerID"`
		Model      string `json:"model"`
	}
	if json.Unmarshal(cfg.Model, &ref) == nil && ref.ProviderID != "" && ref.Model != "" {
		return ref.ProviderID + "/" + ref.Model
	}
	return ""
}

// providerIDs are the IDs of every provider entry of either form, sorted.
func (cfg nativeConfig) providerIDs() []string {
	var ids []string
	for id := range cfg.Provider {
		ids = append(ids, id)
	}
	for id := range cfg.Providers {
		if _, both := cfg.Provider[id]; !both {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids
}

// entry reads provider id and its model. A `providers` entry (OpenCode 2.x)
// is read in preference to a `provider` entry of the same ID.
func (cfg nativeConfig) entry(id, model string) nativeEntry {
	return cfg.provider(id).model(model)
}

// providerEntry is one provider entry parsed once, from which any number of
// its models are read without parsing the provider again.
type providerEntry struct {
	// base holds the provider-level settings; ok is false when the provider
	// cannot be carried, whatever the model.
	base nativeEntry
	// models are the provider's model entries, unparsed.
	models map[string]json.RawMessage
	v2     bool
}

// provider parses provider id once: a `providers` entry (2.x) in preference to
// a `provider` entry of the same ID.
func (cfg nativeConfig) provider(id string) (p providerEntry) {
	if raw, ok := cfg.Providers[id]; ok {
		p.v2 = true
		p.base, p.models = provider2(raw)
		return p
	}
	e := &p.base
	e.providerOK = decodeSelected(cfg.Provider[id], &e.provider)
	optionsOK := decodeNativeOptions(e.provider.Options, &e.options)
	e.ok = e.providerOK && optionsOK
	p.models = e.provider.Models
	return p
}

// model is the provider's entry for one model key.
func (p providerEntry) model(key string) (e nativeEntry) {
	e = p.base
	if !p.v2 {
		modelOK := decodeSelected(p.models[key], &e.selected)
		e.ok = p.base.ok && modelOK
		return e
	}
	if !p.base.ok {
		return e
	}
	selected, compat, ok := decode2Model(p.models[key])
	if !ok {
		e.ok = false
		return e
	}
	e.selected = selected
	if len(compat) > 0 || p.base.compat != nil {
		merged := map[string]any{}
		for k, v := range p.base.compat {
			merged[k] = v
		}
		for k, v := range compat {
			merged[k] = v
		}
		e.compat = merged
	}
	return e
}

// provider2 reads the provider-level settings of a 2.x entry and keeps its
// models for model; base.ok says the provider can be carried.
func provider2(raw json.RawMessage) (e nativeEntry, models map[string]json.RawMessage) {
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return e, nil
	}
	e.providerOK = true
	for key, value := range fields {
		switch key {
		case "env", "models":
			// env names variables that may hold the key; the key itself is
			// read from the credential file, the file's settings or, for a
			// keyless server, not at all.
		case "name":
			if json.Unmarshal(value, &e.provider.Name) != nil {
				return e, nil
			}
		case "package":
			if json.Unmarshal(value, &e.provider.Package) != nil {
				return e, nil
			}
		case "headers":
			if json.Unmarshal(value, &e.options.Headers) != nil {
				return e, nil
			}
		case "settings":
			if !decode2Settings(value, &e.options) {
				return e, nil
			}
		case "compatibility":
			var ok bool
			if e.compat, ok = decode2Compatibility(value, true); !ok {
				return e, nil
			}
		case "body":
			if !emptyJSONObject(value) {
				return e, nil
			}
		default:
			// canonical and any key a later release adds: the entry means
			// more than the connection the profile carries.
			return e, nil
		}
	}
	if raw, ok := fields["models"]; ok && json.Unmarshal(raw, &models) != nil {
		e.providerOK = true
		return e, nil
	}
	e.ok = true
	return e, models
}

func emptyJSONObject(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	if string(trimmed) == "null" {
		return true
	}
	var fields map[string]json.RawMessage
	return json.Unmarshal(trimmed, &fields) == nil && len(fields) == 0
}

// decode2Settings reads a 2.x provider's settings: the connection (baseURL,
// apiKey) and the three timeouts. Other keys (compaction, cache, transport,
// encoding, tls and free settings) change how the request is made and are
// not carried.
func decode2Settings(raw json.RawMessage, options *nativeOptions) bool {
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return false
	}
	for key, value := range fields {
		var target any
		switch key {
		case "baseURL":
			target = &options.BaseURL
		case "apiKey":
			target = &options.APIKey
		case "timeout":
			options.Timeout = value
			continue
		case "headerTimeout":
			options.HeaderTimeout = value
			continue
		case "chunkTimeout":
			target = &options.ChunkTimeout
		default:
			return false
		}
		if json.Unmarshal(value, target) != nil {
			return false
		}
	}
	return true
}

// decode2Compatibility reads a compatibility object: only the keys of
// executor.NativeCompatibilityKeys, each with a value of its kind. The three
// settings only a model can have are refused on a provider.
func decode2Compatibility(raw json.RawMessage, provider bool) (map[string]any, bool) {
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return nil, false
	}
	out := map[string]any{}
	for key, value := range fields {
		kind, known := executor.NativeCompatibilityKeys[key]
		if !known || provider && (key == "supportsThinkingBlockBinding" || key == "supportsEffortUpdates" || key == "supportsSystemUpdates") {
			return nil, false
		}
		switch {
		case kind[0] == "bool":
			var b bool
			if json.Unmarshal(value, &b) != nil {
				return nil, false
			}
			out[key] = b
		default:
			var text string
			if json.Unmarshal(value, &text) != nil || text == "" || len(text) > 64 ||
				kind[0] == "string" && strings.ContainsFunc(text, func(r rune) bool {
					return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-' || r == '.')
				}) ||
				kind[0] != "string" && !slices.Contains(kind, text) {
				return nil, false
			}
			out[key] = text
		}
	}
	return out, true
}

// decode2Model reads a 2.x model entry into the 1.x model shape. An absent
// entry is an empty selection, as for a 1.x model the file does not list.
// Cost, release data, family, variants and capabilities are not read: none of
// them changes the request the profile sends (capabilities.tools is turned
// off by the profile whatever the file says). Settings and body would add to
// the request, so they are not carried.
func decode2Model(raw json.RawMessage) (selected nativeModel, compat map[string]any, ok bool) {
	if len(raw) == 0 {
		return selected, nil, true
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return selected, nil, false
	}
	for key, value := range fields {
		switch key {
		case "modelID":
			if json.Unmarshal(value, &selected.ID) != nil {
				return selected, nil, false
			}
		case "name":
			if json.Unmarshal(value, &selected.Name) != nil {
				return selected, nil, false
			}
		case "type":
			var kind string
			if json.Unmarshal(value, &kind) != nil || kind != "chat" {
				return selected, nil, false
			}
		case "family", "releaseDate", "cost", "variants", "capabilities":
		case "disabled":
			var off bool
			if json.Unmarshal(value, &off) != nil || off {
				return selected, nil, false
			}
		case "package":
			if json.Unmarshal(value, &selected.Provider.Package) != nil {
				return selected, nil, false
			}
		case "headers":
			if json.Unmarshal(value, &selected.Headers) != nil {
				return selected, nil, false
			}
		case "limit":
			if json.Unmarshal(value, &selected.Limit) != nil {
				return selected, nil, false
			}
		case "compatibility":
			if compat, ok = decode2Compatibility(value, false); !ok {
				return selected, nil, false
			}
		case "settings", "body":
			if !emptyJSONObject(value) {
				return selected, nil, false
			}
		default:
			return selected, nil, false
		}
	}
	return selected, compat, true
}

// pinValues2 are the strings of a 2.x entry that may hold file references:
// settings.apiKey, the provider's headers and the selected model's headers.
// Each is read on its own from the raw JSON and unknown keys are ignored, so
// the result is the same on every run. ok is false when the entry or one of
// those fields is not readable at all.
func pinValues2(raw json.RawMessage, model string) (values []string, ok bool) {
	var entry struct {
		Settings json.RawMessage            `json:"settings"`
		Headers  json.RawMessage            `json:"headers"`
		Models   map[string]json.RawMessage `json:"models"`
	}
	if json.Unmarshal(raw, &entry) != nil {
		return nil, false
	}
	var settings struct {
		APIKey string `json:"apiKey"`
	}
	if len(entry.Settings) > 0 && json.Unmarshal(entry.Settings, &settings) != nil {
		return nil, false
	}
	values = append(values, settings.APIKey)
	groups := []json.RawMessage{entry.Headers}
	if m, found := entry.Models[model]; found {
		var selected struct {
			Headers json.RawMessage `json:"headers"`
		}
		if json.Unmarshal(m, &selected) != nil {
			return nil, false
		}
		groups = append(groups, selected.Headers)
	}
	for _, group := range groups {
		if len(group) == 0 {
			continue
		}
		var headers map[string]string
		if json.Unmarshal(group, &headers) != nil {
			return nil, false
		}
		for _, value := range headers {
			values = append(values, value)
		}
	}
	return values, true
}
