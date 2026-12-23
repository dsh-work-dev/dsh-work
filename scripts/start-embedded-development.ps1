param([switch]$Runner,[switch]$PrepareOnly,[switch]$BuildOnly,[ValidateSet('1','2')][string]$UiInstance='1',[string]$Runtime='', [string]$CefExecutable='')
$ErrorActionPreference='Stop'
if($Runner -and ($PrepareOnly -or $BuildOnly -or $UiInstance -ne '1')){throw 'Runner mode owns both UI instances; do not combine it with PrepareOnly, BuildOnly or UiInstance 2.'}
if ($Runner -and $CefExecutable) { throw 'Runner mode rebuilds its own native broker. Use -CefExecutable with the ordinary development session.' }
$repo=Split-Path -Parent $PSScriptRoot
$bin=Join-Path $repo 'bin'
New-Item -ItemType Directory -Path $bin -Force|Out-Null
$environmentNames=@('DSH_WORK_EMBEDDED_POWERSHELL','GOFLAGS','DSH_WORK_EXECUTABLE','DSH_WORK_EMBEDDED_CHECKPOINT','DSH_WORK_EMBEDDED_ROOT','DSH_WORK_EMBEDDED_UI_INSTANCE','DSH_WORK_CEF_EXECUTABLE','DSH_WORK_WEBVIEW_DEBUG_PORT')
$savedEnvironment=@{}
foreach($name in $environmentNames){$savedEnvironment[$name]=[Environment]::GetEnvironmentVariable($name,'Process')}
Push-Location $repo
try {
 # Normalize only flags emitted by earlier versions of this exact candidate.
 # The pure helper inspects effective go env (including GOENV fallback), never
 # edits persistent settings, and refuses unrelated modfiles.
 $flagResult=node (Join-Path $PSScriptRoot 'embedded-go-flags.mjs') (Join-Path $bin 'embedded.mod')
 if($LASTEXITCODE -ne 0){throw 'Candidate GOFLAGS preflight failed; no development process was started.'}
 $flagState=$flagResult | ConvertFrom-Json
 $env:GOFLAGS=$flagState.flags
 Write-Host "[embedded] GOFLAGS source: $($flagState.source); removed historical candidate flags: $($flagState.removed); GOENV: $($flagState.goenv)"
 Write-Host "[embedded] Go: $((Get-Command go).Source); Wails: $((Get-Command wails3).Source)"
 if($PrepareOnly){Write-Host 'Candidate GOFLAGS and toolchain preflight complete.';return}
 node (Join-Path $PSScriptRoot 'verify-node.mjs')
 if($LASTEXITCODE -ne 0){throw 'Node/npm preflight failed. Select Node ^24.22.3 || >=26.13.1 in this ordinary terminal before starting the candidate.'}
 $cef = if ($CefExecutable) { $CefExecutable } else { Join-Path $bin 'windows-cef-build/Release/dsh_cef_broker.exe' }
 if (!$Runner) {
  if (!(Test-Path -LiteralPath $cef -PathType Leaf)) { throw "Build the approved native broker first with scripts/build-windows-cef.ps1: $cef" }
  $cef = (Resolve-Path -LiteralPath $cef).Path
 }
 if(!$Runtime){$Runtime=Join-Path $repo 'tools/dsh/run-dsh.cmd'}
 $env:DSH_WORK_EXECUTABLE=(Resolve-Path -LiteralPath $Runtime).Path
 $env:DSH_WORK_EMBEDDED_CHECKPOINT='1'
 $env:DSH_WORK_EMBEDDED_ROOT=Join-Path $bin 'embedded-ui-state'
 $env:DSH_WORK_EMBEDDED_UI_INSTANCE=$UiInstance
 $env:DSH_WORK_CEF_EXECUTABLE=$cef
 $env:DSH_WORK_WEBVIEW_DEBUG_PORT=if($UiInstance -eq '1'){'9333'}else{'9343'}
 if($Runner){
  # Preserve the actual ordinary-terminal interpreter, including its own policy.
  $env:DSH_WORK_EMBEDDED_POWERSHELL=(Get-Process -Id $PID).Path
  Write-Host "[embedded] Runner PowerShell: $env:DSH_WORK_EMBEDDED_POWERSHELL; effective policy: $(Get-ExecutionPolicy)"
  $runnerExecutable=Join-Path $bin 'embedded-dev-runner.exe'
  go build -o $runnerExecutable ./cmd/embedded-dev-runner
  if($LASTEXITCODE -ne 0){throw "Runner build failed (exit $LASTEXITCODE)"}
  & $runnerExecutable serve
  if($LASTEXITCODE -ne 0){throw "Development runner exited with a diagnostic failure (exit $LASTEXITCODE); see bin/embedded-dev-runner/runner.log"}
  return
 }
 if($BuildOnly){
  wails3 task build DEV=true
  if($LASTEXITCODE -ne 0){throw "Candidate build failed (exit $LASTEXITCODE)"}
  Write-Host 'Candidate build completed; no UI was started.'
  return
 }
 if($UiInstance -eq '1'){
  Write-Host 'Starting real DSH Work candidate; keep this ordinary terminal open.'
  wails3 task dev
  if($LASTEXITCODE -ne 0){throw "Wails development loop failed (exit $LASTEXITCODE)"}
 } else {
  $exe=Join-Path $bin 'dsh-work.exe'
  if(!(Test-Path -LiteralPath $exe)){throw 'Start UI 1 and wait for its dev build first'}
  & $exe
  if($LASTEXITCODE -ne 0){throw "Candidate UI exited unsuccessfully (exit $LASTEXITCODE)"}
 }
}finally{
 foreach($name in $environmentNames){[Environment]::SetEnvironmentVariable($name,$savedEnvironment[$name],'Process')}
 Pop-Location
}
