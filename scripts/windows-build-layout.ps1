function Resolve-WindowsEdition {
    param([string]$Edition)

    if ($Edition -eq 'base' -or $Edition -eq 'lite') {
        return 'base'
    }
    if ($Edition -eq 'full') {
        return 'full'
    }
    throw "Unsupported Windows edition '$Edition'; expected 'full' or 'base' (or legacy alias 'lite')."
}

function Get-WindowsBuildLayout {
    param([string]$Arch, [string]$Edition)

    $normalized = Resolve-WindowsEdition -Edition $Edition
    if ($normalized -eq 'base') {
        return @{ Directory = "bin/windows-$Arch-base"; InstallerSuffix = '-base'; Edition = 'base' }
    }
    # Preserve the Full paths used by CI, the feed and the CEF qualification.
    return @{ Directory = 'bin'; InstallerSuffix = ''; Edition = 'full' }
}
