function Invoke-ReadOnlyCommand {
    param([string]$Program, [string[]]$Arguments, [int]$TimeoutSeconds = 6)
    $process = [Diagnostics.Process]::new()
    try {
        $process.StartInfo.FileName = (Get-Command $Program -CommandType Application -ErrorAction Stop | Select-Object -First 1).Source
        $process.StartInfo.UseShellExecute = $false
        $process.StartInfo.CreateNoWindow = $true
        $process.StartInfo.RedirectStandardOutput = $true
        $process.StartInfo.RedirectStandardError = $true
        foreach ($name in 'DOCKER_HOST','DOCKER_TLS_VERIFY','DOCKER_CERT_PATH','KUBECTL_PLUGINS_PATH') {
            $null = $process.StartInfo.Environment.Remove($name)
        }
        foreach ($name in 'HTTP_PROXY','HTTPS_PROXY','ALL_PROXY') { $process.StartInfo.Environment[$name] = 'http://127.0.0.1:1' }
        $process.StartInfo.Environment['NO_PROXY'] = '127.0.0.1,localhost,::1'
        foreach ($argument in $Arguments) { $process.StartInfo.ArgumentList.Add($argument) }
        $null = $process.Start()
        $stdout = $process.StandardOutput.ReadToEndAsync()
        $stderr = $process.StandardError.ReadToEndAsync()
        if (!$process.WaitForExit(1000 * $TimeoutSeconds)) {
            $process.Kill()
            return $null
        }
        $null = $stderr.GetAwaiter().GetResult()
        if ($process.ExitCode -eq 0) { return $stdout.GetAwaiter().GetResult().Trim() }
    } catch {
        return $null
    } finally { $process.Dispose() }
}

