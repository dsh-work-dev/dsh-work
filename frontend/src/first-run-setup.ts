import type {Snapshot} from "../bindings/github.com/local/dsh-work/internal/dshmanager";
import type {Capabilities} from "./core/capabilities";
import type {LifecycleStatus} from "./lifecycle";

export type SetupComputerMode = "official" | "auv";

export interface FirstRunSetupStateInput {
  snapshot?: Pick<Snapshot, "configured" | "current" | "knownGood">;
  status: Pick<LifecycleStatus, "error">;
  customizeMode: boolean;
  active: boolean;
  busy: boolean;
  connectionFailed: boolean;
}

export interface SetupAddonSelections {
  embeddedBrowser: boolean;
  computerControl: boolean;
  computerMode: SetupComputerMode;
  desktopPet: boolean;
}

export interface SetupAddonVisibility {
  showEmbeddedBrowser: boolean;
  showComputerModes: boolean;
}

export function isUnconfiguredFirstRun(
  snapshot: Pick<Snapshot, "configured" | "current" | "knownGood"> | undefined,
  status: Pick<LifecycleStatus, "error">,
): boolean {
  if (!snapshot) return false;
  return (
    !snapshot.configured &&
    !snapshot.current &&
    !snapshot.knownGood &&
    status.error?.code === "PROFILE_REQUIRED"
  );
}

export function shouldShowFirstRunSetup(input: FirstRunSetupStateInput): boolean {
  const {snapshot, status, customizeMode, active, busy, connectionFailed} = input;
  return (
    isUnconfiguredFirstRun(snapshot, status) &&
    !customizeMode &&
    !active &&
    !busy &&
    !connectionFailed
  );
}

export function defaultSetupAddonSelections(): SetupAddonSelections {
  return {
    embeddedBrowser: false,
    computerControl: false,
    computerMode: "official",
    desktopPet: false,
  };
}

export function resolveSetupAddonVisibility(
  capabilities: Capabilities | undefined,
  selections: SetupAddonSelections,
): SetupAddonVisibility {
  const showEmbeddedBrowser =
    capabilities?.embeddedBrowser.available === false &&
    capabilities?.embeddedBrowser.reason === "CEF_INSTALL_MISSING";
  return {
    showEmbeddedBrowser,
    showComputerModes: selections.computerControl,
  };
}
