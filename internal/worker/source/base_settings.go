package source

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

// Base settings of a pull-request run (docs/DECISIONS.md A114, 6). A pull
// request may change its own repository settings file, so the run applies
// the file of the pinned base commit, never the head's. The acquisition
// reads that one file from the base commit it already fetched for the
// change context (ls-tree for its mode and size, cat-file for its bytes)
// and keeps what it found beside the manifest, like the change context: a
// pinned retry reads the same record.

// SettingsFileName is the repository settings file at the repository root
// (reposettings.FileName).
const SettingsFileName = ".codeye.yml"

// BaseSettingsFile is the record of a pull request snapshot's base settings.
const BaseSettingsFile = "base-settings.json"

// BaseSettingsVersion is the record version.
const BaseSettingsVersion = "0.1"

// Base settings states.
const (
	BaseSettingsFound       = "found"
	BaseSettingsAbsent      = "absent"
	BaseSettingsNotRegular  = "not_regular_file"
	BaseSettingsTooLarge    = "too_large"
	BaseSettingsUnavailable = "unavailable"
)

// Why base settings are unavailable (BaseSettings.Reason).
const (
	BaseSettingsBaseUnavailable = "base_unavailable"
	BaseSettingsUnreadable      = "base_unreadable"
	BaseSettingsNotRecorded     = "base_not_recorded"
)

// MaxBaseSettingsBytes bounds the bytes read (reposettings.MaxFileBytes).
const MaxBaseSettingsBytes = 64 << 10

// BaseSettings is what the acquisition found at the base commit.
type BaseSettings struct {
	SchemaVersion string `json:"schema_version"`
	BaseSHA       string `json:"base_sha"`
	State         string `json:"state"`
	Reason        string `json:"reason,omitempty"`
	// Size is the blob size of a found, too large or regular file.
	Size int64 `json:"size,omitempty"`
	// SHA256 and Content are the bytes of a found file.
	SHA256  string `json:"sha256,omitempty"`
	Content []byte `json:"content,omitempty"`
}

func unavailableBaseSettings(base, reason string) *BaseSettings {
	return &BaseSettings{SchemaVersion: BaseSettingsVersion, BaseSHA: base, State: BaseSettingsUnavailable, Reason: reason}
}

// Validate checks a record against its own fields.
func (b BaseSettings) Validate() error {
	bad := errors.New("base settings record is invalid")
	if b.SchemaVersion != BaseSettingsVersion || !objectID.MatchString(b.BaseSHA) || b.Size < 0 {
		return bad
	}
	switch b.State {
	case BaseSettingsFound:
		sum := sha256.Sum256(b.Content)
		if b.Reason != "" || len(b.Content) > MaxBaseSettingsBytes || int64(len(b.Content)) != b.Size || b.SHA256 != hex.EncodeToString(sum[:]) {
			return bad
		}
	case BaseSettingsAbsent, BaseSettingsNotRegular:
		if b.Reason != "" || b.Size != 0 || b.SHA256 != "" || b.Content != nil {
			return bad
		}
	case BaseSettingsTooLarge:
		if b.Reason != "" || b.Size <= MaxBaseSettingsBytes || b.SHA256 != "" || b.Content != nil {
			return bad
		}
	case BaseSettingsUnavailable:
		if (b.Reason != BaseSettingsBaseUnavailable && b.Reason != BaseSettingsUnreadable && b.Reason != BaseSettingsNotRecorded) || b.Size != 0 || b.SHA256 != "" || b.Content != nil {
			return bad
		}
	default:
		return bad
	}
	return nil
}

func writeBaseSettings(root string, b *BaseSettings) error {
	raw, err := json.Marshal(b)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(root, BaseSettingsFile), raw, 0o600)
}

