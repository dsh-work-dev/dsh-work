// Package macpermissions drives the macOS permission guide for computer
// control. Basic mode authorizes the DSH helper application, which owns its
// own native guide; Advanced mode authorizes DSH Work itself and uses the
// native panel in this package. Every other platform reports no guide.
package macpermissions

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"time"
)

// Kind is one macOS privacy permission computer control needs.
type Kind string

const (
	Accessibility   Kind = "accessibility"
	ScreenRecording Kind = "screenRecording"
)

// EngineOfficial selects the DSH helper application as the permission owner.
const EngineOfficial = "official"

// Unavailable codes name why no guide can run; the workspace maps each to its
// own localized copy.
const (
	UnavailablePlatform    = "unsupported-platform"
	UnavailableHelper      = "helper-unavailable"
	UnavailableApplication = "application-unavailable"
	UnavailableSettings    = "settings-unavailable"
	UnavailableGuide       = "guide-failed"
)

// Application is the bundle macOS attributes the permissions to.
type Application struct {
	Name     string `json:"name"`
	Path     string `json:"path"`
	BundleID string `json:"bundleId"`
}

// Status is the permission state of the selected computer-control engine.
type Status struct {
	Supported       bool        `json:"supported"`
	Engine          string      `json:"engine"`
	Application     Application `json:"application"`
	Accessibility   bool        `json:"accessibility"`
	ScreenRecording bool        `json:"screenRecording"`
	Unavailable     string      `json:"unavailable,omitempty"`
}

// Copy is the localized guide text the native panel renders. Instruction
// keeps the {application} placeholder the panel substitutes.
type Copy struct {
	Instruction        string `json:"instruction"`
	BackLabel          string `json:"backLabel"`
	FinderLabel        string `json:"finderLabel"`
	UnavailableMessage string `json:"unavailableMessage"`
	SettingsMessage    string `json:"settingsMessage"`
	PollIntervalMS     int    `json:"pollIntervalMs"`
}

// guide is one engine's native permission surface. The official guide closes
// with its helper connection, so a guide outlives a single request.
type guide interface {
	status(context.Context) (Status, error)
	request(context.Context, Kind, Copy) (Status, error)
	close()
}

// platform owns the process-local probes and the DSH Work guide panel.
type platform interface {
	supported() bool
	probes() (accessibility, screenRecording bool)
	application() Application
	guide(appPath string, kind Kind, copy Copy, checkSelf bool) error
	dismiss()
}

type unavailableError struct{ code string }

func (e unavailableError) Error() string { return e.code }

func unavailableCode(err error) string {
	if err == nil {
		return ""
	}
	var unavailable unavailableError
	if errors.As(err, &unavailable) {
		return unavailable.code
	}
	return UnavailableGuide
}

// guideIdle releases a guide whose workspace dialog stopped polling.
const guideIdle = 90 * time.Second

// retryAfter keeps a failing helper from being relaunched on every poll.
const retryAfter = 5 * time.Second

// Service resolves the selected engine's guide on demand and keeps it alive
// while the workspace dialog polls.
type Service struct {
	engine      func() string
	runtimePath func(context.Context) (string, error)
	local       platform

	mu          sync.Mutex
	current     guide
	currentName string
	localOpen   bool
	idle        *time.Timer
	failedCode  string
	failedAt    time.Time
}

// New builds the guide service for the selected engine and resolved runtime.
func New(engine func() string, runtimePath func(context.Context) (string, error)) *Service {
	return &Service{engine: engine, runtimePath: runtimePath, local: newPlatform()}
}

// Status reports the selected engine's permission state without opening a guide.
func (s *Service) Status(ctx context.Context) (Status, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.statusLocked(ctx)
}

