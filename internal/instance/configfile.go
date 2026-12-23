package instance

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
)

// The configuration file is the operator's document: `codeye up` creates it
// when it is missing and changes only the fields it owns (a new source root,
// database.postgres_bin_dir), keeping the other fields and their order. It
// never writes defaults into the file.

// EnsureFile writes a configuration holding only schema_version when path
// does not exist (directory 0700, file 0600). It reports whether it wrote one.
func EnsureFile(path string) (bool, error) {
	if _, err := os.Lstat(path); err == nil {
		return false, nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return false, errors.New("cannot read the configuration file")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return false, errors.New("cannot create the configuration directory")
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return false, errors.New("cannot create the configuration file")
	}
	_, werr := f.WriteString("{\n  \"schema_version\": \"" + SchemaVersion + "\"\n}\n")
	if cerr := f.Close(); werr != nil || cerr != nil {
		return false, errors.New("cannot write the configuration file")
	}
	return true, nil
}

// document is a JSON object with its key order.
type document struct {
	keys   []string
	values map[string]json.RawMessage
}

func parseDocument(raw []byte) (*document, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	tok, err := dec.Token()
	if d, ok := tok.(json.Delim); err != nil || !ok || d != '{' {
		if err != nil {
			return nil, fmt.Errorf("config is not valid: %s", jsonProblem(err, raw))
		}
		return nil, errors.New("config is not a JSON object")
	}
	doc := &document{values: map[string]json.RawMessage{}}
	for dec.More() {
		tok, err := dec.Token()
		key, ok := tok.(string)
		if err != nil {
			return nil, fmt.Errorf("config is not valid: %s", jsonProblem(err, raw))
		}
		if !ok {
			return nil, errors.New("config is not a JSON object")
		}
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, fmt.Errorf("config is not valid: %s", jsonProblem(err, raw))
		}
		if _, dup := doc.values[key]; !dup {
			doc.keys = append(doc.keys, key)
		}
		doc.values[key] = v
	}
	return doc, nil
}

func (d *document) set(key string, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if _, ok := d.values[key]; !ok {
		d.keys = append(d.keys, key)
	}
	d.values[key] = raw
	return nil
}

func (d *document) unset(key string) {
	if _, ok := d.values[key]; !ok {
		return
	}
	delete(d.values, key)
	for i, k := range d.keys {
		if k == key {
			d.keys = append(d.keys[:i], d.keys[i+1:]...)
			break
		}
	}
}

func (d *document) bytes() ([]byte, error) {
	var b bytes.Buffer
	b.WriteString("{\n")
	for i, k := range d.keys {
		name, _ := json.Marshal(k)
		var v bytes.Buffer
		if err := json.Indent(&v, d.values[k], "  ", "  "); err != nil {
			return nil, err
		}
		b.WriteString("  ")
		b.Write(name)
		b.WriteString(": ")
		b.Write(v.Bytes())
		if i < len(d.keys)-1 {
			b.WriteString(",")
		}
		b.WriteString("\n")
	}
	b.WriteString("}\n")
	return b.Bytes(), nil
}

// ConfigEdit is one change `codeye up` makes to the configuration file.
type ConfigEdit struct {
	OpenCode     *OpenCodeEdit
	RuntimePaths map[string]string
	// AddRoot appends a source root.
	AddRoot *SourceRoot
	// PostgresBinDir sets database.postgres_bin_dir.
	PostgresBinDir string
	// Offline sets "offline": true (codeye up --offline).
	Offline bool
	// Serve replaces how the service listens (codeye up --listen ...):
	// listen, tls_cert, tls_key, public_origins and plain_http; empty values
	// remove their key.
	Serve *ServeEdit
	// PublicOrigins replaces public_origins alone (codeye up --public-origin
	// without --listen, --tls-cert, --tls-key or --plain-http): nil leaves
	// the key, an empty list is not used.
	PublicOrigins []string
	// Saved, if set, runs once the changed file is in place and before
	// another edit can start; it does not run when the values stayed the
	// same. When it fails, the previous file is put back and the edit ends
	// with an *UnrecordedError.
	Saved func() error
}

