package main

import (
	"errors"
	"strings"
)

// wakeScript switches on what Windows needs to be woken by a "magic packet": it turns Fast Startup off (a PC that is shut
// down with it on is really hibernating, and most network cards don't listen then), and for each real network card that is
// connected it turns on "Wake on Magic Packet" and permission to wake the PC. One line per card: ON|name or OFF|name|why.
const wakeScript = safeModules + `
$ErrorActionPreference = 'Stop'
try { Set-ItemProperty -Path 'HKLM:\SYSTEM\CurrentControlSet\Control\Session Manager\Power' -Name HiberbootEnabled -Value 0; 'FAST|off' } catch { 'FAST|failed' }
$cards = Get-NetAdapter -Physical | Where-Object { $_.Status -eq 'Up' }
foreach ($c in $cards) {
  $n = $c.Name
  try {
    Set-NetAdapterPowerManagement -Name $n -WakeOnMagicPacket Enabled
    try { Set-NetAdapterAdvancedProperty -Name $n -DisplayName 'Wake on Magic Packet' -DisplayValue 'Enabled' } catch {}
    try { powercfg /deviceenablewake "$($c.InterfaceDescription)" | Out-Null } catch {}
    if ((Get-NetAdapterPowerManagement -Name $n).WakeOnMagicPacket -eq 'Enabled') { "ON|$n" } else { "OFF|$n|the driver did not accept it" }
  } catch {
    "OFF|$n|" + $_.Exception.Message.Split([Environment]::NewLine)[0]
  }
}
if (-not $cards) { 'NONE' }
`

// prepareWake runs wakeScript (needs administrator rights) and turns its answer into a short report for the user.
func prepareWake() (string, error) {
	out, err := output("powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", wakeScript)
	if err != nil && strings.TrimSpace(out) == "" {
		return "", errors.New("Could not change the network settings. Run FullControl as administrator and try again.")
	}
	return wakeReport(out), nil
}
