import {Events} from "@wailsio/runtime";
import {HostService} from "../../bindings/github.com/local/dsh-work/internal/desktopclient";
import type {Capabilities, CapabilityStatus} from "../../bindings/github.com/local/dsh-work/internal/lifecycle/models";

export type {Capabilities, CapabilityStatus};

export async function fetchCapabilities(): Promise<Capabilities> {
  return HostService.GetCapabilities();
}

export function subscribeCapabilities(listener: (capabilities: Capabilities) => void): () => void {
  return Events.On("capabilities", event => {
    if (event?.data) {
      listener(event.data as Capabilities);
    }
  });
}
