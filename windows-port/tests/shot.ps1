# Capture the whole primary screen to a PNG file (pass the output path as $args[0]).
param([string]$Out = "$env:TEMP\shot.png")
Add-Type -AssemblyName System.Windows.Forms,System.Drawing
$b = [System.Windows.Forms.Screen]::PrimaryScreen.Bounds
$bmp = New-Object Drawing.Bitmap $b.Width, $b.Height
$g = [Drawing.Graphics]::FromImage($bmp)
$g.CopyFromScreen($b.Location, [Drawing.Point]::Empty, $b.Size)
$bmp.Save($Out)
Write-Output "$($b.Width)x$($b.Height)"
