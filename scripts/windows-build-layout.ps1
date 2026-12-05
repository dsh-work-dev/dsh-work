function Get-WindowsBuildLayout {
    param([string]$Arch, [string]$Edition)

    if ($Edition -eq 'lite') {
        return @{ Directory = "bin/windows-$Arch-lite"; InstallerSuffix = '-lite' }
    }
    # Preserve the Full paths used by CI, the feed and the CEF qualification.
    return @{ Directory = 'bin'; InstallerSuffix = '' }
}
