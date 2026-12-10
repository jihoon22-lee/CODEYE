package instance

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// The record of the automatic recovery of a service run as a systemd user
// unit (`codeye service watch`, docs/OPERATIONS.md#사용자-서비스). It lives in
// the state directory, not in the database, because the database may be the
// thing that went down. Every writer holds the service lock.

// Recovery outcomes.
const (
	// RecoveryInProgress: the watch asked systemd and has not yet looked
	// again (it is written before the request).
	RecoveryInProgress = "in_progress"
	// RecoveryRecovered: after the request every service process ran.
	RecoveryRecovered = "recovered"
	// RecoveryFailed: after the request a service process still did not run,
	// or systemd refused the request.
	RecoveryFailed = "failed"
	// RecoveryInterrupted: the watch that made the request ended before it
	// looked again, and the next watch found the service still not running.
	RecoveryInterrupted = "interrupted"
)

// What a recovery found not running.
const (
	FoundUnitFailed = "unit_failed"
	FoundPostgres   = "postgres"
)

// Recovery actions: the systemctl --user verb the watch used on the unit.
const (
	RecoveryStartUnit  = "start_unit"
	RecoveryReloadUnit = "reload_unit"
)

// MaxRecoveries bounds the list of the record file.
const MaxRecoveries = 20

const recoverySchema = "0.1"

// ServiceRecovery is one automatic recovery.
type ServiceRecovery struct {
	// NoticedAt is when the watch found something not running.
	NoticedAt time.Time `json:"noticed_at"`
	// Found lists what was not running: unit_failed (the whole unit had
	// ended failed), postgres, controller, agent.
	Found []string `json:"found"`
	// UnitResult is systemd's Result of a failed unit (oom-kill, exit-code,
	// timeout...); empty when the unit was active.
	UnitResult string `json:"unit_result,omitempty"`
	// Action is start_unit or reload_unit.
	Action  string `json:"action"`
	Outcome string `json:"outcome"`
	// FinishedAt is when the outcome was decided; RunningAgainAt is set only
	// for recovered.
	FinishedAt     *time.Time `json:"finished_at,omitempty"`
	RunningAgainAt *time.Time `json:"running_again_at,omitempty"`
	// Detail says why a recovery failed (never a secret: systemctl's exit
	// and the roles still not running).
	Detail string `json:"detail,omitempty"`
}

// OperatorStop is the mark `codeye stop` leaves: the operator stopped the
// service on purpose, so the watch does not start it again. codeye start and
// codeye up remove it.
type OperatorStop struct {
	At time.Time `json:"at"`
	// By is codeye_stop (run by hand) or unit_stop (the unit's ExecStop
	// during systemctl stop).
	By string `json:"by"`
}

// RecoveryGiveUp says the watch stopped trying.
type RecoveryGiveUp struct {
	At time.Time `json:"at"`
	// Reason is repeated_failures (the newest three attempts within an hour
	// failed) or too_frequent (six attempts within an hour).
	Reason   string `json:"reason"`
	Attempts int    `json:"attempts"`
}

// Give-up reasons.
const (
	GiveUpRepeatedFailures = "repeated_failures"
	GiveUpTooFrequent      = "too_frequent"
)

// WatchRequest names the watch process that asked systemd to start or
// reload the unit, while it waits for the request. codeye start run by the
// unit tells from it that the watch, not the operator, asked (A135).
type WatchRequest struct {
	PID       int       `json:"pid"`
	StartTime uint64    `json:"start_time"`
	At        time.Time `json:"at"`
	Action    string    `json:"action"`
}

// Waiting reports whether the watch that made the request still runs (it
// waits inside systemctl while the unit's codeye start runs).
func (w *WatchRequest) Waiting() bool {
	if w == nil || w.PID <= 1 {
		return false
	}
	r := Record{PID: w.PID, StartTime: w.StartTime}
	return r.State() == ProcRunning
}

