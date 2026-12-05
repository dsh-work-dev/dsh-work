package lifecycle

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/local/dsh-work/internal/workspacecontext"
)

func TestMachineLegalLifecycle(t *testing.T) {
	machine := NewMachine()
	generation, status, err := machine.BeginStart()
	if err != nil {
		t.Fatalf("BeginStart() error = %v", err)
	}
	if status.State != StateStarting || status.Phase != PhaseConfiguration || generation == "" {
		t.Fatalf("unexpected starting status: %+v", status)
	}
	for _, phase := range []Phase{PhaseRuntime, PhaseWorker, PhaseReadiness} {
		if _, err := machine.SetPhase(generation, phase); err != nil {
			t.Fatalf("SetPhase(%q) error = %v", phase, err)
		}
	}
	status, err = machine.MarkReady(generation, "http://127.0.0.1:4321/")
	if err != nil {
		t.Fatalf("MarkReady() error = %v", err)
	}
	if status.State != StateReady || status.WorkspaceURL == "" || status.CanCancel != true {
		t.Fatalf("unexpected ready status: %+v", status)
	}
	status, err = machine.BeginStop(generation)
	if err != nil {
		t.Fatalf("BeginStop() error = %v", err)
	}
	if status.State != StateStopping || status.Phase != PhaseStopping {
		t.Fatalf("unexpected stopping status: %+v", status)
	}
	status, err = machine.CompleteStop(generation, nil)
	if err != nil {
		t.Fatalf("CompleteStop() error = %v", err)
	}
	if status.State != StateStopped || status.WorkspaceURL != "" || status.Error != nil {
		t.Fatalf("unexpected stopped status: %+v", status)
	}
}

func TestMachineRejectsIllegalAndStaleTransitions(t *testing.T) {
	machine := NewMachine()
	generation, _, err := machine.BeginStart()
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := machine.BeginStart(); err == nil {
		t.Fatal("expected duplicate start to fail")
	}
	if _, err := machine.MarkReady("stale-generation", "http://127.0.0.1:4321/"); err == nil {
		t.Fatal("expected stale generation to fail")
	}
	if _, err := machine.CompleteStop(generation, nil); err == nil {
		t.Fatal("expected stop without BeginStop to fail")
	}
	if _, err := machine.MarkReady(generation, ""); err == nil {
		t.Fatal("expected empty workspace URL to fail")
	}
	if _, err := machine.MarkReady(generation, "http://127.0.0.1:4321/"); err != nil {
		t.Fatal(err)
	}
	if _, err := machine.MarkReady(generation, "http://127.0.0.1:4321/"); err == nil {
		t.Fatal("expected duplicate readiness to fail")
	}
}

func TestMachineRejectsOutOfOrderPhases(t *testing.T) {
	machine := NewMachine()
	generation, _, err := machine.BeginStart()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := machine.SetPhase(generation, PhaseReadiness); err == nil {
		t.Fatal("expected a phase jump to be rejected")
	}
	if _, err := machine.SetPhase(generation, PhaseRuntime); err != nil {
		t.Fatalf("configuration to runtime should be legal: %v", err)
	}
	if _, err := machine.SetPhase(generation, PhaseConfiguration); err == nil {
		t.Fatal("expected a phase regression to be rejected")
	}
}

func TestMachineProjectsWorkspaceContextSeparatelyFromLaunchState(t *testing.T) {
	machine := NewMachine()
	generation, _, err := machine.BeginStart()
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	workspacePath := filepath.Join(root, "project")
	if err := os.Mkdir(workspacePath, 0o700); err != nil {
		t.Fatal(err)
	}
	// NewSelected stores the real path: macOS temp lives behind /var -> /private/var
	// and Windows runners report 8.3 short names.
	if real, err := filepath.EvalSymlinks(workspacePath); err == nil {
		workspacePath = real
	}
	workspace, err := workspacecontext.NewSelected(generation, "workspace-1", workspacePath, "Project")
	if err != nil {
		t.Fatal(err)
	}
	status, err := machine.SetWorkspaceContext(generation, workspace)
	if err != nil {
		t.Fatalf("SetWorkspaceContext() error = %v", err)
	}
	if status.Workspace == nil || status.Workspace.ID != "workspace-1" || status.Workspace.Path != workspacePath {
		t.Fatalf("workspace context = %+v", status.Workspace)
	}
	if status.WorkspaceURL != "" {
		t.Fatalf("workspace URL unexpectedly set before readiness: %q", status.WorkspaceURL)
	}
}

func TestMachineFailureCanBeRetriedAndCarriesCorrelation(t *testing.T) {
	machine := NewMachine()
	generation, status, err := machine.BeginStart()
	if err != nil {
		t.Fatal(err)
	}
	failure := Failure{Code: ErrorDSHRuntimeNotFound, Summary: "runtime missing", Retryable: true}
	status, err = machine.Fail(generation, failure)
	if err != nil {
		t.Fatalf("Fail() error = %v", err)
	}
	if status.State != StateFailed || status.Error == nil || status.Error.CorrelationID != generation || !status.CanRetry {
		t.Fatalf("unexpected failed status: %+v", status)
	}
	newGeneration, status, err := machine.BeginStart()
	if err != nil {
		t.Fatalf("retry BeginStart() error = %v", err)
	}
	if newGeneration == generation || status.Error != nil || status.State != StateStarting {
		t.Fatalf("unexpected retry status: %+v", status)
	}
}

func TestCapabilitiesJSONWireContract(t *testing.T) {
	caps := Capabilities{
		RuntimeInstall:  CapabilityStatus{Available: true},
		EmbeddedBrowser: CapabilityStatus{Available: false, Reason: "CEF_INSTALL_MISSING", Remediation: "Install the built-in browser component."},
		ExternalBrowser: CapabilityStatus{Available: true},
		ComputerControl: CapabilityStatus{Available: false, Reason: "PLATFORM_UNSUPPORTED"},
		Notifications:   CapabilityStatus{Available: true},
		Pet:             CapabilityStatus{Available: true},
	}
	raw, err := json.Marshal(caps)
	if err != nil {
		t.Fatalf("Marshal(Capabilities) error = %v", err)
	}
	var wire map[string]map[string]any
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatalf("Unmarshal(wire) error = %v", err)
	}
	for _, key := range []string{"runtimeInstall", "embeddedBrowser", "externalBrowser", "computerControl", "notifications", "pet"} {
		if _, ok := wire[key]; !ok {
			t.Fatalf("missing camelCase key %q in %s", key, raw)
		}
	}
	if _, hasReason := wire["runtimeInstall"]["reason"]; hasReason {
		t.Fatalf("available capability should omit empty reason: %s", raw)
	}
	if wire["embeddedBrowser"]["reason"] != "CEF_INSTALL_MISSING" || wire["embeddedBrowser"]["remediation"] == "" {
		t.Fatalf("unavailable capability missing reason/remediation: %s", raw)
	}
	var roundTrip Capabilities
	if err := json.Unmarshal(raw, &roundTrip); err != nil {
		t.Fatalf("Unmarshal(Capabilities) error = %v", err)
	}
	if roundTrip != caps {
		t.Fatalf("roundTrip = %+v, want %+v", roundTrip, caps)
	}
}
