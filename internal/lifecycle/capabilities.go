package lifecycle

// CapabilityStatus reports whether a host capability is available and, when
// unavailable, provides an internal reason code plus plain-language remediation.
type CapabilityStatus struct {
	Available   bool   `json:"available"`
	Reason      string `json:"reason,omitempty"`
	Remediation string `json:"remediation,omitempty"`
}

// Capabilities describes the runtime-detected desktop feature matrix of the
// running host. UI surfaces consume this to gate unavailable actions and guide
// users without hardcoding platform checks.
type Capabilities struct {
	RuntimeInstall  CapabilityStatus `json:"runtimeInstall"`
	EmbeddedBrowser CapabilityStatus `json:"embeddedBrowser"`
	ExternalBrowser CapabilityStatus `json:"externalBrowser"`
	ComputerControl CapabilityStatus `json:"computerControl"`
	Notifications   CapabilityStatus `json:"notifications"`
	Pet             CapabilityStatus `json:"pet"`
}
