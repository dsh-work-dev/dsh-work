import {mountSettingSwitches} from "./ui/setting-switch";
import {hydrateIcons} from "./ui/icons";

import {mountHost} from "./startup";
import {mountShell} from "./shell";

import {applyLocale, defaultLocale, mountLocale} from "./core/i18n/index";
import {mountManager} from "./manager";
import {mountAppearance} from "./core/theme/appearance";
import {appLog} from "./app-log";
import {installGlobalErrorLogging} from "./log";
import {HostService} from "../bindings/github.com/local/dsh-work/internal/desktopclient";

document.documentElement.dataset.surface = "host";

hydrateIcons(document);
applyLocale(defaultLocale);
mountLocale();
document.title = "DSH Work";

installGlobalErrorLogging(appLog);
mountAppearance(() => HostService.GetAppearance());
mountHost();

if (new URLSearchParams(window.location.search).get("shell") === "1") {
  mountSettingSwitches(document);
  mountManager();
  mountShell();
}
