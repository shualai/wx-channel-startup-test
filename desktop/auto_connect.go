package main

import (
	"log"
	"sync"
)

type autoConnectStatus struct {
	AutoConnectEnabled   bool `json:"autoConnectEnabled"`
	AutoConnectPending   bool `json:"autoConnectPending"`
	AutoConnectAttempted bool `json:"autoConnectAttempted"`
}

// A GUI session gets one automatic attempt, after its authenticated renderer
// connects. Refreshing the window or recovering its socket never retries UAC.
// The callback only schedules backend startup; it must not wait for the child.
type autoConnectOnce struct {
	mu        sync.Mutex
	enabled   bool
	attempted bool
	cancelled bool
	start     func() error
}

func newAutoConnectOnce(enabled bool, start func() error) *autoConnectOnce {
	return &autoConnectOnce{enabled: enabled, start: start}
}

func (a *autoConnectOnce) status() autoConnectStatus {
	if a == nil {
		return autoConnectStatus{}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return autoConnectStatus{
		AutoConnectEnabled:   a.enabled,
		AutoConnectPending:   a.enabled && !a.attempted && !a.cancelled,
		AutoConnectAttempted: a.attempted,
	}
}

func (a *autoConnectOnce) windowConnected() {
	if a == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.enabled || a.attempted || a.cancelled {
		return
	}
	a.attempted = true
	log.Printf("Desktop window ready; automatically starting local download service")
	if err := a.start(); err != nil {
		log.Printf("Desktop automatic service startup failed: %v; waiting for manual retry", err)
	}
}

// Serialize cancellation with the short start callback. A manual stop cannot
// return and then be undone by an automatic attempt waiting to acquire a lock.
func (a *autoConnectOnce) cancel() {
	if a == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.cancelled = true
}

// Configure before serving requests. newDesktop deliberately defaults to manual
// mode so package tests and UI previews cannot start a backend accidentally.
func (d *desktop) configureAutoConnect(noBrowser, manualConnect bool) {
	d.autoConnect = newAutoConnectOnce(!noBrowser && !manualConnect, d.connect)
}
