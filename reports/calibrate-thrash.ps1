param(
    [int]$ProcessId,
    [int]$Seconds = 60,
    [string]$Output = (Join-Path (Get-Location) 'thrash-calibration.csv')
)

# This deliberately observes a running llama-server. It does not flush caches,
# reboot Windows, change process priority, or stop a model.
$ErrorActionPreference = 'Stop'

if (-not $ProcessId) {
    $candidate = Get-Process -Name 'llama-server' -ErrorAction SilentlyContinue | Select-Object -First 1
    if (-not $candidate) { throw 'Pass -ProcessId for a running llama-server.' }
    $ProcessId = $candidate.Id
}
if ($Seconds -lt 2) { throw '-Seconds must be at least 2.' }

if (-not ('Packstring.ThrashCounters' -as [type])) {
    Add-Type @'
using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.Runtime.InteropServices;

namespace Packstring {
public static class ThrashCounters {
    [StructLayout(LayoutKind.Sequential)]
    struct IO_COUNTERS {
        public ulong ReadOperationCount, WriteOperationCount, OtherOperationCount;
        public ulong ReadTransferCount, WriteTransferCount, OtherTransferCount;
    }

    [DllImport("kernel32.dll", SetLastError=true)]
    static extern IntPtr OpenProcess(uint access, bool inherit, uint pid);
    [DllImport("kernel32.dll", SetLastError=true)]
    static extern bool GetProcessIoCounters(IntPtr process, out IO_COUNTERS counters);
    [DllImport("kernel32.dll")]
    static extern bool CloseHandle(IntPtr handle);
    [DllImport("ntdll.dll")]
    static extern uint NtQuerySystemInformation(uint infoClass, IntPtr buffer, uint length, out uint returned);

    const uint QueryLimitedInformation = 0x1000;
    const uint SystemProcessInformation = 5;
    const uint LengthMismatch = 0xC0000004;

    public static ulong ReadBytes(int pid) {
        IntPtr process = OpenProcess(QueryLimitedInformation, false, (uint)pid);
        if (process == IntPtr.Zero) throw new System.ComponentModel.Win32Exception();
        try {
            IO_COUNTERS counters;
            if (!GetProcessIoCounters(process, out counters)) throw new System.ComponentModel.Win32Exception();
            return counters.ReadTransferCount;
        } finally { CloseHandle(process); }
    }

    public static ulong HardFaults(int pid) {
        if (IntPtr.Size != 8) throw new PlatformNotSupportedException("The calibration script needs 64-bit Windows.");
        uint size = 256 * 1024;
        for (int attempt = 0; attempt < 6; attempt++) {
            IntPtr buffer = Marshal.AllocHGlobal((int)size);
            try {
                uint returned;
                uint status = NtQuerySystemInformation(SystemProcessInformation, buffer, size, out returned);
                if (status == 0) {
                    int offset = 0;
                    while (true) {
                        uint next = (uint)Marshal.ReadInt32(buffer, offset);
                        uint faults = (uint)Marshal.ReadInt32(buffer, offset + 16);
                        ulong foundPid = (ulong)Marshal.ReadInt64(buffer, offset + 80);
                        if (foundPid == (ulong)pid) return faults;
                        if (next == 0) break;
                        offset += checked((int)next);
                        if (offset < 0 || offset >= returned) throw new InvalidOperationException("Invalid process information buffer.");
                    }
                    throw new InvalidOperationException("The process disappeared while it was sampled.");
                }
                if (status != LengthMismatch) Marshal.ThrowExceptionForHR(unchecked((int)status));
                size = returned > size ? returned + 64 * 1024u : size * 2;
            } finally { Marshal.FreeHGlobal(buffer); }
        }
        throw new InvalidOperationException("Windows process information buffer did not settle.");
    }
}
}
'@
}

function Get-Percentile([double[]]$Values, [double]$Percent) {
    if (-not $Values -or $Values.Count -eq 0) { return 0 }
    $sorted = @($Values | Sort-Object)
    $position = ($sorted.Count - 1) * $Percent
    $lower = [math]::Floor($position)
    $upper = [math]::Ceiling($position)
    if ($lower -eq $upper) { return [double]$sorted[$lower] }
    return [double]$sorted[$lower] + ([double]$sorted[$upper] - [double]$sorted[$lower]) * ($position - $lower)
}

$rows = [System.Collections.Generic.List[object]]::new()
$previous = $null
for ($i = 0; $i -lt $Seconds; $i++) {
    $now = Get-Date
    try {
        $read = [Packstring.ThrashCounters]::ReadBytes($ProcessId)
        $faults = [Packstring.ThrashCounters]::HardFaults($ProcessId)
        $systemWide = $false
    } catch {
        # The same fallback used by the Go sampler: this is system-wide, not a
        # per-process hard-fault count, and is labelled so it cannot be misread.
        $read = [Packstring.ThrashCounters]::ReadBytes($ProcessId)
        $faults = [double](Get-Counter '\Memory\Pages Input/sec').CounterSamples[0].CookedValue
        $systemWide = $true
    }
    $readRate = $null
    $faultRate = $null
    if ($previous) {
        $secondsElapsed = [math]::Max(($now - $previous.Time).TotalSeconds, 0.001)
        $readRate = ([double]$read - [double]$previous.ReadBytes) / $secondsElapsed
        if ($systemWide) {
            $faultRate = [double]$faults
        } elseif (-not $previous.SystemWide) {
            $faultRate = ([double]$faults - [double]$previous.HardFaults) / $secondsElapsed
        } else {
            # Switched from the system-wide rate to a per-process cumulative
            # count: there is no previous count to subtract, so skip this row.
            $faultRate = $null
        }
        if ($readRate -ge 0 -and $faultRate -ge 0) {
            $rows.Add([pscustomobject]@{ Timestamp = $now.ToUniversalTime().ToString('o'); ReadBytes = $read; HardFaults = $faults; ReadBytesPerSecond = $readRate; HardFaultsPerSecond = $faultRate; HardFaultsSystemWide = $systemWide })
        }
    }
    $previous = [pscustomobject]@{ Time = $now; ReadBytes = $read; HardFaults = $faults; SystemWide = $systemWide }
    if ($i -lt $Seconds - 1) { Start-Sleep -Seconds 1 }
}

$rows | Export-Csv -NoTypeInformation -Encoding UTF8 -Path $Output
$readRates = @($rows | ForEach-Object { [double]$_.ReadBytesPerSecond })
$faultRates = @($rows | ForEach-Object { [double]$_.HardFaultsPerSecond })
$summaryPath = [IO.Path]::ChangeExtension($Output, '.summary.txt')
@(
    "ProcessId=$ProcessId"
    "Samples=$($rows.Count)"
    "Read bytes/sec: min=$([math]::Round(($readRates | Measure-Object -Minimum).Minimum, 2)) median=$([math]::Round((Get-Percentile $readRates 0.50), 2)) p95=$([math]::Round((Get-Percentile $readRates 0.95), 2))"
    "Hard faults/sec: min=$([math]::Round(($faultRates | Measure-Object -Minimum).Minimum, 2)) median=$([math]::Round((Get-Percentile $faultRates 0.50), 2)) p95=$([math]::Round((Get-Percentile $faultRates 0.95), 2))"
    "System-wide fallback samples=$(@($rows | Where-Object HardFaultsSystemWide).Count)"
) | Set-Content -Encoding UTF8 -Path $summaryPath
Write-Host "Wrote $Output and $summaryPath"
