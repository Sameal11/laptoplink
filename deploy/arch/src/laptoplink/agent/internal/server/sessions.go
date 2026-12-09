package server

import (
	"context"
	"errors"
	"sync"
)

var errKicked = errors.New("device revoked")

// Sessions tracks open streams per device so a revoke can cut them immediately.
type Sessions struct {
	mu   sync.Mutex
	next int
	m    map[string]map[int]context.CancelCauseFunc
}

func NewSessions() *Sessions { return &Sessions{m: map[string]map[int]context.CancelCauseFunc{}} }

func (s *Sessions) Add(id string, cancel context.CancelCauseFunc) (remove func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.m[id] == nil {
		s.m[id] = map[int]context.CancelCauseFunc{}
	}
	s.next++
	n := s.next
	s.m[id][n] = cancel
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.m[id], n)
		if len(s.m[id]) == 0 {
			delete(s.m, id)
		}
	}
}

// Kick cancels every open stream of a device and returns how many it cut.
func (s *Sessions) Kick(id string) int {
	s.mu.Lock()
	cs := s.m[id]
	delete(s.m, id)
	s.mu.Unlock()
	for _, c := range cs {
		c(errKicked)
	}
	return len(cs)
}

func (s *Sessions) Connected(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.m[id]) > 0
}
