param(
    [Parameter(Mandatory)][string]$Directory,
    [PSCredential]$WitnessCredential
)

$ErrorActionPreference = 'Stop'
$exe = Join-Path $PSScriptRoot '../../../../bin/e71-witness.exe'
if (!(Test-Path -LiteralPath $exe)) {
    throw 'Build first: go build -o bin/e71-witness.exe ./internal/automation/testdata/owned-window'
}
$folder = [IO.Directory]::CreateDirectory($ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($Directory)).FullName
$state = Join-Path $folder 'state.json'
if ((Test-Path -LiteralPath $state) -or (Test-Path -LiteralPath (Join-Path $folder 'close'))) {
    throw "Use a fresh directory: $folder"
}
$options = @{}
if ($WitnessCredential) {
    # The isolated desktop user writes only the fixture's own state.
    $principal = $WitnessCredential.UserName
    icacls.exe $folder /grant "${principal}:(OI)(CI)M" | Out-Null
    if ($LASTEXITCODE -ne 0) { throw 'Cannot grant access to witness state' }
    $options.Credential = $WitnessCredential
    $options.WorkingDirectory = $folder
}
$process = Start-Process @options -FilePath $exe -ArgumentList ('"' + $folder.TrimEnd('\') + '"') -WindowStyle Hidden -PassThru
for ($i = 0; $i -lt 200; $i++) {
    if ($process.HasExited) { throw "Fixture exited with code $($process.ExitCode)" }
    if (Test-Path -LiteralPath $state) {
        $snapshot = Get-Content -LiteralPath $state -Raw | ConvertFrom-Json
        if ($snapshot.pid -eq $process.Id) {
            return $process.Id
        }
    }
    Start-Sleep -Milliseconds 100
}
[IO.File]::WriteAllText((Join-Path $folder 'close'), '')
throw "Fixture did not become ready in $folder"
