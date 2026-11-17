[CmdletBinding()]
param(
    [string]$Distribution = 'Ubuntu',
    [string]$Bastion = 'rig.zhuanos.com',
    [string]$Target = 'work@192.168.24.143',
    [switch]$CheckOnly,
    [switch]$Reconnect
)

$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [Text.UTF8Encoding]::new($false)
$OutputEncoding = [Text.UTF8Encoding]::new($false)
if ($Bastion -notmatch '^[A-Za-z0-9_.-]+$' -or $Target -notmatch '^[A-Za-z0-9_.-]+@[A-Za-z0-9_.-]+$') {
    throw '堡垒机或目标服务器格式不正确。'
}
$probeFile = Join-Path $PSScriptRoot 'weknora-ssh-check.py'
$probeLinuxPath = & wsl.exe -d $Distribution -- wslpath -u ($probeFile.Replace('\', '/'))
if ($LASTEXITCODE -ne 0) { throw '无法定位 WSL 中的连接检查脚本。' }
$probeLinuxPath = ($probeLinuxPath -join "`n").Trim()

function Get-ConnectionState([switch]$InspectOnly) {
    $probeArgs = @('-d', $Distribution, '--', 'python3', $probeLinuxPath, '--bastion', $Bastion, '--target', $Target)
    if ($InspectOnly) { $probeArgs += '--inspect-only' }
    $output = & wsl.exe @probeArgs
    if ($LASTEXITCODE -ne 0) { throw '无法执行 WSL SSH 连接检查。' }
    return (($output -join "`n") | ConvertFrom-Json)
}

$state = Get-ConnectionState
if ($CheckOnly) {
    $state | ConvertTo-Json -Depth 5
    if ($state.state -ne 'verified') { exit 2 }
    exit 0
}
if ($state.state -eq 'configuration_error' -or $state.state -eq 'stale_socket' -or $state.state -eq 'probe_error') {
    throw ("连接检查失败：{0}。不会自动覆盖 SSH 配置或删除 socket。" -f ($state | ConvertTo-Json -Compress))
}
if ($state.state -eq 'unexpected_target') {
    throw '目标主机或账号与请求不一致，已停止。'
}
if ($state.state -eq 'verified' -and -not $Reconnect) {
    Write-Host '现有共享连接可用，目标服务器身份验证通过。'
    $state | ConvertTo-Json -Depth 5
    return
}
if ([Console]::IsInputRedirected) {
    throw '需要在本机交互终端完成公司认证；请直接运行本脚本，密码仅输入 SSH 提示。'
}
if ($state.state -eq 'verified' -or $state.state -eq 'target_authentication_failed') {
    # 停止旧主连接接受新通道，保留已打开的服务器会话。
    & wsl.exe -d $Distribution -- ssh -S $state.control_path -O stop $Bastion
    if ($LASTEXITCODE -ne 0) { throw '无法停止旧连接的共享监听，未继续创建连接。' }
}

Write-Host '正在建立共享连接。请在下面的 SSH 提示中输入公司密码或验证码。'
Write-Host '本脚本不读取、保存或记录认证输入。'
& wsl.exe -d $Distribution -- ssh -S $state.control_path -o ControlMaster=yes -o ControlPersist=3h -o BatchMode=no -o ConnectTimeout=15 -MNf $Bastion
if ($LASTEXITCODE -ne 0) { throw '公司认证或共享连接建立失败，请查看上面的 SSH 错误。' }

$state = Get-ConnectionState
if ($state.state -ne 'verified') {
    throw ("共享连接已尝试建立，但目标服务器尚未验证成功：{0}" -f ($state | ConvertTo-Json -Compress))
}
Write-Host '连接成功：共享通道及目标服务器身份均已验证，Codex 可以复用。' -ForegroundColor Green
$state | ConvertTo-Json -Depth 5
