package app

import (
	"context"
	"errors"
	"github.com/local/dsh-work/internal/automation"
	"github.com/local/dsh-work/internal/browserhost"
	"github.com/local/dsh-work/internal/settings"
	"time"
)

type AutomationService struct {
	views                   ComputerViews
	permissionLocale        func() settings.Locale
	permissionAppearance    func() settings.Appearance
	service                 *automation.Service
	registrar               browserhost.Registrar
	openBrowserExtension    func() error
	chooseBrowserDirectory  func(string) (string, error)
	openBrowserConversation func(context.Context, string) error
	permissionRendered      func(string)
}

type BrowserPermissionPanel struct {
	ComputerRequest *automation.ComputerConsent `json:"computerRequest,omitempty"`
	Request         *automation.BrowserConsent  `json:"request"`
	Locale          settings.Locale             `json:"locale"`
	Appearance      settings.Appearance         `json:"appearance"`
}

// ReportBrowserPermissionRendered acknowledges presentation only. The native
// permission surface cannot grant authority through this readiness callback.
func (s *AutomationService) ReportBrowserPermissionRendered(ctx context.Context, id string) error {
	if !isTrustedWindow(ctx, "browser-permission") {
		return trustedSurfaceRequired("Open the browser permission window.")
	}
	r, computer := automation.FirstAutomationPermission(s.service.Snapshot())
	if computer != nil || r == nil || id == "" || r.ID != id || r.Phase != "waiting" || !time.Now().Before(r.Expires) {
		return errors.New("BROWSER_CONSENT_INVALID")
	}
	if s.permissionRendered != nil {
		s.permissionRendered(id)
	}
	return nil
}
func SetBrowserPermissionRendered(s *AutomationService, rendered func(string)) {
	s.permissionRendered = rendered
}

// The standalone native window has only permission read/answer authority.
func (s *AutomationService) GetBrowserPermission(ctx context.Context) (BrowserPermissionPanel, error) {
	if !isTrustedWindow(ctx, "browser-permission") {
		return BrowserPermissionPanel{}, trustedSurfaceRequired("Open the browser permission window.")
	}
	panel := BrowserPermissionPanel{Locale: settings.DefaultLocale}
	if s.permissionLocale != nil {
		panel.Locale = s.permissionLocale()
	}
	if s.permissionAppearance != nil {
		panel.Appearance = s.permissionAppearance()
	}
	v := s.service.Snapshot()
	panel.Request, panel.ComputerRequest = automation.FirstAutomationPermission(v)
	return panel, nil
}
func SetBrowserPermissionLocale(s *AutomationService, locale func() settings.Locale) {
	s.permissionLocale = locale
}
func SetBrowserPermissionAppearance(s *AutomationService, appearance func() settings.Appearance) {
	s.permissionAppearance = appearance
}
func (s *AutomationService) AnswerBrowserPermission(ctx context.Context, id, choice string) (BrowserPermissionPanel, error) {
	if !isTrustedWindow(ctx, "browser-permission") {
		return BrowserPermissionPanel{}, trustedSurfaceRequired("Open the browser permission window.")
	}
	v := s.service.Snapshot()
	if v.ComputerAccess != nil {
		for _, r := range v.ComputerAccess.Requests {
			if r.ID == id {
				if _, err := s.service.AnswerComputerConsent(ctx, id, choice); err != nil {
					return BrowserPermissionPanel{}, err
				}
				return s.GetBrowserPermission(ctx)
			}
		}
	}
	if _, err := s.service.AnswerBrowserConsent(ctx, id, choice); err != nil {
		return BrowserPermissionPanel{}, err
	}
	return s.GetBrowserPermission(ctx)
}

func NewAutomationService(service *automation.Service) *AutomationService {
	return &AutomationService{service: service}
}
func (s *AutomationService) GetAutomation(ctx context.Context) (automation.Snapshot, error) {
	if !isTrustedWindow(ctx, "workspace") {
		return automation.Snapshot{}, trustedSurfaceRequired("Open DSH Work Settings.")
	}
	return s.service.InspectInstalled(), nil
}

func (s *AutomationService) CheckAutomationComponents(ctx context.Context, force bool) (automation.Snapshot, error) {
	if !isTrustedWindow(ctx, "workspace") {
		return automation.Snapshot{}, trustedSurfaceRequired("Open DSH Work Settings.")
	}
	return s.service.CheckComponents(ctx, force)
}

