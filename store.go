package main

import (
	"sync"
	"time"
)

type TTSRequestStore struct {
	Request  TTSRequestInput
	Expires  time.Time
	duration *streamDuration
}

type streamDuration struct {
	ready   chan struct{}
	seconds float64
}

type TTSRequestsStore struct {
	mu      sync.RWMutex
	entries map[string]TTSRequestStore
}

func (s *TTSRequestsStore) set(id string, v TTSRequestStore) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.entries[id] = v
}

func (s *TTSRequestsStore) get(id string) (TTSRequestStore, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	v, ok := s.entries[id]
	return v, ok
}

func (s *TTSRequestsStore) startStream(id string) (TTSRequestStore, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.entries[id]
	if !ok || entry.Expires.Before(time.Now()) {
		delete(s.entries, id)
		return TTSRequestStore{}, false
	}
	entry.duration = &streamDuration{ready: make(chan struct{})}
	s.entries[id] = entry
	return entry, true
}

func (s *TTSRequestsStore) expireOld() {
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	for key, value := range s.entries {
		if value.Expires.Before(now) {
			delete(s.entries, key)
		}
	}
}

func initTTSRequestsStore() *TTSRequestsStore {
	s := &TTSRequestsStore{entries: make(map[string]TTSRequestStore)}
	go func() {
		for {
			s.expireOld()
			time.Sleep(15 * time.Minute)
		}
	}()
	return s
}
