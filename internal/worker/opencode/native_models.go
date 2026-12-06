package opencode

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// RegisteredModel is a model an OpenCode configuration file registers, by
// name only: never a key, address, header or any other content of the file.
type RegisteredModel struct {
	// ID is PROVIDER/MODEL, the value of agent.model.name.
	ID string `json:"id"`
	// Name is the model's display name (its ID when the file gives none).
	Name string `json:"name"`
	// Provider is the provider's display name (its ID when the file gives none).
	Provider string `json:"provider"`
	// Default: the file's own default model.
	Default bool `json:"default"`
}

// maxRegisteredModels bounds the list of one file; maxExaminedModels bounds
// the entries looked at to fill it, unsupported ones included, so a file
// full of models the profile cannot carry costs a fixed amount of work.
const (
	maxRegisteredModels = 500
	maxExaminedModels   = 5000
)

// ListNativeModels lists the models the configuration file at path
// registers, in either provider form, sorted by provider and model. A model
// the managed profile cannot carry (an invalid name, an unsupported setting,
// a disabled model, the relay's provider) is left out: choosing it would end
// in a configuration error. Each provider is parsed once. truncated says the
// list was cut at one of the two bounds, so more models may be registered
// than listed. The error is the one readNativeConfig gives.
func ListNativeModels(path string) (models []RegisteredModel, truncated bool, err error) {
	cfg, err := readNativeConfig(path)
	if err != nil {
		return nil, false, err
	}
	def := cfg.defaultModel()
	models = []RegisteredModel{}
	examined := 0
	for _, id := range cfg.providerIDs() {
		if id == executor.GatewayProvider || !executor.ValidOpenCodeModel(id+"/m") {
			continue
		}
		p := cfg.provider(id)
		providerName := firstNativeSetting(p.base.provider.Name, id)
		keys := make([]string, 0, len(p.models))
		for key := range p.models {
			keys = append(keys, key)
		}
		slices.Sort(keys)
		for _, key := range keys {
			if examined == maxExaminedModels {
				return models, true, nil
			}
			examined++
			full := id + "/" + key
			e := p.model(key)
			if !e.ok || !executor.ValidOpenCodeModel(full) {
				continue
			}
			if len(models) == maxRegisteredModels {
				return models, true, nil
			}
			models = append(models, RegisteredModel{ID: full, Name: displayName(e.selected.Name, key),
				Provider: displayName(providerName, id), Default: full == def})
		}
	}
	return models, false, nil
}

// displayName is a name from the file made safe to show: control characters,
// Unicode format characters (direction overrides, zero-width marks) and line
// and paragraph separators dropped, at most 128 characters; fallback when
// nothing is left.
func displayName(name, fallback string) string {
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Zl, r) || unicode.Is(unicode.Zp, r) || r == utf8.RuneError {
			return -1
		}
		return r
	}, name)
	if r := []rune(name); len(r) > 128 {
		name = string(r[:128])
	}
	if strings.TrimSpace(name) == "" {
		return fallback
	}
	return name
}

// NativeDefaultModel is the default model (PROVIDER/MODEL, any variant
// dropped) of the OpenCode configuration file at path, "" when it names none.
// It reads the file as ListNativeModels does.
func NativeDefaultModel(path string) (string, error) {
	cfg, err := readNativeConfig(path)
	if err != nil {
		return "", err
	}
	return cfg.defaultModel(), nil
}
