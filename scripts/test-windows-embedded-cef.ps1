[CmdletBinding()]
param([string]$PublicationDirectory = 'bin/embedded-cef')

$ErrorActionPreference = 'Stop'
$root = (Resolve-Path -LiteralPath (Join-Path $PSScriptRoot '..')).Path
$saved = @{}
Push-Location $root
try {
    $broker = (Resolve-Path -LiteralPath (Join-Path $PublicationDirectory 'dsh_cef_broker.exe')).Path
    $null = Resolve-Path -LiteralPath (Join-Path $PublicationDirectory 'publication.json')
    $deps = (New-Item -ItemType Directory -Path 'bin/windows-cef-test-deps' -Force).FullName
    $locks = 'internal/automation/assets/browser/package.json', 'internal/automation/assets/browser/package-lock.json'
    Copy-Item -LiteralPath $locks -Destination $deps
    & npm ci --ignore-scripts --no-audit --no-fund --prefix $deps
    if ($LASTEXITCODE -ne 0) { throw 'Locked browser test dependencies could not be prepared' }

    $picker = Join-Path $root 'internal/embeddedbrowser/testdata/file-picker-uia.ps1'
    $environment = @{
        DSH_WORK_CEF_TEST_EXECUTABLE = $broker
        DSH_WORK_BROWSER_TEST_DEPENDENCIES = $deps
        DSH_WORK_PICKER_UIA_SCRIPT = $picker
        DSH_WORK_ARTIFACT_PICKER_SCRIPT = $picker
    }
    foreach ($key in $environment.Keys) {
        $saved[$key] = [Environment]::GetEnvironmentVariable($key, 'Process')
        [Environment]::SetEnvironmentVariable($key, $environment[$key], 'Process')
    }
    $tests = '^Test(Live(WindowsUnderlayKeepsFramesAndRetiresInput|ManagedTargetRequiresVerifiedPresent|WindowsFilePickerBoundary|ArtifactProductSelection|ManagedPopupPendingDispatch|ManagedMCPFrameDialogDownloadPolicy|PrivateCEFAndLockedMCP|OSJoinUncertaintyKeepsPage)|Approved(AttachmentURLRequest|DownloadRedirectAndBackpressure)Native)$'
    & go test -count=1 -v -timeout=8m ./internal/embeddedbrowser -run $tests
    if ($LASTEXITCODE -ne 0) { throw 'Windows native product CEF tests failed' }
}
finally {
    foreach ($key in $saved.Keys) {
        [Environment]::SetEnvironmentVariable($key, $saved[$key], 'Process')
    }
    Pop-Location
}
