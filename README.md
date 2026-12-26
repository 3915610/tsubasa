# Tsubasa

## 相关仓库

| 用途 | 仓库 | 下载 / 使用 |
| --- | --- | --- |
| Android 客户端 | [3915610/nekobox-tsubasa](https://github.com/3915610/nekobox-tsubasa) | [下载 APK（Releases）](https://github.com/3915610/nekobox-tsubasa/releases) |
| Windows / macOS 客户端 | [3915610/v2rayN](https://github.com/3915610/v2rayN) | [下载 Windows x64 / macOS ZIP（Releases，macOS 未真机验）](https://github.com/3915610/v2rayN/releases) |
| 服务端协议与一键部署 | [3915610/tsubasa](https://github.com/3915610/tsubasa) | 见下方一键部署命令 |

服务端一键部署（Linux，root 执行）：

```bash
curl -fsSL https://raw.githubusercontent.com/3915610/tsubasa/main/deploy/install.sh | sudo bash -s --
```

部署完成后把输出的 `tsubasa://import/v1/…` 导入链接粘贴到 Android、Windows 或 macOS 客户端即可。

本仓库提供支持客户端端口跳跃的 Tsubasa 协议实现，以及 Linux 服务端一键部署脚本 `deploy/install.sh`。

**版本兼容性**：已同步上游 312.25，与 310 同代互通；为获得本次速度提升，建议客户端和服务端都升级到 312.25。

**[下载 Android 客户端：3915610/nekobox-tsubasa Releases](https://github.com/3915610/nekobox-tsubasa/releases)** · **[客户端配置说明](https://github.com/3915610/nekobox-tsubasa)** · **[查看部署脚本](https://github.com/3915610/tsubasa/blob/main/deploy/install.sh)**

## 特性速览

- **固定端口或端口跳跃**：默认使用一个随机选定的固定 UDP 端口；需要跳跃时，小段逐口监听，大段单口监听并重定向。
- **部署与管理**：中文菜单支持首次安装和日常管理；也可传参非交互部署。部署完成后生成客户端导入链接（Android / Windows 通用）。
- **会话切换与恢复**：端口轮换采用先建后拆；silent 检测触发重连时，恢复会话不继承旧 FEC / rate 状态，并重发 keepalive / Tell，降低握手成功但数据传输未恢复的风险。
- **速度与多路径**：312.25 大幅提升下载速度，streams 可走多路径。Fake-TCP 速度也有提升，并支持 IPv6 和多路径；transport 支持 `auto` 自动选择模式。
- **会话外观**：obfs 和 look 均由客户端单侧决定，服务端自动识别，无需两端配置一致。客户端可用 `-look quic` 启用浏览器式会话。
- **TCP 转发**：TCP 套隧道已移除。TCP 流量改走 streams，服务端使用 `-streams`；旧参数 `-tcp-listen` 不再支持。

## 一键部署

在自己管理的 Linux 服务端执行。部署需要 root、systemd、`/dev/net/tun` 及 `git`、`curl`、`ip`、`iptables` 等工具；网关模式会开启 IPv4 转发并配置 NAT。

```bash
curl -fsSL https://raw.githubusercontent.com/3915610/tsubasa/main/deploy/install.sh | sudo bash -s --
```

也可先审阅脚本，再在仓库根目录运行 `sudo bash deploy/install.sh`。首次部署时，无参数运行会在控制终端显示中文菜单：

| 模式 | 部署结果 |
| --- | --- |
| **1. 随机固定单端口（默认）** | 首次从 `20000–60000` 选一个未占用的 UDP 端口，之后固定使用；重复部署复用已有入口，不定时换口。 |
| **2. 指定固定端口** | 监听指定的 UDP 端口，不启用跳跃。 |
| **3. 跳跃范围** | 输入 `A-B` 和入口端口；入口默认取段首。脚本按段内端口数量选择逐口监听或重定向。 |

选择模式后，设置节点名称、密码和 Obfs。名称默认 `tsubasa`；密码输入不回显，留空则复用已有密码，首次部署时随机生成；Obfs 默认开启。确认摘要只显示密码来源，不显示明文，确认后才开始部署。

## 快速开始与日常管理

1. **放行公网 UDP**：固定单端口只需放行入口；跳跃模式须在云安全组放行对外端口段和入口。
2. **导入客户端**：复制终端输出的整条 `tsubasa://import/v1/…` 链接到 Android 或 Windows 客户端导入，选择节点并连接。链接也保存在 `/etc/tsubasa/client-link.txt`（`root:root`，权限 `600`）。**链接含密码，请勿公开。**
3. **管理服务**：运行 `sudo tsubasa-manage`。已有配置时，重跑无参数安装命令也会进入管理菜单，可查看配置与导入链接、换密码、换端口或端口段、重启服务、查看日志、重新部署或卸载。
4. **只查看当前配置与链接**：运行 `sudo tsubasa-manage --show`，无需重新编译或重启。换密码或端口后，请使用新链接更新客户端。

若公网 IPv4 探测失败，脚本会输出手填清单，不覆盖原链接文件。此时不要假定旧链接仍然有效，请按清单核对地址、端口和密码。

## 端口跳跃

跳跃由**客户端定时发起**：每到 `Port Hop Seconds` 指定的间隔，新会话的握手目的端口便推进到 `Port Range` 内的下一个端口，段尾回绕。Android 客户端从 `versionCode 250` 起到点即跳，空闲时也跳。先建立新会话，再让旧会话排空（make-before-break），正常轮换不会中断已有数据流；新握手失败时保留已有会话。

| 服务端范围 | 服务端行为 | 客户端示例 |
| --- | --- | --- |
| 最多 64 个端口，如 `15300-15307` | 逐口监听 UDP，入口必须在段内 | `Port Range` 填 `15300-15307`，`Port Hop Seconds` 填 `30` |
| 超过 64 个端口，如 `30000-50000` | 只监听入口，用 IPv4 iptables `REDIRECT` 将整段 UDP 转到入口；入口可在段外 | 按部署输出填写端口，`Port Range` 填 `30000-50000`，间隔填 `30` |

只填范围不会启动客户端跳跃。间隔 `0` 表示关闭，非零间隔至少为 `5` 秒；`Paths=1` 也可跳跃。命令行客户端的对应选项为 `-port-range 15300-15307 -port-hop 30s`。

**PortHop 与普通 Hop 的区别**：本项目的 `-port-hop` / `-port-range` 用于按端口段跳跃；上游 `-hop` 用于会话轮换，默认 look 下的轮换间隔为 `15m`。两套选项并存，但不叠加执行：启用 PortHop 时，客户端入口会抑制普通 Hop。

**服务端必须覆盖客户端填写的整个段。** 未被监听或重定向的端口收不到握手。切回单端口时，客户端也应清空 `Port Range`，并将 `Port Hop Seconds` 设为 `0`。

## 推荐参数（高丢包线路）

- **Port Hop Seconds 建议 30**：10 秒在高丢包下换会话代价占比更高（每跳 lane/速率状态需重新验证），30 秒兼顾抗封锁与吞吐；线路干净时 10 秒亦可。
- **Paths 建议 4**（默认）：多路径分发对高丢包有效；Paths=1 可作对照排查，长期使用不建议。
- **FEC 保持开启**：小包/QUIC 流量走 packet FEC，修复定额已按 generation 实际大小缩放，低速流量不再产生数倍冗余；关 FEC 在高丢包下只会更慢。
- **Obfs 与 QUIC Look 二选一**：Look 须填支持 HTTP/3 的 Look Name；两者速度差异远小于丢包与跳跃间隔的影响，按网络环境选能连通的。
- 握手耗时随 RTT 与丢包上升属正常（220ms RTT、20% 丢包下偶发 1–2 秒）；持续数秒握手先查丢包与端口段放行，再考虑换间隔。

## 非交互部署与参数

传入部署选项即跳过菜单。例如，以下命令使用 `30000` 作入口，将 `30000-50000/UDP` 整段重定向到该入口：

```bash
curl -fsSL https://raw.githubusercontent.com/3915610/tsubasa/main/deploy/install.sh | sudo bash -s -- --range 30000-50000
```

| 参数 | 说明 |
| --- | --- |
| 无参数 | 有控制终端时，首次运行显示部署菜单，有配置则显示管理菜单；无控制终端时按非交互默认配置部署。 |
| `--non-interactive` | 强制跳过菜单。自动化部署若需默认的固定单端口，可单独使用。 |
| `--port PORT` | 指定入口 UDP 端口，范围 `1–65535`。不指定端口段时仅监听该端口。 |
| `--range A-B` | 配置跳跃段，要求 `1 ≤ A < B ≤ 65535`。不传 `--port` 时入口取段首。 |
| `--range none` | 显式使用固定单端口，移除安装器配置的旧跳跃规则。 |
| `--password PASS` | 指定节点密码。建议使用交互输入或自动生成，避免密码留在命令历史或进程参数中。 |
| `--name NAME` | 设置节点显示名，默认 `tsubasa`。 |
| `--no-obfs` | 关闭部署配置中的 Obfs。312.25 实际是否使用 obfs 由客户端决定，服务端自动识别。 |
| `--show` | 单独使用，查看配置并刷新导入链接，不编译、不重启。 |
| `--uninstall` | 卸载服务并清理安装器添加的防火墙规则，保留配置备份和日志；不要与部署选项混用。 |

**升级时保留跳跃**：重新部署时在菜单中选择原端口段和入口，或再次传入原 `--range A-B` 及显式指定的 `--port`。非交互部署省略 `--range` 会切回单端口。

以下为 **312.25 协议程序的命令行参数**，不是 `deploy/install.sh` 的部署选项：

| 参数 | 说明 |
| --- | --- |
| `-obfs` | 服务端保留此参数以兼容旧命令行；不要求客户端使用相同设置。 |
| `-look quic` | 客户端选择浏览器式会话，服务端自动识别。 |
| `-hop` | 设置普通会话轮换间隔；默认 look 下为 `15m`。 |
| `-streams` | 服务端启用 streams 承载 TCP；从旧配置升级时不再使用 `-tcp-listen`。 |
| `-conn-window` | 新增的服务端 streams 连接窗口参数，默认 `64M`。 |
| `-max-rate` | 新增的速率上限参数。 |
| `-look-site` | 新增的 look 站点参数。 |
| `-tail-repair` | 新增的尾部修复参数。 |

## 已知限制

- 端口跳跃适用于 UDP，与 Fake-TCP（`faketcp`）不兼容。transport 设为 `auto` 时，若实际使用 Fake-TCP，则不执行端口跳跃。若整个 IP 或整段 UDP 都被限速，轮换端口没有帮助；首次握手的入口不可达时，也不能依靠定时跳跃恢复冷启动。
- 大段 `REDIRECT` 会截走段内的其他 UDP 流量。选段前请确认没有其他服务占用，并按脚本提示持久化防火墙规则，以免重启后转发失效。
- 云安全组位于主机重定向之前。大段模式下，即使主机只监听一个入口，也不能只在云安全组放行这一个端口。

## 日志排查

1. **客户端配置**：在 NekoBox 将日志级别设为 **`debug`** 后重连；`none` 时日志为空。先看 `config` 行中的 `portRange` 和 `portHopSeconds`，确认实际范围和间隔。
2. **端口轮换**：观察 `port hop` 行，核对握手目的端口是否按间隔顺序推进。跳跃改变的是新会话的握手基准端口，不要求所有 UDP 数据包同时换口。
3. **服务端接收**：管理菜单可查看服务日志。默认不记录会话详情；需要核对握手时，在服务端启动参数中加 `-v` 并重启，重启会中断当前连接。若只有部分端口握手成功，检查监听范围、`REDIRECT` 规则和云安全组。
4. **连接质量**：客户端日志保留 `loss`、`rtt`、`fec` 等数值，可结合服务端会话日志判断问题发生在握手阶段还是数据传输阶段。

## 反馈

请到 [服务端 Issues](https://github.com/3915610/tsubasa/issues) 反馈协议或部署问题，注明端口模式、范围、客户端版本及脱敏日志。请勿上传含密码的配置备份或导入链接。

许可证：见仓库内 `LICENSE` 文件。