// UnrecordedError: a change to the service machine was not recorded (Err says
// why) and therefore did not stay.
type UnrecordedError struct {
	Err error
	// Undo is why the previous file could not be put back, so that the
	// change stayed after all; nil otherwise.
	Undo error
}

func (e *UnrecordedError) Error() string { return "the change could not be recorded: " + e.Err.Error() }
func (e *UnrecordedError) Unwrap() error { return e.Err }

// sameValues reports whether two JSON documents hold the same values,
// whatever their spacing and key order.
func sameValues(a, b []byte) bool {
	var values [2]any
	for i, raw := range [][]byte{a, b} {
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()
		if dec.Decode(&values[i]) != nil {
			return false
		}
	}
	return reflect.DeepEqual(values[0], values[1])
}

// OpenCodeEdit contains only the connection fields a service administrator edits.
type OpenCodeEdit struct {
	Executable, ConfigFile, CredentialFile, Model string
	// Login and DataDir are agent.model.opencode_login and
	// agent.model.opencode_data_dir: nil leaves the saved value, "" (and
	// "managed" for Login) removes it.
	Login, DataDir *string
}

func (e OpenCodeEdit) apply(doc *document) error {
	agent := map[string]json.RawMessage{}
	if raw := doc.values["agent"]; len(raw) > 0 && string(raw) != "null" {
		if err := json.Unmarshal(raw, &agent); err != nil {
			return errors.New("config is not valid: agent must be an object")
		}
	}
	model := map[string]json.RawMessage{}
	if raw := agent["model"]; len(raw) > 0 && string(raw) != "null" {
		if err := json.Unmarshal(raw, &model); err != nil {
			return errors.New("config is not valid: agent.model must be an object")
		}
	}
	for name, value := range map[string]string{
		"opencode": e.Executable, "config_file": e.ConfigFile, "credential_file": e.CredentialFile, "name": e.Model,
	} {
		if value == "" {
			delete(model, name)
		} else {
			model[name], _ = json.Marshal(value)
		}
	}
	if e.ConfigFile != "" || e.CredentialFile != "" {
		delete(model, "relay_file")
	}
	for name, value := range map[string]*string{"opencode_login": e.Login, "opencode_data_dir": e.DataDir} {
		if value == nil {
			continue
		}
		if *value == "" || (name == "opencode_login" && *value == "managed") {
			delete(model, name)
		} else {
			model[name], _ = json.Marshal(*value)
		}
	}
	if e.Login != nil && *e.Login != "store" {
		// The data directory belongs to the store mode alone.
		delete(model, "opencode_data_dir")
	}
	if len(model) == 0 {
		delete(agent, "model")
	} else {
		agent["model"], _ = json.Marshal(model)
	}
	if len(agent) == 0 {
		doc.unset("agent")
		return nil
	}
	return doc.set("agent", agent)
}

// ServeEdit is the listening part of the configuration.
type ServeEdit struct {
	Listen, TLSCert, TLSKey string
	PublicOrigins           []string
	PlainHTTP               bool
}

// EditFile applies e to the file at path, validates the result like Load and
// replaces the file atomically (0600). The returned configuration is the
// validated new one.
func EditFile(path string, knownTools []string, e ConfigEdit) (*Config, error) {
	cfg, err := EditFileChecked(path, knownTools, e, nil)
	if err != nil {
		// The file is named for the operator at the command line; the web
		// path (EditFileChecked) keeps server paths out of its answers.
		return nil, fmt.Errorf("%s: %w", PathForMessage(path), err)
	}
	return cfg, nil
}

// EditFileChecked also validates the candidate against the running installation
// before a successful atomic write. A rejected connection keeps the old one.
func EditFileChecked(path string, knownTools []string, e ConfigEdit, check func(*Config) error) (*Config, error) {
	return EditFileForStateDir(path, knownTools, e, "", check)
}