// LoadBaseSettings reads the base settings record of a pull request's
// snapshot root (a pinned retry): an unavailable record (not recorded)
// when there is none, it cannot be read or it is not for base.
func LoadBaseSettings(root, base string) *BaseSettings {
	f, err := os.Open(filepath.Join(root, BaseSettingsFile))
	if err != nil {
		return unavailableBaseSettings(base, BaseSettingsNotRecorded)
	}
	defer f.Close()
	limit := int64(4*MaxBaseSettingsBytes + 4096)
	raw, err := io.ReadAll(io.LimitReader(f, limit+1))
	var b BaseSettings
	if err != nil || int64(len(raw)) > limit || domain.DecodeStrict(raw, &b) != nil || b.Validate() != nil || b.BaseSHA != base {
		return unavailableBaseSettings(base, BaseSettingsNotRecorded)
	}
	return &b
}

// baseSettingsTimeout bounds the base settings steps.
const baseSettingsTimeout = 30 * time.Second

// baseSettingsBytes bounds what the steps may add to the repository (the
// root tree and one blob fetched from the promisor remote).
const baseSettingsBytes = 16 << 20

// readBaseSettings reads the settings file of base in the bare repository
// of a pull-request acquisition after its change step. change says whether
// the host served the base commit. A step stopped by its budget, or any
// git failure, leaves the record unavailable (base_unreadable); only a
// stop whose cleanup is unconfirmed is ErrRecoveryRequired.
func readBaseSettings(ctx context.Context, runner gitRunner, uncertain func(), base string, change *ChangeContext, remaining time.Duration) (*BaseSettings, error) {
	if change != nil && change.Unavailable == ChangeBaseUnavailable {
		return unavailableBaseSettings(base, BaseSettingsBaseUnavailable), nil
	}
	timeout := min(baseSettingsTimeout, remaining/2)
	if timeout < time.Second || ctx.Err() != nil {
		return unavailableBaseSettings(base, BaseSettingsUnreadable), nil
	}
	step, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	start := dirSize(runner.repo)
	over := func() bool { return dirSize(runner.repo)-start > baseSettingsBytes }
	run := func(max int64, args ...string) ([]byte, error) {
		out, err := runner.runChange(ctx, step, over, nil, max, args...)
		if errors.Is(err, ErrRecoveryRequired) {
			uncertain()
		}
		return out, err
	}
	unreadable := func(err error) (*BaseSettings, error) {
		if errors.Is(err, ErrRecoveryRequired) {
			return nil, err
		}
		return unavailableBaseSettings(base, BaseSettingsUnreadable), nil
	}
	b := &BaseSettings{SchemaVersion: BaseSettingsVersion, BaseSHA: base}
	listing, err := run(8192, "ls-tree", "-z", "--full-tree", base, "--", SettingsFileName)
	if err != nil {
		return unreadable(err)
	}
	if len(listing) == 0 {
		b.State = BaseSettingsAbsent
		return b, nil
	}
	record, _, _ := bytes.Cut(listing, []byte{0})
	header, path, ok := strings.Cut(string(record), "\t")
	fields := strings.Fields(header)
	if !ok || path != SettingsFileName || len(fields) != 3 || !objectID.MatchString(fields[2]) {
		return unreadable(ErrUnavailable)
	}
	if fields[1] != "blob" || (fields[0] != "100644" && fields[0] != "100755") {
		// A link, a submodule or a directory of that name.
		b.State = BaseSettingsNotRegular
		return b, nil
	}
	oid := fields[2]
	sizeOut, err := run(64, "cat-file", "-s", oid)
	if err != nil {
		return unreadable(err)
	}
	size, err := strconv.ParseInt(strings.TrimSpace(string(sizeOut)), 10, 64)
	if err != nil || size < 0 {
		return unreadable(ErrUnavailable)
	}
	if size > MaxBaseSettingsBytes {
		b.State, b.Size = BaseSettingsTooLarge, size
		return b, nil
	}
	content, err := run(MaxBaseSettingsBytes, "cat-file", "blob", oid)
	if err != nil {
		return unreadable(err)
	}
	if int64(len(content)) != size {
		return unreadable(ErrUnavailable)
	}
	sum := sha256.Sum256(content)
	b.State, b.Size, b.SHA256, b.Content = BaseSettingsFound, size, hex.EncodeToString(sum[:]), content
	return b, nil
}
