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
	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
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
	// SettingsError names the role setting and the rule it breaks when
	// Reason is model_settings_invalid.
	SettingsError string `json:"settings_error,omitempty"`
	// Effort and Roles are the reasoning effort and per-role settings of
	// the configuration file (agent.model.effort, agent.model.roles); this
	// API shows them and does not change them.
	Effort string                          `json:"effort,omitempty"`
	Roles  map[string]opencode.RoleSetting `json:"roles,omitempty"`
	// Explore and ExploreBudget are agent.model.explore and
	// agent.model.explore_budget (docs/REVIEW.md#모델-직접-읽기), shown and
	// not changed by this API.
	Explore       bool            `json:"explore,omitempty"`
	ExploreBudget *explore.Budget `json:"explore_budget,omitempty"`
	// ReviewOptions are the names of the review's comparison options the
	// configuration file turns on (agent.model.investigation_split and the
	// others, docs/REVIEW.md#조사-분리와-보충-후보), sorted; shown and not
	// changed by this API.
	ReviewOptions []string `json:"review_options,omitempty"`
	// ReviewPath is agent.model.review_path (docs/REVIEW.md#검토-경로):
	// direct or auto; absent for the excerpt path, the default. Shown and
	// not changed by this API.
	ReviewPath string `json:"review_path,omitempty"`
	// RecheckStaticOff is agent.model.recheck_static_off
	// (docs/REVIEW.md#정적-분석-결과-다시-확인): present when the direct path's
	// recheck of static analysis results is turned off. Shown and not
	// changed by this API.
	RecheckStaticOff bool `json:"recheck_static_off,omitempty"`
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
	Save(OpenCodeFields) (OpenCodeSettings, error)
	Probe(context.Context) (OpenCodeSettings, error)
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
		if s.inst == nil || s.inst.OpenCode == nil {
			s.allowOpenCodeChange(q, "save")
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
	if !s.allowOpenCodeChange(q, "save") {
		return
	}
	settings, err := s.inst.OpenCode.Save(fields)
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
	if !s.allowOpenCodeChange(q, "probe") {
		return
	}
	// A local model may take longer than the general HTTP write deadline.
	// The adapter enforces its configured timeout and observes disconnection.
	_ = http.NewResponseController(q.w).SetWriteDeadline(time.Now().Add(opencode.MaxTimeout + time.Minute))
	settings, err := s.inst.OpenCode.Probe(q.r.Context())
	s.writeOpenCode(q, settings, err)
}

func (s *Server) adminDetectOpenCode(q *request) {
	if !onlyQuery(q) {
		return
	}
	if s.inst == nil || s.inst.OpenCode == nil {
		writeError(q.w, q.r, http.StatusConflict, "CONFLICT", "OpenCode settings are managed on the service machine", false)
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

func (s *Server) allowOpenCodeChange(q *request, operation string) bool {
	if s.inst == nil || s.inst.OpenCode == nil {
		writeError(q.w, q.r, http.StatusConflict, "CONFLICT", "OpenCode settings are managed on the service machine", false)
		return false
	}
	ctx, cancel := q.ctx()
	defer cancel()
	if err := s.store.RecordLocalSettingsOperation(ctx, q.principal(), "opencode", operation); err != nil {
		s.storeError(q, err)
		return false
	}
	return true
}

func (s *Server) writeOpenCode(q *request, settings OpenCodeSettings, err error) {
	switch {
	case err == nil:
		writeJSON(q.w, http.StatusOK, settings)
	case errors.Is(err, ErrOpenCodeValidation):
		details := map[string]any{}
		switch settings.Reason {
		case "opencode_unavailable", "opencode_data_dir_unavailable", "model_credential_unavailable", "model_endpoint_not_configured", "model_not_configured", "model_configuration_unusable", "opencode_config_invalid", "model_settings_invalid", opencode.ReasonModelNameInvalid:
			details["reason"] = settings.Reason
		}
		writeErrorDetails(q.w, q.r, http.StatusUnprocessableEntity, "VALIDATION_FAILED", "check the service paths and model name", false, details)
	case errors.Is(err, ErrOpenCodeBusy):
		writeError(q.w, q.r, http.StatusConflict, "CONFLICT", "another OpenCode operation is in progress", true)
	default:
		writeError(q.w, q.r, http.StatusServiceUnavailable, "UNAVAILABLE", "cannot access the installation configuration", true)
	}
}