// EditFileForStateDir also supplies the running installation's default when
// state_dir is absent and the controller has a different environment.
func EditFileForStateDir(path string, knownTools []string, e ConfigEdit, defaultStateDir string, check func(*Config) error) (*Config, error) {
	absolutePath, err := filepath.Abs(path)
	if err != nil {
		return nil, errors.New("config path cannot be resolved")
	}
	// Atomic replacement changes the inode. Lock a stable sibling of the
	// resolved target so the CLI and web process serialize read/modify/write.
	path, err = filepath.EvalSymlinks(absolutePath)
	if err != nil {
		return nil, errors.New("cannot resolve the configuration file")
	}
	unlock, err := lockConfigFile(path)
	if err != nil {
		return nil, err
	}
	defer unlock()
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, errors.New("cannot read the configuration file")
	}
	doc, err := parseDocument(raw)
	if err != nil {
		return nil, err
	}
	if len(e.RuntimePaths) > 0 {
		if err := editRuntimePaths(doc, e.RuntimePaths); err != nil {
			return nil, err
		}
	}
	if e.OpenCode != nil {
		if err := e.OpenCode.apply(doc); err != nil {
			return nil, err
		}
	}
	if e.PostgresBinDir != "" {
		db := map[string]json.RawMessage{}
		if v, ok := doc.values["database"]; ok {
			if err := json.Unmarshal(v, &db); err != nil {
				return nil, errors.New("config is not valid: database must be an object")
			}
		}
		dir, _ := json.Marshal(e.PostgresBinDir)
		db["postgres_bin_dir"] = dir
		if err := doc.set("database", db); err != nil {
			return nil, err
		}
	}
	if e.Offline {
		if err := doc.set("offline", true); err != nil {
			return nil, err
		}
	}
	if s := e.Serve; s != nil {
		for key, v := range map[string]string{"listen": s.Listen, "tls_cert": s.TLSCert, "tls_key": s.TLSKey} {
			if v == "" {
				doc.unset(key)
			} else if err := doc.set(key, v); err != nil {
				return nil, err
			}
		}
		if len(s.PublicOrigins) == 0 {
			doc.unset("public_origins")
		} else if err := doc.set("public_origins", s.PublicOrigins); err != nil {
			return nil, err
		}
		if s.PlainHTTP {
			if err := doc.set("plain_http", true); err != nil {
				return nil, err
			}
		} else {
			doc.unset("plain_http")
		}
	}
	if len(e.PublicOrigins) != 0 {
		if err := doc.set("public_origins", e.PublicOrigins); err != nil {
			return nil, err
		}
	}
	if e.AddRoot != nil {
		var roots []json.RawMessage
		if v, ok := doc.values["source_roots"]; ok && string(v) != "null" {
			if err := json.Unmarshal(v, &roots); err != nil {
				return nil, errors.New("config is not valid: source_roots must be an array")
			}
		}
		r, err := json.Marshal(struct {
			Label string `json:"label"`
			Path  string `json:"path"`
		}{e.AddRoot.Label, e.AddRoot.Path})
		if err != nil {
			return nil, err
		}
		if err := doc.set("source_roots", append(roots, r)); err != nil {
			return nil, err
		}
	}
	out, err := doc.bytes()
	if err != nil {
		return nil, err
	}
	cfg, err := parseConfig(out, knownTools, defaultStateDir)
	if err != nil {
		return nil, err
	}
	if check != nil {
		if err := check(cfg); err != nil {
			return nil, err
		}
	}
	if err := writePrivate(path, out); err != nil {
		return nil, errors.New("cannot write the configuration file")
	}
	if e.Saved != nil && !sameValues(raw, out) {
		if err := e.Saved(); err != nil {
			return nil, &UnrecordedError{Err: err, Undo: writePrivate(path, raw)}
		}
	}
	cfg.filePath = absolutePath
	return cfg, nil
}
