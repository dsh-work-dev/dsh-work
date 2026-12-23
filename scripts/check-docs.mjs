import { existsSync, readdirSync, readFileSync, statSync } from "node:fs";
import path from "node:path";

const root = process.cwd();
const errors = [];

function rel(filePath) {
  return path.relative(root, filePath).replaceAll("\\", "/");
}

function listMarkdownFiles(dir) {
  if (!existsSync(dir)) return [];
  return readdirSync(dir)
    .filter((name) => name.endsWith(".md"))
    .sort();
}

function headingSignature(content) {
  const lines = content.replace(/\r\n/g, "\n").split("\n");
  let inFence = false;
  const levels = [];
  for (const line of lines) {
    if (/^```/.test(line.trim())) {
      inFence = !inFence;
      continue;
    }
    if (inFence) continue;
    const match = /^(#{1,3})\s+/.exec(line);
    if (match) levels.push(match[1].length);
  }
  return levels;
}

function checkLinksAndPaths(filePath, content) {
  const dir = path.dirname(filePath);
  const lines = content.replace(/\r\n/g, "\n").split("\n");
  let inFence = false;
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i];
    if (/^```/.test(line.trim())) {
      inFence = !inFence;
      continue;
    }
    if (inFence) continue;

    // Check relative markdown links [text](target)
    const linkRe = /\[[^\]]*\]\(([^)]+)\)/g;
    let match;
    while ((match = linkRe.exec(line)) !== null) {
      const raw = match[1].trim();
      if (/^(https?:|mailto:|#)/.test(raw)) continue;
      const target = raw.split("#")[0];
      if (!target) continue;
      const resolved = path.resolve(dir, target);
      if (!existsSync(resolved)) {
        errors.push(`${rel(filePath)}:${i + 1}: broken link -> ${raw}`);
      }
    }
  }
}

function comparePair(canonicalPath, mirrorPath, label) {
  if (!existsSync(canonicalPath)) {
    errors.push(`missing canonical file: ${rel(canonicalPath)}`);
    return;
  }
  if (!existsSync(mirrorPath)) {
    errors.push(`missing ${label} mirror: ${rel(mirrorPath)}`);
    return;
  }
  const enSig = headingSignature(readFileSync(canonicalPath, "utf8"));
  const mirSig = headingSignature(readFileSync(mirrorPath, "utf8"));
  if (enSig.join(",") !== mirSig.join(",")) {
    errors.push(
      `heading mismatch (${label}) between ${rel(canonicalPath)} [${enSig.join(",")}] and ${rel(mirrorPath)} [${mirSig.join(",")}]`
    );
  }
}

// 1. Check root trilingual mirrors
for (const base of ["README", "CONTRIBUTING", "COMMERCIAL"]) {
  comparePair(path.join(root, `${base}.md`), path.join(root, `${base}.zh-CN.md`), "zh-CN");
  comparePair(path.join(root, `${base}.md`), path.join(root, `${base}.ja-JP.md`), "ja-JP");
}

// 2. Check 1:1 suffix parity in docs/ (and forbid legacy locale subdirectories)
const docsRoot = path.join(root, "docs");
for (const legacyDir of ["zh-CN", "ja-JP"]) {
  if (existsSync(path.join(docsRoot, legacyDir))) {
    errors.push(`legacy locale directory must not exist: docs/${legacyDir}/ (use filename suffixes instead)`);
  }
}

const allDocsMd = listMarkdownFiles(docsRoot);
const enDocs = allDocsMd.filter((f) => !f.endsWith(".zh-CN.md") && !f.endsWith(".ja-JP.md"));
const zhDocs = allDocsMd.filter((f) => f.endsWith(".zh-CN.md"));
const jaDocs = allDocsMd.filter((f) => f.endsWith(".ja-JP.md"));

for (const file of enDocs) {
  const stem = file.slice(0, -".md".length);
  comparePair(path.join(docsRoot, file), path.join(docsRoot, `${stem}.zh-CN.md`), "zh-CN");
  comparePair(path.join(docsRoot, file), path.join(docsRoot, `${stem}.ja-JP.md`), "ja-JP");
}
for (const file of zhDocs) {
  const canonical = file.slice(0, -".zh-CN.md".length) + ".md";
  if (!enDocs.includes(canonical)) errors.push(`orphan zh-CN doc without English canonical: docs/${file}`);
}
for (const file of jaDocs) {
  const canonical = file.slice(0, -".ja-JP.md".length) + ".md";
  if (!enDocs.includes(canonical)) errors.push(`orphan ja-JP doc without English canonical: docs/${file}`);
}

// 3. Check all links across all tracked doc markdown files
const allDocFiles = [
  "README.md",
  "README.zh-CN.md",
  "README.ja-JP.md",
  "CONTRIBUTING.md",
  "CONTRIBUTING.zh-CN.md",
  "CONTRIBUTING.ja-JP.md",
  "COMMERCIAL.md",
  "COMMERCIAL.zh-CN.md",
  "COMMERCIAL.ja-JP.md",
  "AGENTS.md",
  ...allDocsMd.map((f) => `docs/${f}`),
];

for (const relPath of allDocFiles) {
  const full = path.join(root, relPath);
  if (!existsSync(full) || !statSync(full).isFile()) continue;
  checkLinksAndPaths(full, readFileSync(full, "utf8"));
}

if (errors.length > 0) {
  console.error("docs-check FAILED:\n" + errors.map((e) => `  - ${e}`).join("\n"));
  process.exit(1);
}

console.log(
  `docs-check: ${allDocFiles.length} doc files verified (trilingual parity + links + headings)`
);
