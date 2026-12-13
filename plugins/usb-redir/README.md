# USB 直通（原生）

在 Windows x64 的 Reims-Go 插件市场安装并启用「USB 直通（原生）」，允许访问 GitHub。首次打开面板时，如果没有可用的助手，插件会通过 Reims-Go 下载[配套测试包](https://github.com/yxc0915/Reims-Go/releases/tag/usb-redir-v0.1.0-alpha.1)（约 127 MB），核对 SHA-256，解压其中的 Windows-USB 并自动填入目录。已有的有效配置会保留。

可在 Reims-Go 的任务列表中取消下载。下载失败或取消后，点「重试」，也可以手动解压测试包，填写 Windows-USB 目录并保存。无需导入测试包里的旧版插件。

1. 启动使用支持 QEMU `usb-redir` 的运行时的 Reims 虚拟机。已经启用其他 USB 直通方案时，先正常释放它的会话。
2. 在面板选择正在运行的虚拟机，刷新 USB 设备，勾选可用设备。如果 Windows 询问管理员权限，确认后按界面提示拔出设备并插回原端口。
3. 取消勾选发起释放。若面板提示拔出设备，保持断开，等 Windows 驱动恢复完成后再插入。遇到恢复错误时遵循助手包内的恢复说明。

Windows-USB 包需要包含 `scripts/attach.py` 和 `scripts/qmp-relay.exe`，以及 `deps/python`、`deps/powershell` 和 `deps/libusb-win32`。助手在 Windows 中管理签名过滤驱动、设备能力和 QEMU 会话。每台宿主机同时只能进行一个驱动会话。

## Build / 构建

On Windows, use Go and a compatible Reims-Go executable from this repo:

```powershell
pwsh -File plugins/usb-redir/build.ps1 -ReimsGoExe C:\Tools\reims-go.exe -OutputPath D:\Preview\reimscommunity.usb-redir-0.1.0-alpha.2.zip
```

The build validates the ZIP with `plugin doctor --json`. On first use, the panel asks Reims-Go to download the pinned preview kit if needed. It verifies the checksum and extracts only Windows-USB. A compatible QEMU runtime is required separately.

The sidecar handshake, plugin data layout, panel bridge and packaging pattern adapt the Apache-2.0 community `mango6i/reims-go-usb-passthrough` v0.1.0-beta.6 source. [Pinned community source](https://github.com/mango6i/reims-go-usb-passthrough/tree/6d76f0b918abb19150ad453de16639d96d86a552/plugins/usb-passthrough)
