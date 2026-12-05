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
comparePair(path.join(root, "README.md"), path.join(root, "README.zh-CN.md"), "zh-CN");
comparePair(path.join(root, "README.md"), path.join(root, "README.ja-JP.md"), "ja-JP");
comparePair(path.join(root, "CONTRIBUTING.md"), path.join(root, "docs/zh-CN/CONTRIBUTING.md"), "zh-CN");
comparePair(path.join(root, "CONTRIBUTING.md"), path.join(root, "docs/ja-JP/CONTRIBUTING.md"), "ja-JP");
comparePair(path.join(root, "COMMERCIAL.md"), path.join(root, "docs/zh-CN/COMMERCIAL.md"), "zh-CN");
comparePair(path.join(root, "COMMERCIAL.md"), path.join(root, "docs/ja-JP/COMMERCIAL.md"), "ja-JP");

// 2. Check 1:1 parity in docs/, docs/zh-CN/, docs/ja-JP/
const docsRoot = path.join(root, "docs");
const enDocs = listMarkdownFiles(docsRoot);
const zhDocs = listMarkdownFiles(path.join(docsRoot, "zh-CN")).filter(
  (f) => f !== "CONTRIBUTING.md" && f !== "COMMERCIAL.md"
);
const jaDocs = listMarkdownFiles(path.join(docsRoot, "ja-JP")).filter(
  (f) => f !== "CONTRIBUTING.md" && f !== "COMMERCIAL.md"
);

for (const file of enDocs) {
  comparePair(path.join(docsRoot, file), path.join(docsRoot, "zh-CN", file), "zh-CN");
  comparePair(path.join(docsRoot, file), path.join(docsRoot, "ja-JP", file), "ja-JP");
}
for (const file of zhDocs) {
  if (!enDocs.includes(file)) errors.push(`orphan zh-CN doc without English canonical: docs/zh-CN/${file}`);
}
for (const file of jaDocs) {
  if (!enDocs.includes(file)) errors.push(`orphan ja-JP doc without English canonical: docs/ja-JP/${file}`);
}

// 3. Check all links across all tracked doc markdown files
const allDocFiles = [
  "README.md",
  "README.zh-CN.md",
  "README.ja-JP.md",
  "CONTRIBUTING.md",
  "COMMERCIAL.md",
  "AGENTS.md",
  ...enDocs.map((f) => `docs/${f}`),
  ...listMarkdownFiles(path.join(docsRoot, "zh-CN")).map((f) => `docs/zh-CN/${f}`),
  ...listMarkdownFiles(path.join(docsRoot, "ja-JP")).map((f) => `docs/ja-JP/${f}`),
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
