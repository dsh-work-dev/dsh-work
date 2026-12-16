# Run on a Windows x64 desktop. Every input is scoped to a fresh offscreen
# witness. The scripted Agent adapter never connects to a model provider.
[CmdletBinding()]
param(
    [int]$Port = 19871,
    [ValidateSet('All', 'Controls', 'Agents')]
    [string]$Suite = 'All',
    [switch]$UseBuiltFrontend,
    [switch]$UseBuiltAnimator,
    [switch]$HostedWitness
)

$ErrorActionPreference = 'Stop'
$root = (Resolve-Path -LiteralPath (Join-Path $PSScriptRoot '..')).Path
$saved = @{}
foreach ($key in 'DSH_WORK_CUA_TEST_ROOT','DSH_WORK_CUA_TEST_DEPENDENCIES','DSH_WORK_CONTROL_EVIDENCE','DSH_WORK_WEBVIEW_DEBUG_PORT','DSH_WORK_CUA_TEST_DRIVER') {
    $saved[$key] = [Environment]::GetEnvironmentVariable($key, 'Process')
}
function Check-Exit([string]$Step) {
    if ($LASTEXITCODE -ne 0) { throw "$Step failed (exit $LASTEXITCODE)" }
}
$account = $null
$credential = $null
Push-Location $root
try {
    $env:DSH_WORK_WEBVIEW_DEBUG_PORT = "$Port"
    if (!$UseBuiltFrontend) {
        wails3 task frontend:build
        Check-Exit 'Build control WebView'
    }
    if (!(Test-Path -LiteralPath 'frontend/dist/computer-control.html')) { throw 'Missing control WebView' }
    $cases = @()
    if ($Suite -ne 'Agents') {
        $cases += 'PreviewNativeLifecycle','ComputerControlsCDP'
    }
    if ($Suite -ne 'Controls') {
        $official = if ($HostedWitness) { 'OfficialComputerViewsUIA' } else { 'OfficialComputerViews' }
        $cases += $official,'AUVComputerViews','LiveOwnedAuvToolPath'
        if (Get-Process -Name 'e71-witness' -ErrorAction SilentlyContinue) { throw 'Another witness is already running.' }
        $pin = (Get-Content -Raw tools/dsh/package.json | ConvertFrom-Json).dependencies.'@deepseek-ai/dsh'
        $installed = 'tools/dsh/node_modules/@deepseek-ai/dsh/package.json'
        if (!(Test-Path 'tools/dsh/node_modules/@deepseek-ai/dsh/lib/bin.js') -or
            !(Test-Path $installed) -or (Get-Content -Raw $installed | ConvertFrom-Json).version -ne $pin) {
            npm ci --prefix tools/dsh --ignore-scripts --no-audit --no-fund
            Check-Exit 'Install pinned DSH'
        }
        Write-Host "Computer Agent runtime: DSH $pin"
        $deps = (New-Item -ItemType Directory -Path 'bin/e71-auv-runtime' -Force).FullName
        Copy-Item -Path 'internal/automation/assets/computer-auv/package*.json' -Destination $deps
        npm ci --prefix $deps --ignore-scripts --no-audit --no-fund
        Check-Exit 'Install locked AUV runtime'
        $env:DSH_WORK_CUA_TEST_DEPENDENCIES = $deps
        $env:DSH_WORK_CUA_TEST_DRIVER = $null

        if (!$UseBuiltAnimator) {
            node scripts/build-animator.mjs
            Check-Exit 'Build the native animator'
        }
        if (!(Test-Path -LiteralPath 'bin/animator/dsh-cua-animator.exe')) { throw 'Missing Work animator' }
        go build -ldflags '-H=windowsgui' -o bin/e71-witness.exe ./internal/automation/testdata/owned-window
        Check-Exit 'Build the witness'
    }
    # Resolve the sibling animator exactly like the packaged executable.
    go test -c -o bin/e71-views.test.exe ./internal/desktopapp
    Check-Exit 'Compile the live tests'
    $out = Join-Path $root ('bin/computer-views/' + [guid]::NewGuid().ToString('N'))
    Write-Host "Evidence: $out"
    $failures = @()
    if ($HostedWitness) {
        # GitHub runs the shell as an administrator. Work rejects elevated
        # targets, so only the witness runs as a short-lived desktop user.
        if ($env:GITHUB_ACTIONS -ne 'true' -or $env:RUNNER_KIND -ne 'github-hosted' -or $Suite -eq 'Controls') {
            throw 'Hosted witness requires a disposable GitHub-hosted runner and live tests'
        }
        $name = 'e71-' + [guid]::NewGuid().ToString('N').Substring(0,12)
        $password = ConvertTo-SecureString ('Aa1!' + [guid]::NewGuid().ToString('N')) -AsPlainText -Force
        $account = New-LocalUser -Name $name -Password $password -AccountExpires (Get-Date).AddHours(1)
        $users = Get-LocalGroup -SID 'S-1-5-32-545'
        if (!(Get-LocalGroupMember -Group $users | Where-Object { $_.SID -eq $account.SID })) {
            Add-LocalGroupMember -Group $users -Member $account
        }
        $credential = [PSCredential]::new("$env:COMPUTERNAME\$name", $password)
        icacls.exe bin/e71-witness.exe /grant "*$($account.SID):(RX)"
        if ($LASTEXITCODE -ne 0) { throw 'Cannot grant read access to witness' }
    }
    foreach ($case in $cases) {
        $dir = (New-Item -ItemType Directory -Path (Join-Path $out $case)).FullName
        $env:DSH_WORK_CUA_TEST_ROOT = $dir
        $env:DSH_WORK_CONTROL_EVIDENCE = Join-Path $dir 'ui'
        $log = Join-Path $dir 'test.log'
        $fixture = $null
        try {
            if ($case -in $official,'AUVComputerViews','LiveOwnedAuvToolPath') {
                $fixture = & ./internal/automation/testdata/owned-window/start.ps1 -Directory $dir -WitnessCredential $credential
            }
            if ($case -eq 'PreviewNativeLifecycle') {
                go test -count=1 -v -timeout=60s ./internal/computerpreview -run '^TestPreviewNativeLifecycle$' 2>&1 | Tee-Object -FilePath $log
                Check-Exit $case
            } elseif ($case -eq 'LiveOwnedAuvToolPath') {
                go test -count=1 -v -timeout=2m ./internal/automation -run '^TestLiveOwnedAuvToolPath$' 2>&1 | Tee-Object -FilePath $log
                Check-Exit $case
            } else {
                Push-Location internal/desktopapp
                try {
                    & ../../bin/e71-views.test.exe "-test.run=^Test$case$" '-test.v' '-test.timeout=120s' 2>&1 | Tee-Object -FilePath $log
                    Check-Exit $case
                } finally { Pop-Location }
            }
            if ($HostedWitness -and $case -eq 'OfficialComputerViewsUIA' -and
                (Select-String -LiteralPath $log -SimpleMatch 'screenshot unavailable 0x80070057' -Quiet)) {
                Write-Host '::warning::Official CUA screenshot unavailable (0x80070057). Hosted input used UI Automation. Verify screenshots on a Windows desktop.'
            }
            if (!(Select-String -LiteralPath $log -SimpleMatch "--- PASS: Test$case (" -Quiet)) {
                throw "$case did not run to completion"
            }
        } catch {
            $failures += $case
            Write-Warning "${case}: $($_.Exception.Message)"
            Add-Content -LiteralPath $log -Value $_.Exception.Message
        } finally {
            if ($fixture) {
                [IO.File]::WriteAllText((Join-Path $dir 'close'), '')
                $running = Get-Process -Id $fixture -ErrorAction SilentlyContinue
                if ($running -and !$running.WaitForExit(5000)) { throw "Witness did not close: $fixture" }
            }
        }
    }
    if ($failures.Count) { throw "Computer checks failed: $($failures -join ', ')" }
} finally {
    foreach ($key in $saved.Keys) { [Environment]::SetEnvironmentVariable($key, $saved[$key], 'Process') }
    Pop-Location
    if ($account) { Remove-LocalUser -InputObject $account }
}
