package server

import (
	"context"
	"errors"
	"time"
)

// sweepEvery is how often writ serve fails the runs left applying with no
// process to do their work, and ends the state access of runs that no
// process runs.
const sweepEvery = time.Minute

// pend marks a run whose start is in progress, so a sweep leaves it.
func (s *Server) pend(run string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pending[run] = struct{}{}
}

func (s *Server) unpend(run string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.pending, run)
}

// handled reports whether this process has work for a run: its start is
// in progress, or it applies.
func (s *Server) handled(run string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, starting := s.pending[run]
	_, applying := s.runDone[run]
	return starting || applying
}

// sweepRuns fails the runs left applying with no process to do their
// work, every sweepEvery: a run that an earlier process's transaction
// committed after this one started, and a run of this process whose start
// or end it could not record. Then it ends the state tokens, and
// releases the locks, of runs that no process runs, which no expiry
// would release.
func (s *Server) sweepRuns(ctx context.Context) {
	t := time.NewTicker(sweepEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		s.sweepOnce(ctx)
	}
}

func (s *Server) sweepOnce(ctx context.Context) {
	runs, err := s.store.FailApplying(ctx, s.now(), s.boot, s.handled)
	switch {
	case err != nil && !errors.Is(ctx.Err(), context.Canceled):
		s.log.Error("fail the runs left applying", "err", err)
	case len(runs) > 0:
		s.log.Warn("runs left applying with no process to do their work are failed; the next plan reads what they left in doubt", "runs", runs)
	}
	unlocked, err := s.store.EndOrphanState(ctx, s.now())
	switch {
	case err != nil && !errors.Is(ctx.Err(), context.Canceled):
		s.log.Error("end the state access of runs that no process runs", "err", err)
	case len(unlocked) > 0:
		s.log.Warn("state locks of runs that no process runs are released", "stacks", unlocked)
	}
}
