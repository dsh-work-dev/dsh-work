package desktopapp

import (
	"context"
	"runtime"

	"github.com/local/dsh-work/internal/embeddedbrowser/distribution"
	"github.com/local/dsh-work/internal/lifecycle"
	dshworkpet "github.com/local/dsh-work/internal/pet"
)

type capabilitiesInput struct {
	RuntimeInstallerAvailable   bool
	NodeInstallerAvailable      bool
	EmbeddedAvailability        func(context.Context) (distribution.Availability, error)
	AutomationPreparerAvailable bool
	ComputerEngineSupported     bool
	NotificationsAvailable      bool
	PetOverlay                  dshworkpet.OverlayCapabilities
}

func computeCapabilities(ctx context.Context, input capabilitiesInput) lifecycle.Capabilities {
	caps := lifecycle.Capabilities{
		RuntimeInstall:  runtimeInstallCapability(input.RuntimeInstallerAvailable && input.NodeInstallerAvailable),
		EmbeddedBrowser: embeddedBrowserCapability(ctx, input.EmbeddedAvailability),
		ExternalBrowser: externalBrowserCapability(input.AutomationPreparerAvailable),
		ComputerControl: computerControlCapability(input.ComputerEngineSupported),
		Notifications:   notificationsCapability(input.NotificationsAvailable),
		Pet:             petCapability(input.PetOverlay),
	}
	return caps
}

func runtimeInstallCapability(available bool) lifecycle.CapabilityStatus {
	if available {
		return lifecycle.CapabilityStatus{Available: true}
	}
	return lifecycle.CapabilityStatus{
		Available:   false,
		Reason:      "PLATFORM_UNSUPPORTED",
		Remediation: "Install Node.js and DSH manually on this platform.",
	}
}

func embeddedBrowserCapability(ctx context.Context, availability func(context.Context) (distribution.Availability, error)) lifecycle.CapabilityStatus {
	if availability == nil {
		return lifecycle.CapabilityStatus{
			Available:   false,
			Reason:      "CEF_PLATFORM_UNSUPPORTED",
			Remediation: "Use an external browser on this platform.",
		}
	}
	state, err := availability(ctx)
	if err != nil {
		return lifecycle.CapabilityStatus{
			Available:   false,
			Reason:      "CEF_UNAVAILABLE",
			Remediation: "Use an external browser or check your DSH Work installation.",
		}
	}
	if state.State == distribution.Ready {
		return lifecycle.CapabilityStatus{Available: true}
	}
	remediation := "Use an external browser on this platform."
	switch state.State {
	case distribution.Missing:
		remediation = "Install the built-in browser component or use an external browser."
		if runtime.GOOS == "windows" {
			remediation = "Install the Full edition of DSH Work to use the built-in browser, or use an external browser."
		}
	case distribution.UnsupportedRuntime:
		remediation = "Switch to a supported DSH runtime and the DSH Work profile to use the built-in browser."
	case distribution.Corrupt, distribution.Incompatible:
		remediation = "Reinstall or update DSH Work to repair the built-in browser component."
	}
	return lifecycle.CapabilityStatus{
		Available:   false,
		Reason:      state.Code,
		Remediation: remediation,
	}
}

func externalBrowserCapability(available bool) lifecycle.CapabilityStatus {
	if available {
		return lifecycle.CapabilityStatus{Available: true}
	}
	return lifecycle.CapabilityStatus{
		Available:   false,
		Reason:      "PLATFORM_UNSUPPORTED",
		Remediation: "External browser automation is not available on this platform.",
	}
}

func computerControlCapability(available bool) lifecycle.CapabilityStatus {
	if available {
		return lifecycle.CapabilityStatus{Available: true}
	}
	return lifecycle.CapabilityStatus{
		Available:   false,
		Reason:      "PLATFORM_UNSUPPORTED",
		Remediation: "Computer control is not available on this platform.",
	}
}

func notificationsCapability(available bool) lifecycle.CapabilityStatus {
	if available {
		return lifecycle.CapabilityStatus{Available: true}
	}
	return lifecycle.CapabilityStatus{
		Available:   false,
		Reason:      "NOTIFICATIONS_UNAVAILABLE",
		Remediation: "Enable system notifications for DSH Work in your operating system settings.",
	}
}

func petCapability(overlay dshworkpet.OverlayCapabilities) lifecycle.CapabilityStatus {
	if overlay.Level != dshworkpet.OverlayFallback {
		return lifecycle.CapabilityStatus{Available: true}
	}
	reason := overlay.Reason
	if reason == "" {
		reason = "OVERLAY_UNAVAILABLE"
	}
	return lifecycle.CapabilityStatus{
		Available:   false,
		Reason:      reason,
		Remediation: "Desktop pet overlay requires a desktop environment that supports transparent always-on-top windows.",
	}
}