// ServiceRecoveryLog is the record file.
type ServiceRecoveryLog struct {
	SchemaVersion string `json:"schema_version"`
	// Recoveries are the latest automatic recoveries, newest first.
	Recoveries   []ServiceRecovery `json:"recoveries"`
	OperatorStop *OperatorStop     `json:"operator_stop,omitempty"`
	GaveUp       *RecoveryGiveUp   `json:"gave_up,omitempty"`
	// CountFrom: attempts noticed before it do not count toward giving up
	// (set when the watch saw the service running again after giving up).
	CountFrom *time.Time `json:"count_from,omitempty"`
	// Request is set while a watch waits for its systemctl request.
	Request *WatchRequest `json:"request,omitempty"`
}

// ServiceRecoveryFile is the record file of the installation.
func (l Layout) ServiceRecoveryFile() string {
	return filepath.Join(l.RunDir(), "service-recovery.json")
}

// ReadServiceRecovery returns the record (an empty one when there is none).
// An unreadable or unknown record is an error, never an empty record: it may
// hold the operator's stop. codeye start, up and stop rewrite it (they know
// the operator's intent); the watch does nothing until then.
func (l Layout) ReadServiceRecovery() (ServiceRecoveryLog, error) {
	empty := ServiceRecoveryLog{SchemaVersion: recoverySchema, Recoveries: []ServiceRecovery{}}
	b, err := os.ReadFile(l.ServiceRecoveryFile())
	if errors.Is(err, fs.ErrNotExist) {
		return empty, nil
	}
	if err != nil {
		return empty, errors.New("cannot read " + filepath.Base(l.ServiceRecoveryFile()))
	}
	var r ServiceRecoveryLog
	if json.Unmarshal(b, &r) != nil || r.SchemaVersion != recoverySchema {
		return empty, fmt.Errorf("%s is corrupt", filepath.Base(l.ServiceRecoveryFile()))
	}
	if r.Recoveries == nil {
		r.Recoveries = []ServiceRecovery{}
	}
	return r, nil
}

// WriteServiceRecovery stores r (0600, atomic rename), keeping the newest
// MaxRecoveries entries.
func (l Layout) WriteServiceRecovery(r ServiceRecoveryLog) error {
	r.SchemaVersion = recoverySchema
	if r.Recoveries == nil {
		r.Recoveries = []ServiceRecovery{}
	}
	if len(r.Recoveries) > MaxRecoveries {
		r.Recoveries = r.Recoveries[:MaxRecoveries]
	}
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(l.RunDir(), 0o700); err != nil {
		return err
	}
	return writePrivate(l.ServiceRecoveryFile(), b)
}

// Operator stop marks.
const (
	StoppedByCommand = "codeye_stop"
	StoppedByUnit    = "unit_stop"
)

// MarkOperatorStop records that the operator stopped the service. The caller
// holds the service lock.
func (l Layout) MarkOperatorStop(by string, now time.Time) error {
	r, err := l.ReadServiceRecovery()
	if err != nil {
		// A corrupt record must not keep the operator's stop from counting.
		r = ServiceRecoveryLog{Recoveries: []ServiceRecovery{}}
	}
	r.OperatorStop = &OperatorStop{At: now.UTC(), By: by}
	return l.WriteServiceRecovery(r)
}

// ClearOperatorStop removes the operator's stop mark (codeye start and up);
// nothing is written when there is none. The caller holds the service lock.
func (l Layout) ClearOperatorStop() error {
	r, err := l.ReadServiceRecovery()
	if err != nil || r.OperatorStop == nil {
		if err != nil {
			// Replace a corrupt record so the watch is not left unable to
			// tell an operator's stop.
			return l.WriteServiceRecovery(ServiceRecoveryLog{Recoveries: []ServiceRecovery{}})
		}
		return nil
	}
	r.OperatorStop = nil
	return l.WriteServiceRecovery(r)
}
