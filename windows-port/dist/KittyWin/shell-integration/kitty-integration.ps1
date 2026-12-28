# KittyWin shell integration for PowerShell (OSC 133 prompt marks + OSC 7 cwd)
#
# Load it from your PowerShell profile:
#     . "$env:KITTY_INSTALLATION_DIR\shell-integration\kitty-integration.ps1"
# or run in a session:
#     . .\shell-integration\kitty-integration.ps1
#
# It lets KittyWin track commands (jump to previous/next prompt with
# Ctrl+Shift+Z / Ctrl+Shift+X) and keeps new tabs in the current directory.

if ($env:TERM_PROGRAM -ne 'kitty') { return }

$script:KittyWinOrigPrompt = $function:prompt
$script:KittyWinBusy = $false

function global:__kittywin_escape([string]$s) { $s.Replace('\', '/') }

function global:prompt {
    $last = if ($null -ne $global:LASTEXITCODE) { $global:LASTEXITCODE } else { 0 }
    if ($script:KittyWinBusy) {
        # report the finished command and its exit status
        [Console]::Write("$([char]27)]133;D;$last$([char]7)")
        $script:KittyWinBusy = $false
        $global:LASTEXITCODE = 0
    }
    # working directory
    try {
        $cwd = (Get-Location).ProviderPath
        if ($cwd) {
            [Console]::Write("$([char]27)]7;file://$env:COMPUTERNAME/$(__kittywin_escape $cwd)$([char]7)")
        }
    } catch { }
    # prompt start
    [Console]::Write("$([char]27)]133;A$([char]7)")
    $result = & $script:KittyWinOrigPrompt
    return $result
}

# Mark the moment a command is accepted so it can be found in the scrollback.
if (Get-Command Set-PSReadLineKeyHandler -ErrorAction SilentlyContinue) {
    Set-PSReadLineKeyHandler -Key Enter -ScriptBlock {
        $line = $null; $cursor = $null
        [Microsoft.PowerShell.PSConsoleReadLine]::GetBufferState([ref]$line, [ref]$cursor)
        if ($line) {
            [Console]::Write("$([char]27)]133;C$([char]7)")
            $script:KittyWinBusy = $true
        }
        [Microsoft.PowerShell.PSConsoleReadLine]::AcceptLine()
    }
}