// Request opens the guide for one permission and returns the refreshed state.
func (s *Service) Request(ctx context.Context, kind Kind, copy Copy) (Status, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.resetIdle()
	if s.engineName() == EngineOfficial {
		s.closeLocked()
		if !s.local.supported() {
			return s.unsupported(EngineOfficial, UnavailablePlatform), nil
		}
		if s.runtimePath == nil {
			return s.unsupported(EngineOfficial, UnavailableHelper), nil
		}
		runtimePath, err := s.runtimePath(ctx)
		if err != nil {
			return s.unsupported(EngineOfficial, UnavailableHelper), nil
		}
		helperPath, err := helperExecutable(runtimePath)
		if err != nil {
			return s.unsupported(EngineOfficial, unavailableCode(err)), nil
		}
		appPath := helperBundlePath(helperPath)
		if appPath == "" {
			return s.unsupported(EngineOfficial, UnavailableApplication), nil
		}
		// Host the floating drag panel in DSH Work without launching
		// DSH Computer Use.app, so toggling Screen Recording in System
		// Settings does not see a running helper and avoids macOS's
		// "Quit & Reopen" prompt.
		status := Status{
			Supported:   true,
			Engine:      EngineOfficial,
			Application: Application{Name: filepath.Base(appPath), Path: appPath},
		}
		if err := s.local.guide(appPath, kind, copy, false); err != nil {
			status.Supported = false
			status.Unavailable = unavailableCode(err)
			return status, nil
		}
		s.localOpen = true
		return status, nil
	}
	if s.current != nil {
		s.closeLocked()
	}
	if err := s.local.guide(s.local.application().Path, kind, copy, true); err != nil {
		status := s.localStatus(s.engineName())
		status.Supported = false
		status.Unavailable = unavailableCode(err)
		return status, nil
	}
	s.localOpen = true
	return s.localStatus(s.engineName()), nil
}

// Dismiss closes the open guide; the workspace calls it when its dialog closes.
func (s *Service) Dismiss() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closeLocked()
}

func (s *Service) statusLocked(ctx context.Context) (Status, error) {
	if s.engineName() == EngineOfficial {
		status, _, err := s.probeOfficialLocked(ctx)
		if err != nil {
			return s.unsupported(EngineOfficial, unavailableCode(err)), nil
		}
		s.resetIdle()
		return status, nil
	}
	if s.current != nil {
		s.closeLocked()
	}
	if !s.local.supported() {
		return s.unsupported(s.engineName(), UnavailablePlatform), nil
	}
	s.resetIdle()
	return s.localStatus(s.engineName()), nil
}

func (s *Service) engineName() string {
	if s.engine == nil {
		return ""
	}
	return s.engine()
}

func (s *Service) unsupported(engine, code string) Status {
	return Status{Supported: false, Engine: engine, Unavailable: code}
}

func (s *Service) localStatus(engine string) Status {
	accessibility, screenRecording := s.local.probes()
	return Status{
		Supported: true, Engine: engine, Application: s.local.application(),
		Accessibility: accessibility, ScreenRecording: screenRecording,
	}
}

func (s *Service) probeOfficialLocked(ctx context.Context) (Status, string, error) {
	if s.failedCode != "" && time.Since(s.failedAt) < retryAfter {
		return Status{}, "", unavailableError{s.failedCode}
	}
	if s.runtimePath == nil {
		return Status{}, "", unavailableError{UnavailableHelper}
	}
	runtimePath, err := s.runtimePath(ctx)
	if err != nil {
		return Status{}, "", unavailableError{UnavailableHelper}
	}
	helper, err := helperExecutable(runtimePath)
	if err != nil {
		return Status{}, "", err
	}
	status, err := probeOfficialStatus(ctx, helper)
	if err != nil {
		s.recordFailure(unavailableCode(err))
		return Status{}, "", err
	}
	s.failedCode, s.failedAt = "", time.Time{}
	return status, helper, nil
}

func (s *Service) recordFailure(code string) {
	s.failedCode, s.failedAt = code, time.Now()
}

func (s *Service) closeLocked() {
	if s.idle != nil {
		s.idle.Stop()
		s.idle = nil
	}
	if s.current != nil {
		s.current.close()
		s.current = nil
		s.currentName = ""
	}
	if s.localOpen {
		s.local.dismiss()
		s.localOpen = false
	}
}

func (s *Service) resetIdle() {
	if s.idle != nil {
		s.idle.Stop()
	}
	s.idle = time.AfterFunc(guideIdle, s.Dismiss)
}
