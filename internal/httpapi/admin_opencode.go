package httpapi

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
)

// OpenCodeFields are paths on the service machine and an optional model override.
type OpenCodeFields struct {
	Executable     string `json:"executable"`
	ConfigFile     string `json:"config_file"`
	CredentialFile string `json:"credential_file"`
	Model          string `json:"model"`
	// OpenCodeLogin is how the calls reach the provider's credential:
	// managed (the key CODEYE passes), store (OpenCode's data directory) or
	// home (the service account's whole OpenCode home); OpenCodeDataDir is
	// the data directory of store, "" for the service account's own
	// (docs/REVIEW.md#opencode-로그인-방식).
	OpenCodeLogin   string `json:"opencode_login"`
	OpenCodeDataDir string `json:"opencode_data_dir"`
}

type OpenCodeSettings struct {
	OpenCodeFields
	Editable       bool    `json:"editable"`
	Configured     bool    `json:"configured"`
	EffectiveModel *string `json:"effective_model"`
	Probe          *string `json:"probe"`
	Reason         string  `json:"reason,omitempty"`
	// ProviderStatus and ProviderError are what the model provider answered
	// the last connection check when it failed because of the provider: the
	// HTTP status and OpenCode's error type (A136); absent otherwise.
	ProviderStatus int    `json:"provider_status,omitempty"`
	ProviderError  string `json:"provider_error,omitempty"`
	// Effort is agent.model.effort, the reasoning effort of every
	// conversation; this API shows it and does not change it.
	Effort string `json:"effort,omitempty"`
	// Models are the models the selected OpenCode configuration file
	// registers (the default OpenCode configuration of the service account
	// when no file is selected), by name only: ID, display names and whether
	// the file's own default (docs/API.md). ModelsSource says where they came
	// from: "config_file" (the saved file), "default_config" (the service
	// account's own OpenCode configuration, ModelsFile its path), or "none". ModelsError is "unreadable" when that file cannot be read as a
	// JSON or JSONC OpenCode configuration. Only the managed controller
	// fills them.
	Models       []opencode.RegisteredModel `json:"models"`
	ModelsSource string                     `json:"models_source"`
	ModelsFile   string                     `json:"models_file,omitempty"`
	ModelsError  string                     `json:"models_error,omitempty"`
	// ModelsTruncated: the file registers more models than Models lists (the
	// listing stops at a bound on the models listed and on the entries
	// examined).
	ModelsTruncated bool `json:"models_truncated"`
}

// The sources of OpenCodeSettings.Models.
const (
	ModelsSourceConfigFile    = "config_file"
	ModelsSourceDefaultConfig = "default_config"
	ModelsSourceNone          = "none"
)

// OpenCodeConnection is present only on a controller managing its local installation.
type OpenCodeConnection interface {
	Get() (OpenCodeSettings, error)
	// Status is Get without the listing of registered models.
	Status() (OpenCodeSettings, error)
	// Save calls record like RuntimePathManager.Save.
	Save(fields OpenCodeFields, record func() error) (OpenCodeSettings, error)
	// Probe asks the saved model one synthetic question. It calls record
	// right before the question; when that fails nothing is asked and the
	// error is an *instance.UnrecordedError.
	Probe(ctx context.Context, record func() error) (OpenCodeSettings, error)
	// Detect looks for what the service account has on this machine; it
	// changes nothing. ErrOpenCodeBusy when another detection is running.
	Detect(context.Context) (OpenCodeDetection, error)
}

// OpenCodeDetection is what the service found on its own machine for the
// OpenCode connection (GET /admin/opencode/detected). Nothing in it is applied.
// It holds paths of the service machine and goes to administrators only.
type OpenCodeDetection struct {
	// Executables are the OpenCode executables of the service account's
	// installer location and PATH, at most eight.
	Executables []DetectedExecutable `json:"executables"`
	ConfigFile  DetectedConfigFile   `json:"config_file"`
	Login       DetectedLogin        `json:"login"`
}