function Get-HostSnapshot {
    $result = [ordered]@{
        CFreeGiB=[math]::Round([IO.DriveInfo]::new('C').AvailableFreeSpace / 1GB,2)
        DFreeGiB=[math]::Round([IO.DriveInfo]::new('D').AvailableFreeSpace / 1GB,2)
        Vhdx=$null; VhdxBytes=$null; VhdxAttached=$false; VhdxOnExpectedDrive=$false
        DockerVersion=$null; EngineCpus=$null; WslMemoryGiB=$null; Ext4Writable=$false
        HostMemoryGiB=$null; HostCpuLoad=$null; HostCommitHeadroomGiB=$null
        LocalStackVersion=$null; LicenseActivated=$false; Persistence=$false; LocalStackLoopback=$false
        HistoricalNodesRunning=$null
    }
    $memory = Get-CimInstance -ClassName Win32_PerfFormattedData_PerfOS_Memory -OperationTimeoutSec 3 -ErrorAction SilentlyContinue
    if ($memory) {
        $result.HostMemoryGiB = $memory.AvailableMBytes/1024.0
        $result.HostCommitHeadroomGiB = ($memory.CommitLimit-$memory.CommittedBytes)/1GB
    }
    $cpu = Get-CimInstance -ClassName Win32_PerfFormattedData_PerfOS_Processor -Filter "Name='_Total'" -OperationTimeoutSec 3 -ErrorAction SilentlyContinue
    if ($cpu) { $result.HostCpuLoad = $cpu.PercentProcessorTime }

    $id = Invoke-ReadOnlyCommand 'docker.exe' @('context','inspect',$dockerContext,'--format','{{.Endpoints.docker.Host}}')
    if ($id -cne $dockerPipe) { return $result }
    $docker = @('--context',$dockerContext)
    $engine = Invoke-ReadOnlyCommand 'docker.exe' ($docker + @('info','--format','{{.ServerVersion}} {{.NCPU}}'))
    if ($engine -match '^(\S+) (\d+)$') {
        $result.DockerVersion = $Matches[1]
        $result.EngineCpus = [int]$Matches[2]
    }

    $settingsPath = Join-Path $env:APPDATA 'Docker\settings-store.json'
    try {
        $settings = Get-Content -LiteralPath $settingsPath -Raw | ConvertFrom-Json -AsHashtable
        $root = $settings['CustomWslDistroDir']
        if (!$root) { $root = $settings['DataFolder'] }
        if (!$root) { $root = Join-Path $env:LOCALAPPDATA 'Docker\wsl' }
        $root = [IO.Path]::GetFullPath($root).TrimEnd('\') + '\'
        $candidates = @(Get-Item -LiteralPath (Join-Path $root 'disk\docker_data.vhdx'),(Join-Path $root 'docker_data.vhdx') -ErrorAction SilentlyContinue)
        if ($candidates.Count -eq 1 -and !$candidates[0].PSIsContainer) {
            $image = $candidates[0]
            $result.Vhdx = $image.FullName
            $result.VhdxBytes = $image.Length
            $result.VhdxOnExpectedDrive = $image.FullName.StartsWith($expectedDataRoot,[StringComparison]::OrdinalIgnoreCase)
            try {
                $stream = [IO.File]::Open($image.FullName,[IO.FileMode]::Open,[IO.FileAccess]::Read,[IO.FileShare]::None)
                $stream.Dispose()
            } catch [IO.IOException] {
                $result.VhdxAttached = $_.Exception.HResult -eq -2147024864
            }
        }
    } catch {}

    if (!$result.DockerVersion) { return $result }
    $running = Invoke-ReadOnlyCommand 'docker.exe' ($docker + @('ps','--filter','label=io.x-k8s.kind.cluster',
        '--format','{{.Label "io.x-k8s.kind.cluster"}}|{{.Names}}'))
    if ($null -ne $running) {
        $result.HistoricalNodesRunning = @($running -split '\r?\n' | Where-Object {
            $name = ($_ -split '\|', 2)[0]
            $name -and ($name -in $history -or $name -notin $declared)
        })
    }
    $wsl = Invoke-ReadOnlyCommand 'wsl.exe' @('-d','docker-desktop','-u','root','--','cat','/proc/meminfo','/proc/mounts') 8
    if ($wsl -match 'MemAvailable:\s+(\d+)') { $result.WslMemoryGiB = [long]$Matches[1]/1MB }
    $result.Ext4Writable = $wsl -match ' /mnt/docker-desktop-disk ext4 rw(?:,| )'

    $mountText = Invoke-ReadOnlyCommand 'docker.exe' ($docker + @('inspect','--format','{{json .Mounts}}','localstack-main'))
    $mount = if ($mountText) {
        @($mountText | ConvertFrom-Json | Where-Object { $_.Destination -ceq '/var/lib/localstack' -and $_.Type -eq 'bind' -and $_.RW })
    }
    $persistence = Invoke-ReadOnlyCommand 'docker.exe' ($docker + @('inspect','--format',
        '{{range .Config.Env}}{{if eq . "PERSISTENCE=1"}}enabled{{end}}{{end}}','localstack-main'))
    $result.Persistence = $persistence -ceq 'enabled' -and @($mount).Count -eq 1 -and $mount.Source -ieq $expectedLocalStackState
    $published = Invoke-ReadOnlyCommand 'docker.exe' ($docker + @('port','localstack-main','4566/tcp'))
    $result.LocalStackLoopback = $published -ceq '127.0.0.1:4566'
    if ($result.LocalStackLoopback) {
        $info = Invoke-ReadOnlyCommand 'curl.exe' @('--disable','--fail','--silent','--noproxy','*','--max-time','4',"$hostEndpoint/_localstack/info")
        if ($info) {
            $runtime = $info | ConvertFrom-Json
            if ($runtime.edition -ceq 'pro' -and $runtime.is_license_activated -eq $true) {
                $result.LocalStackVersion = $runtime.version
                $result.LicenseActivated = $true
            }
        }
    }
    $result
}
