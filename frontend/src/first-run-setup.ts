import type {Capabilities} from "./core/capabilities";

export type SetupComputerMode = "official" | "auv";

export interface QuickStartStateInput {
  framed: boolean;
  quickStartCompleted: boolean;
  dismissed: boolean;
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

export function shouldShowQuickStart(input: QuickStartStateInput): boolean {
  return input.framed && !input.quickStartCompleted && !input.dismissed;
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
