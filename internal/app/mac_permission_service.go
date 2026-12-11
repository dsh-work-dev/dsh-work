package app

import (
	"context"

	"github.com/local/dsh-work/internal/macpermissions"
)

// MacPermissionRequest carries the workspace's localized guide copy; the
// native panel renders it verbatim and substitutes {application} itself.
type MacPermissionRequest struct {
	Kind               string `json:"kind"`
	Instruction        string `json:"instruction"`
	BackLabel          string `json:"backLabel"`
	FinderLabel        string `json:"finderLabel"`
	UnavailableMessage string `json:"unavailableMessage"`
	SettingsMessage    string `json:"settingsMessage"`
	PollIntervalMS     int    `json:"pollIntervalMs"`
}

// MacPermissionService exposes the macOS permission guide of the selected
// computer-control engine to the workspace.
type MacPermissionService struct {
	permissions *macpermissions.Service
}

func NewMacPermissionService(permissions *macpermissions.Service) *MacPermissionService {
	return &MacPermissionService{permissions: permissions}
}

func (s *MacPermissionService) GetMacPermissions(ctx context.Context) (macpermissions.Status, error) {
	if !isTrustedWindow(ctx, "workspace") {
		return macpermissions.Status{}, trustedSurfaceRequired("Open DSH Work Settings.")
	}
	if s.permissions == nil {
		return macpermissions.Status{Unavailable: macpermissions.UnavailablePlatform}, nil
	}
	return s.permissions.Status(ctx)
}

func (s *MacPermissionService) RequestMacPermission(ctx context.Context, request MacPermissionRequest) (macpermissions.Status, error) {
	if !isTrustedWindow(ctx, "workspace") {
		return macpermissions.Status{}, trustedSurfaceRequired("Open DSH Work Settings.")
	}
	if s.permissions == nil {
		return macpermissions.Status{Unavailable: macpermissions.UnavailablePlatform}, nil
	}
	return s.permissions.Request(ctx, macpermissions.Kind(request.Kind), macpermissions.Copy{
		Instruction:        request.Instruction,
		BackLabel:          request.BackLabel,
		FinderLabel:        request.FinderLabel,
		UnavailableMessage: request.UnavailableMessage,
		SettingsMessage:    request.SettingsMessage,
		PollIntervalMS:     request.PollIntervalMS,
	})
}

func (s *MacPermissionService) DismissMacPermissionGuide(ctx context.Context) error {
	if !isTrustedWindow(ctx, "workspace") {
		return trustedSurfaceRequired("Open DSH Work Settings.")
	}
	if s.permissions != nil {
		s.permissions.Dismiss()
	}
	return nil
}