func (s *AutomationService) SetComputerEngine(ctx context.Context, engine string) (automation.Snapshot, error) {
	if !isTrustedWindow(ctx, "workspace") {
		return automation.Snapshot{}, trustedSurfaceRequired("Open DSH Work Settings.")
	}
	return s.service.SelectComputerEngine(ctx, engine)
}

func (s *AutomationService) InstallAutomationComponent(ctx context.Context, id string, repair bool) (automation.Snapshot, error) {
	if e := s.browserSetupAllowed(ctx); e != nil {
		return automation.Snapshot{}, e
	}
	if id == "browser-extension" {
		return s.PrepareBrowserConnection(ctx)
	}
	c := automation.Capability("")
	switch id {
	case "browser-mcp":
		c = automation.Browser
	case "auv":
		c = automation.AUV
	}
	if repair {
		return s.service.Repair(c)
	}
	return s.service.Retry(c)
}
func (s *AutomationService) SetAutomationEnabled(ctx context.Context, capability string, enabled bool) (automation.Snapshot, error) {
	if !isTrustedWindow(ctx, "workspace") {
		return automation.Snapshot{}, trustedSurfaceRequired("Open DSH Work Settings.")
	}
	return s.service.SetEnabled(ctx, automation.Capability(capability), enabled)
}
func (s *AutomationService) RetryAutomation(ctx context.Context, capability string) (automation.Snapshot, error) {
	if !isTrustedWindow(ctx, "workspace") {
		return automation.Snapshot{}, trustedSurfaceRequired("Open DSH Work Settings.")
	}
	return s.service.Retry(automation.Capability(capability))
}
func (s *AutomationService) RepairAutomation(ctx context.Context, capability string) (automation.Snapshot, error) {
	if !isTrustedWindow(ctx, "workspace") {
		return automation.Snapshot{}, trustedSurfaceRequired("Open Browser settings.")
	}
	return s.service.Repair(automation.Capability(capability))
}

func (s *AutomationService) SetDefaultBrowserEnabled(ctx context.Context, enabled bool) (automation.Snapshot, error) {
	if !isTrustedWindow(ctx, "workspace") {
		return automation.Snapshot{}, trustedSurfaceRequired("Open DSH Work Settings.")
	}
	return s.service.SetDefaultBrowser(ctx, enabled)
}

// Setup mutations remain on the existing trusted workbench/current-profile path.
// Native hello and binding candidates themselves never constitute authorization.
func (s *AutomationService) browserSetupAllowed(ctx context.Context) error {
	if !isTrustedWindow(ctx, "workspace") {
		return trustedSurfaceRequired("Open DSH Work Settings.")
	}
	if !s.service.Snapshot().CanChange {
		return automation.ErrRevoked
	}
	return nil
}
func SetBrowserHostRegistrar(s *AutomationService, r browserhost.Registrar) {
	s.registrar = r
}
func (s *AutomationService) prepareBrowserHost(ctx context.Context) {
	s.service.BrowserDiscovery(browserhost.Discover())
	if s.registrar != nil {
		s.service.BrowserRegistration(s.registrar.Ensure(ctx))
	}
}
func (s *AutomationService) PrepareBrowserConnection(ctx context.Context) (automation.Snapshot, error) {
	if e := s.browserSetupAllowed(ctx); e != nil {
		return automation.Snapshot{}, e
	}
	s.prepareBrowserHost(ctx)
	return s.service.Snapshot(), nil
}
func (s *AutomationService) ConfirmBrowserBinding(ctx context.Context, id string) (automation.Snapshot, error) {
	if e := s.browserSetupAllowed(ctx); e != nil {
		return automation.Snapshot{}, e
	}
	if _, e := s.service.ConfirmBrowserBinding(ctx, id); e != nil {
		return s.service.Snapshot(), e
	}
	return s.service.Snapshot(), nil
}
func (s *AutomationService) CancelBrowserBinding(ctx context.Context, id string) (automation.Snapshot, error) {
	if e := s.browserSetupAllowed(ctx); e != nil {
		return automation.Snapshot{}, e
	}
	s.service.CancelBrowserBinding(id)
	return s.service.Snapshot(), nil
}
func (s *AutomationService) SelectBrowserBinding(ctx context.Context, id string) (automation.Snapshot, error) {
	if e := s.browserSetupAllowed(ctx); e != nil {
		return automation.Snapshot{}, e
	}
	if e := s.service.SelectBrowserBinding(ctx, id); e != nil {
		return s.service.Snapshot(), e
	}
	return s.service.Snapshot(), nil
}
func (s *AutomationService) ForgetBrowserBinding(ctx context.Context, id string) (automation.Snapshot, error) {
	if e := s.browserSetupAllowed(ctx); e != nil {
		return automation.Snapshot{}, e
	}
	if e := s.service.ForgetBrowserBinding(ctx, id); e != nil {
		return s.service.Snapshot(), e
	}
	return s.service.Snapshot(), nil
}

