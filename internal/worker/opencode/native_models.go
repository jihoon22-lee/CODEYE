package opencode

import (
	"encoding/json"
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

// maxRegisteredModels bounds the list of one file.
const maxRegisteredModels = 500

// ListNativeModels lists the models the configuration file at path
// registers, in either provider form, sorted by provider and model. A model
// the managed profile cannot carry (an invalid name, an unsupported setting,
// a disabled model, the relay's provider) is left out: choosing it would end
// in a configuration error. The error is the one readNativeConfig gives.
func ListNativeModels(path string) ([]RegisteredModel, error) {
	cfg, err := readNativeConfig(path)
	if err != nil {
		return nil, err
	}
	def := cfg.defaultModel()
	models := []RegisteredModel{}
	for _, id := range cfg.providerIDs() {
		if id == executor.GatewayProvider || !executor.ValidOpenCodeModel(id+"/m") {
			continue
		}
		var keys []string
		providerName := id
		if raw, ok := cfg.Providers[id]; ok {
			var entry struct {
				Name   string                     `json:"name"`
				Models map[string]json.RawMessage `json:"models"`
			}
			if decodeSelected(raw, &entry) {
				providerName = firstNativeSetting(entry.Name, id)
				for key := range entry.Models {
					keys = append(keys, key)
				}
			}
		} else {
			var provider nativeProvider
			if decodeSelected(cfg.Provider[id], &provider) {
				providerName = firstNativeSetting(provider.Name, id)
				for key := range provider.Models {
					keys = append(keys, key)
				}
			}
		}
		slices.Sort(keys)
		for _, key := range keys {
			full := id + "/" + key
			if e := cfg.entry(id, key); !e.ok || !executor.ValidOpenCodeModel(full) {
				continue
			}
			if len(models) == maxRegisteredModels {
				return models, nil
			}
			models = append(models, RegisteredModel{ID: full, Name: displayName(cfg.entry(id, key).selected.Name, key),
				Provider: displayName(providerName, id), Default: full == def})
		}
	}
	return models, nil
}

// displayName is a name from the file made safe to show: control characters
// dropped, at most 128 characters; fallback when nothing is left.
func displayName(name, fallback string) string {
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == utf8.RuneError {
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
