import { execFileSync } from "node:child_process";

function git(args) {
  return execFileSync("git", args, { encoding: "utf8" });
}

for (const directory of [".research", ".evolve"]) {
  const tracked = git(["ls-files", "--cached", "--", directory]).trim();
  if (tracked !== "") throw new Error(`Private working material is tracked in ${directory}:\n${tracked}`);
}

const leakPatterns = [
  {
    label: "internal RED E-67 identifier",
    // An npm integrity digest can contain an arbitrary three-character substring.
    args: ["grep", "-IinE", "-e", "e67", "--and", "--not", "-e",
      '^[[:space:]]*"integrity": "sha(256|384|512)-[A-Za-z0-9+/]+=*",?[[:space:]]*$',
      "--", ".", ":!.agents/skills/red", ":!scripts/check-public-content.mjs"],
  },
  {
    label: "internal RED record reference (E-NN / R-NN)",
    args: ["grep", "-InE", "(^|[^A-Za-z0-9])[RE]-[0-9]{1,3}([^A-Za-z0-9]|$)", "--", ".", ":!*.json", ":!*.lock", ":!*package-lock*", ":!LICENSE", ":!.agents/skills/red", ":!scripts/check-public-content.mjs"],
  },
];
for (const { label, args } of leakPatterns) {
  let matches = "";
  try {
    matches = git(args).trim();
  } catch (error) {
    if (error.status !== 1) throw error;
  }
  if (matches !== "") {
    throw new Error(`Public content contains ${label}:\n${matches}`);
  }
}

for (const args of [
  ["diff", "--check"],
  ["diff", "--cached", "--check"],
]) {
  try {
    git(args);
  } catch (error) {
    throw new Error(`Git whitespace check failed for ${args.join(" ")}: ${error}`);
  }
}

console.log("public-content: no tracked Research/Evolve files; git whitespace checks passed");
