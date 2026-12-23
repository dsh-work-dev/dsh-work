import { execFileSync } from "node:child_process";
import { chmodSync, copyFileSync, existsSync, mkdirSync, statSync } from "node:fs";
import { dirname, join, resolve } from "node:path";

if (process.platform !== "darwin") {
  process.exit(0);
}

const repo = resolve(import.meta.dirname, "..");
let binary = join(repo, "bin", "dsh-work");
let appBundle = join(repo, "bin", "DSH Work Dev.app");

for (let i = 2; i < process.argv.length; i += 2) {
  const [flag, value] = process.argv.slice(i, i + 2);
  if (!value || (flag !== "--binary" && flag !== "--output")) {
    throw new Error("Usage: node scripts/wrap-macos-dev-app.mjs [--binary PATH] [--output PATH]");
  }
  if (flag === "--binary") binary = resolve(value);
  if (flag === "--output") appBundle = resolve(value);
}

if (!existsSync(binary)) {
  throw new Error(`macOS dev binary not found: ${binary}`);
}

const contents = join(appBundle, "Contents");
const macOSDir = join(contents, "MacOS");
const resourcesDir = join(contents, "Resources");

mkdirSync(macOSDir, { recursive: true });
mkdirSync(resourcesDir, { recursive: true });

const targetBinary = join(macOSDir, "dsh-work");
copyFileSync(binary, targetBinary);
chmodSync(targetBinary, 0o755);

const binaryDir = dirname(binary);
const animator = join(binaryDir, "dsh-cua-animator");
if (existsSync(animator)) {
  copyFileSync(animator, join(macOSDir, "dsh-cua-animator"));
  copyFileSync(join(binaryDir, "WindowBorder.metal"), join(resourcesDir, "WindowBorder.metal"));
  copyFileSync(join(binaryDir, "dsh-cua-animations.LICENSE"), join(resourcesDir, "dsh-cua-animations.LICENSE"));
  execFileSync("/usr/bin/codesign", ["--force", "--sign", "-", join(macOSDir, "dsh-cua-animator")]);
}
const bridgeSource = join(binaryDir, "workeripc-mac.node");
const bridgeC = join(repo, "internal", "workeripc", "native", "bridge_darwin.c");
const bridgeNeedsBuild =
  !existsSync(bridgeSource) ||
  (existsSync(bridgeC) && statSync(bridgeC).mtimeMs > statSync(bridgeSource).mtimeMs);
if (bridgeNeedsBuild && process.arch === "arm64") {
  execFileSync(
    process.execPath,
    [join(repo, "scripts", "build-workeripc-mac.mjs"), "--output-dir", binaryDir],
    { cwd: repo, stdio: "inherit" },
  );
}
if (existsSync(bridgeSource)) {
  copyFileSync(bridgeSource, join(macOSDir, "workeripc-mac.node"));
}

const devPlist = join(repo, "build", "darwin", "Info.dev.plist");
copyFileSync(devPlist, join(contents, "Info.plist"));

const icons = join(repo, "build", "darwin", "icons.icns");
if (existsSync(icons)) {
  copyFileSync(icons, join(resourcesDir, "icons.icns"));
}

execFileSync("/usr/bin/codesign", ["--force", "--sign", "-", appBundle], {
  cwd: repo,
  stdio: "inherit",
});
