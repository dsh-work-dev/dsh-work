import {Bell, Blocks, FolderOpen, Image, Info, LayoutDashboard, Lock, PawPrint, Search, Settings, ShieldCheck, SlidersHorizontal, Sparkles, SquareTerminal, Stethoscope, Globe, Monitor, Check, ChevronLeft, ChevronRight, Copy, createElement, LoaderCircle, Minus, Power, ScrollText, Square, TriangleAlert, X, type IconNode} from "lucide";

// One maintained icon family (lucide). Only icons in use are imported so the
// bundle stays small; add names here rather than drawing ad-hoc glyphs.
const icons = {
  bell: Bell,
  blocks: Blocks,
  "folder-open": FolderOpen,
  info: Info,
  "layout-dashboard": LayoutDashboard,
  lock: Lock,
  "paw-print": PawPrint,
  image: Image,
  search: Search,
  settings: Settings,
  "shield-check": ShieldCheck,
  "sliders-horizontal": SlidersHorizontal,
  sparkles: Sparkles,
  "square-terminal": SquareTerminal,
  stethoscope: Stethoscope,
  globe: Globe,
  monitor: Monitor,
  check: Check,
  "chevron-left": ChevronLeft,
  "chevron-right": ChevronRight,
  copy: Copy,
  loader: LoaderCircle,
  minus: Minus,
  power: Power,
  "scroll-text": ScrollText,
  square: Square,
  "triangle-alert": TriangleAlert,
  x: X,
} satisfies Record<string, IconNode>;

export type IconName = keyof typeof icons;

/** Decorative icon; the surrounding text carries the meaning. */
export function icon(name: IconName): SVGElement {
  const element = createElement(icons[name], {class: "icon", "aria-hidden": "true", focusable: "false"});
  return element;
}

/** Replace static `<span data-icon="name">` placeholders in markup. */
export function hydrateIcons(root: ParentNode) {
  for (const placeholder of Array.from(root.querySelectorAll<HTMLElement>("[data-icon]"))) {
    const name = placeholder.dataset.icon as IconName;
    if (name in icons) placeholder.replaceWith(icon(name));
  }
}
