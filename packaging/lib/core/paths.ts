// Repository layout, defined once for every containment check.

import * as path from "node:path";

// This file lives at packaging/lib/core/paths.ts, so three levels up is the
// tap root. A fixed relative path keeps the module free of import-time
// filesystem work; the layout is part of the repository contract.
export const REPO_ROOT = path.resolve(import.meta.dirname, "..", "..", "..");
export const PACKAGING_DIR = path.join(REPO_ROOT, "packaging");
export const APPS_DIR = path.join(PACKAGING_DIR, "apps");
// Font descriptors live apart from apps/: the directory is the kind, so a font
// cannot reach the build matrix, the dispatch plan or a release by sitting in
// apps/ (and an AppImage app cannot hide in fonts/).
export const FONTS_DIR = path.join(PACKAGING_DIR, "fonts");
export const CASKS_DIR = path.join(REPO_ROOT, "Casks");

// Repo-owned files that sit beside an AppImage descriptor: templates, hooks and
// extra files. A font descriptor owns none.
export function appDir(app: string): string {
  return path.join(APPS_DIR, app);
}

export function descriptorPath(app: string, root: "apps" | "fonts" = "apps"): string {
  return path.join(root === "fonts" ? FONTS_DIR : APPS_DIR, app, "app.json");
}

export function caskPath(cask: string): string {
  return path.join(CASKS_DIR, `${cask}.rb`);
}
