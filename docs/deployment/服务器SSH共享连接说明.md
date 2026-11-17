# 服务器 SSH 共享连接说明

本说明用于让人工终端与 Codex 复用同一条经过公司认证的堡垒机连接。连接检查仅执行 `klist`、`id -un`、`hostname` 和 `hostname -I`，不修改服务器服务、文件或业务数据。

## 本次问题的原因

- 堡垒机到目标服务器的认证依赖 Kerberos 票据。旧 SSH 主连接仍运行，不代表票据仍有效；已打开的目标机 shell 也可能继续工作，但新建目标机登录失败。
- `ControlPath=none` 明确禁用复用。用该参数登录成功的个人终端，不能作为 Codex 命令通道的共享主连接。
- `ControlPersist 3h` 控制的是无活动通道时的空闲保留时间，不是票据的有效期，也不会自动续期 Kerberos 票据。
- Windows Terminal 的界面控制与 SSH 连接共享是两个独立通道。界面控制不可用时，仍可通过正确建立的 SSH 共享连接工作。

## 建立和检查连接

在本机或 Codex 底部的 PowerShell 终端运行；不要在远端服务器的 `work@...$` 提示符下运行。

```powershell
wsl.exe -d Ubuntu -- ssh -M -tt rig.zhuanos.com
```

完成公司认证并看到 `INPUT:` 后，保持终端打开。该命令使用已有配置的默认共享路径，不添加 `ControlPath=none`。其他进程随后可以通过同一共享路径登录堡垒机，再进入目标服务器。

### 用户明确授权的密码登录

用户已明确提供本次运维账号与密码，并授权 Agent 代为登录时，可以使用原生 SSH 交互式密码提示建立共享连接，无需再次要求人工操作。账号应使用用户提供的值；以下占位符须替换，不在仓库保存个人账号或密码：

```powershell
wsl.exe -d Ubuntu -- ssh -M -tt <运维账号>@rig.zhuanos.com
```

等待 SSH 显示 password 提示后，将密码仅输入该进程的标准输入；不放入命令行、环境变量、脚本、日志、文档或 Git。看到 `INPUT:` 后输入 `work@192.168.24.143` 进入目标服务器，保持主连接打开，再从独立进程运行下述只读检查。若堡垒机要求额外验证码且用户尚未提供，仍需由用户完成该认证，不推断或绕过。

2026-11-17 按用户明确授权测试此方式成功：密码认证后进入目标机，独立检查返回 `verified`，账号为 `work`、主机为 `tjtx168-24-143.zhuanos.com`、地址包含 `192.168.24.143`。本次未出现额外验证码提示；这是当前会话的实测结果，不保证后续认证策略相同。

用户环境允许执行本地 PowerShell 脚本时，也可以使用带检查和重连功能的入口，路径按实际仓库位置调整：

```powershell
& 'C:\WeKnoRA\scripts\ops\Connect-WeKnoraServer.ps1'
```

脚本读取 WSL 中 `ssh -G` 的实际配置，统一使用它展开后的 `ControlPath`。现有连接可用时直接复用；需要重新认证时，默认由用户在 SSH 提示中输入密码或验证码。用户明确授权的密码登录可按上一节操作；连接脚本本身不接收、存储或记录这些输入。

本次机器的 Windows PowerShell 5 默认执行策略为 `Restricted`。不为连接服务器而修改或绕过该策略；可直接使用上面的 SSH 命令，再用 WSL Python 执行只读检查：

```powershell
wsl.exe -d Ubuntu -- python3 /mnt/c/WeKnoRA/scripts/ops/weknora-ssh-check.py
```

脚本会实际经过堡垒机登录目标服务器，并核对账号、主机名和 IP。只有目标身份一致才输出连接成功；仅有 socket、`Master running` 或认证命令退出码为零，都不算完整验证。

只读检查：

```powershell
& 'C:\WeKnoRA\scripts\ops\Connect-WeKnoraServer.ps1' -CheckOnly
```

检查成功退出码为 `0`；连接尚未就绪时退出码为 `2`。`no_master` 表示没有共享主连接，`target_authentication_failed` 表示已到达堡垒机但无法登录目标，`verified` 表示实际目标身份验证通过。

需要主动重新认证时：

```powershell
& 'C:\WeKnoRA\scripts\ops\Connect-WeKnoraServer.ps1' -Reconnect
```

重连使用 `ssh -O stop` 停止旧主连接接受新通道，保留其已打开的目标机会话，再建立新的主连接。脚本不会自动覆盖用户 SSH 配置、删除残留 socket 或关闭其他主机连接。WSL 停止或电脑重启后，需要重新建立共享连接。

默认使用 `Ubuntu`、`rig.zhuanos.com` 和 `work@192.168.24.143`；可用 `-Distribution`、`-Bastion` 和 `-Target` 调整。堡垒机账号来自用户已有 SSH 配置，不在仓库中保存个人账号或认证凭据。

## 验证边界

本脚本检查 SSH 连接和目标主机身份，不代替应用健康、数据库、备份完整性或清理结果验收。连接恢复后，服务器备份和清理仍按相应任务范围执行。
