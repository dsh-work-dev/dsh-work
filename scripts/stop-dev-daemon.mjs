import {execFileSync} from "node:child_process";
import {resolve, sep} from "node:path";

const repo = resolve(import.meta.dirname, "..");
const binPrefix = resolve(repo, "bin") + sep;
const binPrefixLower = binPrefix.toLowerCase();

function listUnixDevDaemons() {
  let output = "";
  try {
    output = execFileSync("ps", ["-axo", "pid=,command="], {encoding: "utf8"});
  } catch {
    return [];
  }
  const pids = [];
  for (const rawLine of output.split(/\r?\n/)) {
    const line = rawLine.trim();
    if (!line) continue;
    const match = /^(\d+)\s+(.+)$/.exec(line);
    if (!match) continue;
    const pid = Number(match[1]);
    const command = match[2];
    if (!Number.isInteger(pid) || pid <= 1 || pid === process.pid) continue;
    if (!command.includes("--daemon")) continue;
    if (command.startsWith(binPrefix) || command.includes(` ${binPrefix}`)) {
      pids.push(pid);
    }
  }
  return pids;
}

function listWindowsDevDaemons() {
  let output = "";
  try {
    output = execFileSync(
      "powershell",
      [
        "-NoProfile",
        "-Command",
        "Get-CimInstance Win32_Process -Filter \"Name='dsh-work.exe'\" | ForEach-Object { \"$($_.ProcessId)`t$($_.ExecutablePath)`t$($_.CommandLine)\" }",
      ],
      {encoding: "utf8"},
    );
  } catch {
    return [];
  }
  const pids = [];
  for (const rawLine of output.split(/\r?\n/)) {
    const line = rawLine.trim();
    if (!line) continue;
    const [pidText, exePath = "", cmdLine = ""] = line.split("\t");
    const pid = Number(pidText);
    if (!Number.isInteger(pid) || pid <= 1 || pid === process.pid) continue;
    if (!cmdLine.includes("--daemon")) continue;
    if (exePath.toLowerCase().startsWith(binPrefixLower)) {
      pids.push(pid);
    }
  }
  return pids;
}

function isAlive(pid) {
  try {
    process.kill(pid, 0);
    return true;
  } catch {
    return false;
  }
}

function sleep(ms) {
  Atomics.wait(new Int32Array(new SharedArrayBuffer(4)), 0, 0, ms);
}

const pids = process.platform === "win32" ? listWindowsDevDaemons() : listUnixDevDaemons();
if (pids.length === 0) {
  process.exit(0);
}

for (const pid of pids) {
  try {
    process.kill(pid, "SIGTERM");
  } catch {
    // Already exited.
  }
}

const deadline = Date.now() + 5000;
while (Date.now() < deadline && pids.some(isAlive)) {
  sleep(50);
}

for (const pid of pids) {
  if (!isAlive(pid)) continue;
  try {
    process.kill(pid, "SIGKILL");
  } catch {
    // Already exited.
  }
}

console.log(`stop-dev-daemon: stopped stale dev daemon(s): ${pids.join(", ")}`);
