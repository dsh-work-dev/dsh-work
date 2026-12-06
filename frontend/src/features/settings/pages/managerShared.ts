import type {
  LoaderEntry,
  LoaderLayer,
  PluginInfo,
  ProfileRef,
} from "../../../../bindings/github.com/local/dsh-work/internal/dshmanager";
import type {RuntimePreparation} from "../../../lifecycle";
import {t} from "../../../i18n";

export function componentIdentity(version: string, source?: string): string {
  if (!source) return version;
  if (!source.startsWith("dsh-work-extension/")) return `${version} · ${source}`;
  const local = source.split(";")[0].split("/").slice(1);
  if (local.length === 2 && local[0] === version) {
    const revision = local[1].match(/(?:^|-)(r\d+)$/)?.[1];
    return `${version} · ${revision || local[1]}`;
  }
  return `${version} · ${source}`;
}

export function managerErrorMessage(error: unknown, fallbackKey: string): string {
  void error;
  return t(fallbackKey);
}

export function errorText(error: unknown): string {
  if (error instanceof Error) return error.message;
  if (error && typeof error === "object" && "message" in error) return String((error as {message: unknown}).message);
  return String(error);
}

export function isPluginIncompatible(error: unknown): boolean {
  return errorText(error).includes("PLUGIN_INCOMPATIBLE");
}

export function runtimeSourceLabel(value: string): string {
  if (value === "managed") return t("value.installed");
  if (value === "development-fixture") return t("value.development");
  if (value === "system") return t("value.system");
  return t("value.other");
}

export function runtimeArtifactSourceLabel(value: string): string {
  if (value === "official") return t("value.officialSource");
  if (value === "mirror") return t("value.mirrorSource");
  if (value === "local") return t("value.localSource");
  return t("value.unknownSource");
}

export function pluginSourceLabel(plugin: PluginInfo): string {
  if (plugin.sourceKind === "public-registry") {
    return runtimeArtifactSourceLabel(plugin.successfulRoute ?? "");
  }
  if (plugin.sourceKind === "private-registry") return t("value.customRegistry");
  if (plugin.sourceKind === "git") return t("value.gitSource");
  if (plugin.sourceKind === "url") return t("value.urlSource");
  if (plugin.sourceKind === "local") return t("value.localSource");
  return t("value.unknownSource");
}

export function runtimePreparationArtifactKind(
  preparation: Pick<RuntimePreparation, "artifactKind" | "state" | "operation">,
): "node" | "dsh" {
  if (preparation.artifactKind === "node" || preparation.state === "acquiring-node" || preparation.operation === "download-node") {
    return "node";
  }
  return "dsh";
}

export function runtimePreparationProgressPercent(
  preparation: Pick<RuntimePreparation, "hasTotal" | "receivedBytes" | "totalBytes" | "state">,
): number | undefined {
  if (preparation.hasTotal && (preparation.totalBytes ?? 0) > 0) {
    return Math.min(100, Math.round((Math.max(0, preparation.receivedBytes ?? 0) / (preparation.totalBytes ?? 1)) * 100));
  }
  return preparation.state === "installed" ? 100 : undefined;
}

export function filterLoaderLayers(
  layers: LoaderLayer[],
  query: string,
  modifiedOnly = false,
): Array<LoaderLayer & {entries: LoaderEntry[]}> {
  const needle = query.trim().toLowerCase();
  return layers
    .map((layer) => ({
      ...layer,
      entries: (layer.entries ?? []).filter(
        (entry) =>
          (!modifiedOnly || entry.userModified) &&
          (!needle || entry.id.toLowerCase().includes(needle) || entry.package.toLowerCase().includes(needle)),
      ),
    }))
    .filter((layer) => layer.entries.length > 0);
}

export function mergePluginObservation(plugins: PluginInfo[], observed: PluginInfo[]): PluginInfo[] {
  const byPackage = new Map(observed.map((plugin) => [plugin.package || plugin.name, plugin]));
  return plugins.map((plugin) => {
    const match = byPackage.get(plugin.package || plugin.name);
    if (!match) return plugin;
    return {
      ...plugin,
      disabled: match.canToggle ? match.disabled : plugin.disabled,
      canToggle: match.canToggle,
      sourceKind: match.sourceKind,
      successfulRoute: match.successfulRoute,
      version: match.version || plugin.version,
      currentVersion: match.currentVersion || plugin.currentVersion,
      availableVersion: match.availableVersion,
      updateCheck: match.updateCheck,
      incompatible: match.incompatible,
    };
  });
}

export function sameProfileRef(left: ProfileRef | undefined, right: ProfileRef | undefined): boolean {
  return !!left && !!right && left.dataDirectoryId === right.dataDirectoryId && left.name === right.name;
}

export function profileLabel(ref: ProfileRef): string {
  if (ref.dataDirectoryId === "dsh-work" && ref.name === "dsh-work") return "DSH Work";
  return ref.name;
}
