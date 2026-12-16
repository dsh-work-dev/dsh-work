// Build the pinned native helper without changing the fixture or the user's DSH.
// Development builds can run offline with the existing static whale fallback.
import {execFileSync} from 'node:child_process';
import {copyFileSync, cpSync, existsSync, mkdirSync, mkdtempSync, readFileSync, readdirSync, rmSync, writeFileSync} from 'node:fs';
import {tmpdir} from 'node:os';
import {join, resolve} from 'node:path';
import {parseArgs} from 'node:util';
import {brand} from '../native/animator/brand.mjs';

const {values} = parseArgs({options: {
  arch: {type: 'string', default: process.arch},
  'output-dir': {type: 'string', default: 'bin'},
  optional: {type: 'boolean'},
}});
const win = process.platform === 'win32';
if (!win && process.platform !== 'darwin') process.exit(0);
const arch = values.arch === 'amd64' ? 'x64' : values.arch;
if (!['arm64', 'x64'].includes(arch)) throw Error('Unsupported animator architecture: ' + arch);
const repo = resolve(import.meta.dirname, '..');
const source = join(repo, 'tools/dsh/node_modules/@deepseek-ai/dsh-cua-animations');
const directory = resolve(values['output-dir']);
const target = win ? join(directory, 'animator') : directory;
const work = mkdtempSync(join(tmpdir(), 'dsh-work-animator-'));
const root = join(work, 'native');
const scratch = join(work, 'scratch');
const output = join(work, 'output');
const run = (file, args) => execFileSync(file, args, {cwd: root, stdio: 'inherit'});

function windows() {
  // Official net48 project needs C# 14. Also accept SDK 9 with the already
  // installed Roslyn 5 compiler; don't install a second SDK on developer PCs.
  const compiler = [];
  if (parseInt(execFileSync('dotnet', ['--version'], {encoding:'utf8'})) < 10) {
    const location = execFileSync('dotnet', ['nuget', 'locals', 'global-packages', '--list'], {encoding:'utf8'});
    const path = join(location.slice(location.indexOf(':') + 1).trim(), 'microsoft.net.compilers.toolset/5.0.0/tasks/net472');
    if (!existsSync(join(path, 'csc.exe'))) throw Error('Install the .NET 10 SDK to build the Work animator.');
    compiler.push('-p:CscToolPath=' + path, '-p:CscToolExe=csc.exe', '-p:UseSharedCompilation=false');
  }
  run('dotnet', ['publish', 'windows/animator/CuaAnimator.csproj', '--configuration', 'Release',
    '-p:PlatformTarget=' + arch, '-p:RuntimeIdentifier=', '--output', output, '-p:EnableWindowsTargeting=true',
    '-p:RestoreLockedMode=true', '-p:AnimatorBuildRoot=' + scratch + '/', ...compiler]);
}

function mac() {
  run('/usr/bin/xcrun', ['swift', 'build', '--package-path', root, '--scratch-path', scratch, '--configuration', 'release',
    '--product', 'dsh-cua-animator', '--arch', arch === 'x64' ? 'x86_64' : 'arm64']);
  copyFileSync(join(scratch, 'release/dsh-cua-animator'), join(output, 'dsh-cua-animator'));
  const shader = name => readFileSync(join(root, 'window-border', name), 'utf8');
  writeFileSync(join(output, 'WindowBorder.metal'), shader('Border.metal').replace('#include "BorderColor.h"', () => shader('BorderColor.h')));
}

try {
  if (!existsSync(join(source, 'package.json'))) throw Error('Run npm ci --prefix tools/dsh --ignore-scripts first.');
  const {version} = JSON.parse(readFileSync(join(source, 'package.json'), 'utf8'));
  if (version !== '0.3.0-rc.3') throw Error('Review Work animator patches before updating to DSH ' + version);
  cpSync(join(source, 'native'), root, {recursive:true});
  brand(root);
  mkdirSync(output);
  if (win) windows(); else mac();
  copyFileSync(join(source, 'LICENSE'), join(output, 'dsh-cua-animations.LICENSE'));
  mkdirSync(target, {recursive:true});
  for (const name of readdirSync(output)) {
    if (!name.endsWith('.pdb')) copyFileSync(join(output, name), join(target, name));
  }
  console.log('Work animator built in ' + target);
} catch (error) {
  if (!values.optional) throw error;
  console.warn('Native animation unavailable; static pointer remains available:', error.message);
} finally {
  rmSync(work, {recursive:true, force:true});
}
