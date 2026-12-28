# Type a single line of text into the focused window followed by Enter.
param([Parameter(Mandatory=$true)][string]$Text)
$ws = New-Object -ComObject WScript.Shell
$ws.SendKeys($Text)
$ws.SendKeys('{ENTER}')
