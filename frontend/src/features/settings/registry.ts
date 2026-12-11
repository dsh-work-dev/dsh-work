import type {IconName} from "../../ui/icons";

export type SettingsGroupId =
  | "appearance"
  | "automation"
  | "environment"
  | "security"
  | "system";

export type SettingsSectionId =
  | "themes"
  | "splash"
  | "pets"
  | "browser"
  | "computer"
  | "runtimes"
  | "profiles"
  | "plugins"
  | "permissions"
  | "privacy"
  | "notifications"
  | "data-directories"
  | "diagnostics"
  | "about";

export interface SettingsNavItem {
  id: SettingsSectionId;
  group: SettingsGroupId;
  labelKey: string;
  icon: IconName;
  keywords: readonly string[];
  badgeId?: string;
}

export interface SettingsNavGroup {
  id: SettingsGroupId;
  labelKey: string;
}

/**
 * Five single-concept navigation groups (zero compound "A & B" labels),
 * designed to scale cleanly as new settings are added.
 */
export const settingsNavGroups: readonly SettingsNavGroup[] = [
  {id: "appearance", labelKey: "manager.groupAppearance"},
  {id: "automation", labelKey: "manager.groupAutomation"},
  {id: "environment", labelKey: "manager.groupEnvironment"},
  {id: "security", labelKey: "manager.groupSecurity"},
  {id: "system", labelKey: "manager.groupSystem"},
];

export const settingsNavItems: readonly SettingsNavItem[] = [
  {id: "themes", group: "appearance", labelKey: "manager.themes", icon: "sparkles", keywords: ["theme", "dark", "light", "mode", "color", "custom", "appearance", "主题", "外观", "深色", "浅色", "テーマ"]},
  {id: "splash", group: "appearance", labelKey: "manager.splash", icon: "image", keywords: ["whale", "video", "image", "boot", "启动画面", "开屏", "スプラッシュ"]},
  {id: "pets", group: "appearance", labelKey: "manager.pets", icon: "paw-print", keywords: ["pet", "sprite", "size", "topmost", "桌宠", "宠物", "ペット"]},
  {id: "browser", group: "automation", labelKey: "manager.browser", icon: "globe", keywords: ["chrome", "edge", "extension", "playwright", "mcp", "link", "open links", "embedded", "external", "浏览器", "内置浏览器", "外部浏览器", "链接", "扩展", "ブラウザ", "リンク"]},
  {id: "computer", group: "automation", labelKey: "manager.computer", icon: "monitor", keywords: ["cua", "auv", "desktop", "screen", "电脑", "桌面控制", "コンピュータ"]},
  {id: "runtimes", group: "environment", labelKey: "manager.runtimes", icon: "square-terminal", keywords: ["dsh", "node", "version", "download", "startup", "rollback", "运行时", "启动", "回滚", "ランタイム"]},
  {id: "profiles", group: "environment", labelKey: "manager.profiles", icon: "sliders-horizontal", keywords: ["profile", "backup", "clone", "import", "配置", "备份", "导入", "プロファイル"]},
  {id: "plugins", group: "environment", labelKey: "manager.plugins", icon: "blocks", keywords: ["plugin", "upgrade", "loader", "official", "插件", "升级", "プラグイン"]},
  {id: "permissions", group: "security", labelKey: "manager.permissions", icon: "shield-check", keywords: ["permission", "site", "app", "allow", "block", "policy", "权限", "策略", "権限"]},
  {id: "privacy", group: "security", labelKey: "manager.privacy", icon: "lock", keywords: ["privacy", "telemetry", "analytics", "local", "隐私", "遥测", "プライバシー"]},
  {id: "notifications", group: "system", labelKey: "manager.notifications", icon: "bell", keywords: ["language", "locale", "preferences", "toast", "alert", "approval", "语言", "偏好", "通知", "提醒", "言語", "通知"]},
  {id: "data-directories", group: "system", labelKey: "manager.dataDirectories", icon: "folder-open", keywords: ["storage", "path", "migrate", "folder", "存储", "目录", "迁移", "ストレージ"]},
  {id: "diagnostics", group: "system", labelKey: "manager.diagnostics", icon: "stethoscope", keywords: ["log", "debug", "problem", "export", "bundle", "日志", "诊断", "排查", "診断"]},
  {id: "about", group: "system", labelKey: "manager.about", icon: "info", keywords: ["version", "update", "channel", "stable", "beta", "nightly", "quick start", "onboarding", "关于", "更新", "快速开始", "バージョン", "クイックスタート"], badgeId: "about-update-badge"},
];

export function isSettingsSection(value: string | null | undefined): value is SettingsSectionId {
  return settingsNavItems.some((item) => item.id === value);
}

export function itemsInGroup(group: SettingsGroupId): readonly SettingsNavItem[] {
  return settingsNavItems.filter((item) => item.group === group);
}