// DetectedExecutable is one executable found. Path is the form the
// executable field takes ("~/..." below the service account's home, else
// absolute). Version is "" when --version did not answer; Support is
// tested, untested or unknown.
type DetectedExecutable struct {
	Path    string `json:"path"`
	Version string `json:"version"`
	Support string `json:"support"`
}

// DetectedConfigFile is the service account's default OpenCode configuration
// file. Name is its base name; Path is the form the config_file field takes
// and is "" when the file lies outside the service account's home (it is then
// named by Name alone). Models are names only, as in OpenCodeSettings.
type DetectedConfigFile struct {
	Exists          bool                       `json:"exists"`
	Name            string                     `json:"name,omitempty"`
	Path            string                     `json:"path,omitempty"`
	Models          []opencode.RegisteredModel `json:"models"`
	ModelsTruncated bool                       `json:"models_truncated"`
	ModelsError     string                     `json:"models_error,omitempty"`
}

// DetectedLogin says whether the service account's OpenCode data directory
// (where a stored login lives) exists. Only its existence is looked at.
type DetectedLogin struct {
	StoreFound bool `json:"store_found"`
}

var ErrOpenCodeValidation = errors.New("invalid OpenCode connection")
var ErrOpenCodeBusy = errors.New("OpenCode connection is busy")

func (s *Server) adminGetOpenCode(q *request) {
	if !onlyQuery(q) {
		return
	}
	if s.inst != nil && s.inst.OpenCode != nil {
		settings, err := s.inst.OpenCode.Get()
		s.writeOpenCode(q, settings, err)
		return
	}
	view := OpenCodeSettings{OpenCodeFields: OpenCodeFields{OpenCodeLogin: executor.LoginManaged}, Models: []opencode.RegisteredModel{}, ModelsSource: ModelsSourceNone}
	if st := s.inst.readSetup(); st != nil && st.Model != nil {
		view.Configured, view.EffectiveModel, view.Probe = true, &st.Model.ID, &st.Model.Probe
	}
	writeJSON(q.w, http.StatusOK, view)
}

func (s *Server) adminPutOpenCode(q *request) {
	if !onlyQuery(q) {
		return
	}
	body, ok := q.readBody()
	if !ok {
		return
	}
	var in struct {
		Executable     *string `json:"executable"`
		ConfigFile     *string `json:"config_file"`
		CredentialFile *string `json:"credential_file"`
		Model          *string `json:"model"`
		// Absent: the saved value stays.
		OpenCodeLogin   *string `json:"opencode_login"`
		OpenCodeDataDir *string `json:"opencode_data_dir"`
	}
	if domain.DecodeStrict(body, &in) != nil || in.Executable == nil || in.ConfigFile == nil || in.CredentialFile == nil || in.Model == nil {
		writeError(q.w, q.r, http.StatusBadRequest, "INVALID_REQUEST", "provide executable, config_file, credential_file and model as strings", false)
		return
	}
	fields := OpenCodeFields{Executable: *in.Executable, ConfigFile: *in.ConfigFile, CredentialFile: *in.CredentialFile, Model: *in.Model}
	if in.OpenCodeLogin == nil || in.OpenCodeDataDir == nil {
		if !s.managesOpenCode(q) {
			return
		}
		saved, err := s.inst.OpenCode.Status()
		if err != nil {
			s.writeOpenCode(q, OpenCodeSettings{}, err)
			return
		}
		fields.OpenCodeLogin, fields.OpenCodeDataDir = saved.OpenCodeLogin, saved.OpenCodeDataDir
	}
	if in.OpenCodeLogin != nil {
		fields.OpenCodeLogin = *in.OpenCodeLogin
	}
	if in.OpenCodeDataDir != nil {
		fields.OpenCodeDataDir = *in.OpenCodeDataDir
	} else if in.OpenCodeLogin != nil && *in.OpenCodeLogin != executor.LoginStore {
		// A directory belongs to the store login: choosing another mode
		// without naming one drops it.
		fields.OpenCodeDataDir = ""
	}
	if fields.OpenCodeLogin == "" {
		fields.OpenCodeLogin = executor.LoginManaged
	}
	if !executor.ValidLogin(fields.OpenCodeLogin) || (fields.OpenCodeDataDir != "" && fields.OpenCodeLogin != executor.LoginStore) {
		s.writeOpenCode(q, OpenCodeSettings{}, ErrOpenCodeValidation)
		return
	}
	for _, value := range []string{fields.Executable, fields.ConfigFile, fields.CredentialFile, fields.OpenCodeDataDir} {
		if len(value) > 4096 || strings.ContainsAny(value, "\x00\r\n") || (value != "" && !strings.HasPrefix(value, "/") && !strings.HasPrefix(value, "~/")) {
			s.writeOpenCode(q, OpenCodeSettings{}, ErrOpenCodeValidation)
			return
		}
	}
	if !s.managesOpenCode(q) || !s.stillAdministrator(q) {
		return
	}
	settings, err := s.inst.OpenCode.Save(fields, s.localSettingsRecord(q, "opencode", "save"))
	s.writeOpenCode(q, settings, err)
}