func (s *AutomationService) RenameBrowserBinding(ctx context.Context, id, name string) (automation.Snapshot, error) {
	if err := s.browserSetupAllowed(ctx); err != nil {
		return automation.Snapshot{}, err
	}
	if err := s.service.RenameBrowserBinding(ctx, id, name); err != nil {
		return s.service.Snapshot(), err
	}
	return s.service.Snapshot(), nil
}

func SetBrowserExtensionFolder(s *AutomationService, open func() error) {
	s.openBrowserExtension = open
}
func (s *AutomationService) OpenBrowserExtensionFolder(ctx context.Context) error {
	if e := s.browserSetupAllowed(ctx); e != nil {
		return e
	}
	if s.openBrowserExtension == nil {
		return browserhost.ErrUnsupported
	}
	return s.openBrowserExtension()
}

func SetBrowserProfileDirectoryPicker(s *AutomationService, choose func(string) (string, error)) {
	s.chooseBrowserDirectory = choose
}
func (s *AutomationService) ConfigureBrowserLaunch(ctx context.Context, id string) (automation.Snapshot, error) {
	if err := s.browserSetupAllowed(ctx); err != nil {
		return automation.Snapshot{}, err
	}
	state := s.service.Snapshot()
	if state.Profiles.Selected != id || s.chooseBrowserDirectory == nil {
		return state, automation.ErrRevoked
	}
	directory := ""
	for _, b := range state.Profiles.Bindings {
		if b.ID == id {
			directory = b.LaunchDirectory
		}
	}
	chosen, err := s.chooseBrowserDirectory(directory)
	if err != nil || chosen == "" {
		return s.service.Snapshot(), err
	}
	err = s.service.ConfigureBrowserLaunch(ctx, id, chosen)
	return s.service.Snapshot(), err
}
func (s *AutomationService) ClearBrowserLaunch(ctx context.Context, id string) (automation.Snapshot, error) {
	if err := s.browserSetupAllowed(ctx); err != nil {
		return automation.Snapshot{}, err
	}
	err := s.service.ConfigureBrowserLaunch(ctx, id, "")
	return s.service.Snapshot(), err
}
func (s *AutomationService) OpenBrowserProfile(ctx context.Context, id string) (automation.Snapshot, error) {
	if err := s.browserSetupAllowed(ctx); err != nil {
		return automation.Snapshot{}, err
	}
	err := s.service.OpenBrowserProfile(ctx, id)
	return s.service.Snapshot(), err
}

func (s *AutomationService) AnswerBrowserConsent(ctx context.Context, id, choice string) (automation.Snapshot, error) {
	if err := s.browserSetupAllowed(ctx); err != nil {
		return automation.Snapshot{}, err
	}
	return s.service.AnswerBrowserConsent(ctx, id, choice)
}
func (s *AutomationService) SetBrowserPolicy(ctx context.Context, revision uint64, policy settings.BrowserPolicy) (automation.Snapshot, error) {
	if err := s.browserSetupAllowed(ctx); err != nil {
		return automation.Snapshot{}, err
	}
	return s.service.SetBrowserPolicy(ctx, revision, policy)
}
func (s *AutomationService) StopBrowserUse(ctx context.Context, session, lifetime string) (automation.Snapshot, error) {
	if !isTrustedWindow(ctx, "workspace") {
		return automation.Snapshot{}, trustedSurfaceRequired("Open DSH Work.")
	}
	err := s.service.StopBrowserUse(session, lifetime)
	return s.service.Snapshot(), err
}

