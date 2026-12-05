import {execFileSync} from "node:child_process";
import {resolve, sep} from "node:path";

const repo = resolve(import.meta.dirname, "..");
const binPrefix = resolve(repo, "bin") + sep;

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

function stopWindowsDevDaemon() {
  const executable = resolve(repo, "bin", "dsh-work.exe");
  const output = execFileSync("powershell", ["-NoProfile", "-Command", String.raw`
    $ErrorActionPreference = 'Stop'
    $exe = $env:DSH_WORK_DEV_EXE
    Get-CimInstance Win32_Process -Filter "Name='dsh-work.exe'" |
      Where-Object { $_.ExecutablePath -eq $exe -and $_.CommandLine -match '(?:^|\s)--daemon(?:\s|$)' } |
      ForEach-Object {
        $p = Get-Process -Id $_.ProcessId -ErrorAction SilentlyContinue
        if ($p -and $p.Path -eq $exe) { '{0}:{1}' -f $p.Id, $p.StartTime.ToFileTimeUtc() }
      }
  `], {cwd: repo, encoding: "utf8", env: {...process.env, DSH_WORK_DEV_EXE: executable}});
  const owners = output.trim().split(/\s+/).filter(Boolean);
  if (owners.length === 0) return;
  if (owners.length !== 1 || !/^\d+:\d+$/.test(owners[0])) {
    throw new Error("Cannot identify a single Windows development daemon to stop.");
  }
  const cli = resolve(repo, "bin", "dsh-work-dev-cli.exe");
  execFileSync("go", ["build", "-trimpath", "-buildvcs=false", "-o", cli, "./cmd/dsh-work"], {cwd: repo, stdio: "inherit"});
  execFileSync(cli, ["stop", "--wait", `--dev-owner=${owners[0]}`], {cwd: repo, stdio: "inherit", timeout: 65_000});
  // The pipe and manager lock can be released just before Windows releases the image.
  const pid = Number(owners[0].split(":")[0]);
  const deadline = Date.now() + 5000;
  while (Date.now() < deadline && isAlive(pid)) sleep(50);
  if (isAlive(pid)) throw new Error(`Development daemon ${pid} has not exited; rebuild cancelled.`);
  console.log(`stop-dev-daemon: stopped Windows development daemon ${pid}`);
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

if (process.platform === "win32") {
  stopWindowsDevDaemon();
  process.exit(0);
}

const pids = listUnixDevDaemons();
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