func (s *Server) adminProbeOpenCode(q *request) {
	if !onlyQuery(q) {
		return
	}
	body, ok := q.readBody()
	if !ok {
		return
	}
	if len(bytes.TrimSpace(body)) != 0 {
		writeError(q.w, q.r, http.StatusBadRequest, "INVALID_REQUEST", "the probe uses the saved connection and takes no input", false)
		return
	}
	if !s.managesOpenCode(q) {
		return
	}
	// A local model may take longer than the general HTTP write deadline.
	// The adapter enforces its configured timeout and observes disconnection.
	_ = http.NewResponseController(q.w).SetWriteDeadline(time.Now().Add(opencode.MaxTimeout + time.Minute))
	settings, err := s.inst.OpenCode.Probe(q.r.Context(), s.localSettingsRecord(q, "opencode", "probe"))
	s.writeOpenCode(q, settings, err)
}

func (s *Server) adminDetectOpenCode(q *request) {
	if !onlyQuery(q) {
		return
	}
	if !s.managesOpenCode(q) {
		return
	}
	detection, err := s.inst.OpenCode.Detect(q.r.Context())
	switch {
	case err == nil:
		writeJSON(q.w, http.StatusOK, detection)
	case errors.Is(err, ErrOpenCodeBusy):
		writeError(q.w, q.r, http.StatusConflict, "CONFLICT", "another OpenCode detection is in progress", true)
	default:
		writeError(q.w, q.r, http.StatusServiceUnavailable, "UNAVAILABLE", "cannot look for OpenCode on the service machine", true)
	}
}

// managesOpenCode reports whether this controller manages its OpenCode
// connection; it writes the refusal when it does not.
func (s *Server) managesOpenCode(q *request) bool {
	if s.inst == nil || s.inst.OpenCode == nil {
		writeError(q.w, q.r, http.StatusConflict, "CONFLICT", "OpenCode settings are managed on the service machine", false)
		return false
	}
	return true
}

func (s *Server) writeOpenCode(q *request, settings OpenCodeSettings, err error) {
	if s.answeredUnrecorded(q, "opencode", err) {
		return
	}
	switch {
	case err == nil:
		writeJSON(q.w, http.StatusOK, settings)
	case errors.Is(err, ErrOpenCodeValidation):
		details := map[string]any{}
		switch settings.Reason {
		case "opencode_unavailable", "opencode_data_dir_unavailable", "model_credential_unavailable", "model_endpoint_not_configured", "model_not_configured", "model_configuration_unusable", "opencode_config_invalid", opencode.ReasonModelNameInvalid:
			details["reason"] = settings.Reason
		}
		writeErrorDetails(q.w, q.r, http.StatusUnprocessableEntity, "VALIDATION_FAILED", "check the service paths and model name", false, details)
	case errors.Is(err, ErrOpenCodeBusy):
		writeError(q.w, q.r, http.StatusConflict, "CONFLICT", "another OpenCode operation is in progress", true)
	default:
		writeError(q.w, q.r, http.StatusServiceUnavailable, "UNAVAILABLE", "cannot access the installation configuration", true)
	}
}
