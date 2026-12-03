import { execFileSync, spawnSync } from "node:child_process";
import { readdirSync } from "node:fs";
import { join, relative, resolve } from "node:path";

const root = resolve(import.meta.dirname, "..");
const write = process.argv.includes("--write");
const skipDirs = new Set([".git", "node_modules", "tools", "bin", ".research", ".evolve", ".task"]);

function listGoFilesFallback(dir, acc = []) {
  for (const entry of readdirSync(dir, { withFileTypes: true })) {
    const name = entry.name;
    if (entry.isDirectory()) {
      if (skipDirs.has(name) || name.startsWith(".tmp-wails-")) continue;
      listGoFilesFallback(join(dir, name), acc);
    } else if (name.endsWith(".go")) {
      const rel = relative(root, join(dir, name)).replaceAll("\\", "/");
      if (!write && rel.startsWith("internal/desktopclient/")) continue;
      acc.push(rel);
    }
  }
  return acc;
}

const search = ["--files", "-0", "-g", "*.go", "-g", "!tools/**", "-g", "!.tmp-wails-*/"];
// The generated daemon client intentionally uses the generator's formatting.
if (!write) search.push("-g", "!internal/desktopclient/**");

const result = spawnSync("rg", search, { cwd: root, encoding: "utf8" });
let files;
if (result.error && result.error.code === "ENOENT") {
  files = listGoFilesFallback(root);
} else if (result.error) {
  throw result.error;
} else if (result.status !== 0 && result.status !== 1) {
  throw new Error(`Could not list Go files: ${result.stderr}`);
} else {
  files = result.stdout.split("\0").filter(Boolean);
}

const unformatted = [];
// Keep each command line below Windows' process argument limit.
for (let index = 0; index < files.length; index += 50) {
  const output = execFileSync("gofmt", [write ? "-w" : "-l", ...files.slice(index, index + 50)], {
    cwd: root, encoding: "utf8",
  }).trim();
  if (output) unformatted.push(output);
}

if (unformatted.length > 0) {
  console.error("Unformatted Go files\n" + unformatted.join("\n"));
  process.exitCode = 1;
}
