package httpapi

import (
	"context"
	"errors"

	"github.com/jihoon22-lee/CODEYE/internal/instance"
)

// Settings of the installation live in files of the service machine
// (runtime paths, the OpenCode connection), so their audit row cannot be
// written in the transaction of the change. The manager calls the record
// function at the moment the change is in place, or right before a model is
// asked, and undoes or drops the operation when the record fails: a refused
// request leaves no row, and no change stays without one.

// stillAdministrator checks the role again before a manager starts working
// on what the request names (it runs the named programs); the session was
// read before the body arrived. It writes the refusal.
func (s *Server) stillAdministrator(q *request) bool {
	ctx, cancel := q.ctx()
	defer cancel()
	if err := s.store.RequireAdmin(ctx, q.principal()); err != nil {
		s.storeError(q, err)
		return false
	}
	return true
}

// localSettingsRecord writes the audit row of one operation, checking the
// role in the same transaction. A browser that goes away does not stop it: a
// change in place is recorded either way.
func (s *Server) localSettingsRecord(q *request, target, operation string) func() error {
	return func() error {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(q.r.Context()), storeTimeout)
		defer cancel()
		return s.store.RecordLocalSettingsOperation(ctx, q.principal(), target, operation)
	}
}

// answeredUnrecorded answers an operation that ended because its audit row
// could not be written, and reports whether err was that.
func (s *Server) answeredUnrecorded(q *request, target string, err error) bool {
	var unrecorded *instance.UnrecordedError
	if !errors.As(err, &unrecorded) {
		return false
	}
	if unrecorded.Undo != nil {
		s.log.Error("a settings change saved without its audit row could not be undone", "target", target, "error", unrecorded.Undo.Error())
	}
	s.storeError(q, unrecorded.Err)
	return true
}
