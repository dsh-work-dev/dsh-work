import {applyLocale, defaultLocale} from "../core/i18n/index";
import {hydrateIcons} from "../ui/icons";
import {mountPetOverlay} from "../pet_overlay";

hydrateIcons(document);
applyLocale(defaultLocale);
mountPetOverlay();