func SetBrowserConversationOpener(s *AutomationService, open func(context.Context, string) error) {
	s.openBrowserConversation = open
}
func (s *AutomationService) OpenBrowserConversation(ctx context.Context, session string) error {
	if !isTrustedWindow(ctx, "workspace") {
		return trustedSurfaceRequired("Open DSH Work.")
	}
	if s.openBrowserConversation == nil {
		return automation.ErrUnavailable
	}
	snapshot := s.service.Snapshot()
	if snapshot.BrowserAccess == nil {
		return automation.ErrUnavailable
	}
	for _, entry := range snapshot.BrowserAccess.Sessions {
		if entry.Session == session {
			return s.openBrowserConversation(ctx, session)
		}
	}
	return automation.ErrRevoked
}

func (s *AutomationService) AnswerComputerConsent(ctx context.Context, id, choice string) (automation.Snapshot, error) {
	if !isTrustedWindow(ctx, "workspace") {
		return automation.Snapshot{}, trustedSurfaceRequired("Open DSH Work.")
	}
	return s.service.AnswerComputerConsent(ctx, id, choice)
}

// ComputerView exposes presentation state, never an OS window handle.
type ComputerView struct {
	ID         string `json:"id"`
	ReadyToken string `json:"readyToken"`
	Title      string `json:"title"`
	Summary    string `json:"summary"`
	App        string `json:"app"`
	Action     string `json:"action"`
	Official   bool   `json:"official"`
	Observing  bool   `json:"observing"`
	Collapsed  bool   `json:"collapsed"`
	CanSwitch  bool   `json:"canSwitch"`
	Dismissed  bool   `json:"dismissed"`
	Stopping   bool   `json:"stopping"`
}

type ComputerViews interface {
	Control() ComputerView
	Act(context.Context, string, string) error
}

func SetComputerViews(s *AutomationService, views ComputerViews) { s.views = views }

func (s *AutomationService) ComputerViewAction(ctx context.Context, id string, action string) error {
	if !isTrustedWindow(ctx, "computer-control") || s.views == nil {
		return trustedSurfaceRequired("Open computer controls.")
	}
	return s.views.Act(ctx, id, action)
}

type ComputerControlPanel struct {
	View       ComputerView                `json:"view"`
	State      automation.ComputerSnapshot `json:"state"`
	Locale     settings.Locale             `json:"locale"`
	Appearance settings.Appearance         `json:"appearance"`
}

func (s *AutomationService) GetComputerControl(ctx context.Context) (ComputerControlPanel, error) {
	if !isTrustedWindow(ctx, "computer-control") && !isTrustedWindow(ctx, "computer-pointer") {
		return ComputerControlPanel{}, trustedSurfaceRequired("Open computer controls.")
	}
	p := ComputerControlPanel{Locale: settings.DefaultLocale}
	if s.views != nil && isTrustedWindow(ctx, "computer-control") {
		p.View = s.views.Control()
	}
	if s.permissionLocale != nil {
		p.Locale = s.permissionLocale()
	}
	if s.permissionAppearance != nil {
		p.Appearance = s.permissionAppearance()
	}
	v := s.service.Snapshot()
	if v.ComputerAccess != nil {
		p.State = *v.ComputerAccess
	}
	return p, nil
}
func (s *AutomationService) StopComputerUse(ctx context.Context, session, lifetime string) (automation.Snapshot, error) {
	if !isTrustedWindow(ctx, "workspace") && !isTrustedWindow(ctx, "computer-control") {
		return automation.Snapshot{}, trustedSurfaceRequired("Open computer controls.")
	}
	v := s.service.Snapshot()
	if v.ComputerAccess == nil || v.ComputerAccess.Use == nil || v.ComputerAccess.Use.Session != session || v.ComputerAccess.Use.Lifetime != lifetime {
		return v, automation.ErrRevoked
	}
	err := s.service.StopComputerUse(session, lifetime)
	return s.service.Snapshot(), err
}

func (s *AutomationService) SetComputerPolicy(ctx context.Context, revision uint64, policy settings.ComputerPolicy) (automation.Snapshot, error) {
	if !isTrustedWindow(ctx, "workspace") {
		return automation.Snapshot{}, trustedSurfaceRequired("Open computer settings.")
	}
	return s.service.SetComputerPolicy(ctx, revision, policy)
}
