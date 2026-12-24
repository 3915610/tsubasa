# Tsubasa（端口跳跃 Fork）

这是 Tsubasa 协议的一个 Fork，在原协议基础上增加了类似 Hysteria2 的**客户端端口跳跃**：客户端按固定间隔把新会话的握手目的端口推进到端口段内的下一个端口（顺序循环），服务端监听一整个端口段配合。适合单端口被限速/干扰、希望流量在多个 UDP 端口间轮换的场景。

与上游的关系：本 Fork 基于上游 Tsubasa 协议代码，只新增端口跳跃相关改动，其余协议行为与上游一致。

## 端口跳跃怎么工作

- 每到一个跳跃间隔，客户端把下一次握手的目的端口推进到段内下一个（跳过当前会话的起始端口，段尾回绕到段首），走既有的新会话流程：先建新会话、旧会话排空（make-before-break），已有数据流不断。
- 跳跃只决定**新会话握手的基准端口**。周期内原有的质量择优照常工作：试用 flow 仍可在段内抽端口，两端按实测丢包选 carry flow。两者不冲突——跳跃定基准，择优在基准之上选路。
- 只对载过流量的会话跳；空闲会话不反复握手。某端口握手失败时保留已有会话，下个间隔推进到再下一个端口重试。
- `Paths=1` 时同样可跳（单 flow 新会话换端口）。
- 默认关闭：间隔为 0 时不启动跳跃定时器，拨号行为与未改版完全一致。只填端口段不填间隔只做校验、不启用。

## 一键部署（服务端）

在 Linux 服务端执行。默认监听 `15300–15307/UDP`（8 个端口逐一绑定）：

```bash
curl -fsSL https://raw.githubusercontent.com/3915610/tsubasa/main/deploy/install.sh | sudo bash -s --
```

大段示例：只监听 `15300/UDP`，用 IPv4 iptables `REDIRECT` 将 `30000–50000/UDP` 转到该入口：

```bash
curl -fsSL https://raw.githubusercontent.com/3915610/tsubasa/main/deploy/install.sh | sudo bash -s -- --range 30000-50000
```

也可以先审阅脚本，再在克隆的仓库中运行 `sudo bash deploy/install.sh [参数]`。两种方式都会克隆本仓库 `main` 分支并静态编译。脚本优先使用已安装的 Go 1.23 或更高版本，否则下载官方 Go 1.23.4 作为引导工具链；`GOTOOLCHAIN=auto` 会按 `go.mod` 选择所需版本（当前要求 Go 1.27.3）。若所需版本尚未发布或无法下载，安装会报错，不会下调 `go.mod`。

| 参数 | 说明 |
| --- | --- |
| `--port PORT` | 入口 UDP 端口，默认 `15300`。 |
| `--range A-B` | 不传则监听 `PORT` 到 `PORT+7`。指定段包含最多 64 个端口时逐口监听，`--port` 必须在段内；超过 64 个端口时，只监听入口并将整段重定向到入口。 |
| `--range none` | 只监听入口端口，不启用端口跳跃。 |
| `--password PASS` | 指定密码。不传则复用已有密码；首次部署随机生成 24 位密码。建议不传，避免密码出现在命令历史或进程参数中。 |
| `--name NAME` | 节点显示名，默认 `tsubasa`。 |
| `--no-obfs` | 关闭 Obfs；默认开启，客户端须与服务端一致。 |

安装成功后，按终端输出填写客户端并保存密码。启用端口段时，`Port Hop Seconds` 填 `30`；单端口时，`Port Range` 留空、间隔填 `0`。大段模式下，如果入口不在跳跃段内，脚本会推荐用段首作为客户端端口。`FEC` 开启，`Paths` 填 `4`。

### 卸载

```bash
curl -fsSL https://raw.githubusercontent.com/3915610/tsubasa/main/deploy/install.sh | sudo bash -s -- --uninstall
```

卸载会停用服务，删除 unit、当前配置、二进制和安装器添加的防火墙规则，保留配置备份与日志。重复运行安装命令可升级或重配，旧配置会备份为 `/etc/tsubasa/tun.env.bak-*`；备份含密码，请按需清理。

### 注意事项

- 需要 root、systemd、`/dev/net/tun`，以及 `git`、`curl`、`ip`、`iptables` 等命令。网关模式会开启 IPv4 转发并配置 NAT，请在自己管理的服务器上部署。
- 入口和整个跳跃段内不要运行其他 UDP 服务。大段重定向发生在 `INPUT` 之前，所以主机防火墙放行的是转换后的入口；**云厂商安全组仍需放行公网 UDP 入口和整个对外端口段**。
- 脚本配置 IPv4 iptables；如果 UFW 已启用，也会同步放行实际监听端口或小段。已安装 `iptables-persistent` 时脚本会尝试保存规则，否则请按提示持久化，避免重启后规则丢失。

## 用法

### 服务端

小段（最多 64 个端口）服务端不改代码，只把监听改成端口段，并放通防火墙：

```bash
tsubasa-tun -listen :15300-15307   # 其余参数照旧
# 防火墙放通 15300:15307/udp
```

大段（如 30000-50000）不要逐口监听：服务端单口监听，整段 UDP 用 iptables REDIRECT 映射到该单口（与 Hysteria2 大段跳跃同一做法）：

```bash
tsubasa-tun -listen :15300   # 其余参数照旧
iptables -t nat -A PREROUTING -p udp --dport 30000:50000 -j REDIRECT --to-ports 15300
iptables -A INPUT -p udp --dport 15300 -j ACCEPT
iptables -A INPUT -p udp --dport 30000:50000 -j ACCEPT
# 规则需持久化（iptables-persistent 或 systemd 单元），否则重启失效
```

回包经 conntrack 反向 NAT 还原源端口为客户端本次拨的跳跃端口，客户端无感知。注意整段会被截走：先确认段内没有本机其他 UDP 服务。入口端口（如 15300）仍是客户端首次连接填的端口；服务端告知客户端的端口列表最多 64 个，不会覆盖客户端显式配置的大段。

### 客户端（命令行）

```bash
tsubasa-client -port-range 15300-15307 -port-hop 30s   # 其余参数照旧
# 大段：-port-range 30000-50000 -port-hop 30s（服务端须监听或 REDIRECT 覆盖整段）
```

- `-port-range`：端口段，格式 `起-止`，与服务端 `-listen` 段一致；留空则使用服务端告知的端口段（学到有效段后才开始跳）。
- `-port-hop`：跳跃间隔，如 `30s`；`0`（默认）关闭。启用时必须 ≥ `5s`。

### 客户端（引擎 JSON / NekoBox）

引擎配置 JSON 新增两个字段：

```json
{
  "portRange": "15300-15307",
  "portHopSeconds": 30
}
```

NekoBox 的 Tsubasa 节点编辑页有对应字段：`Port Range` 填 `15300-15307`（大段填 `30000-50000`，服务器端口保持入口端口如 `15300`），`Port Hop Seconds` 填 `30`（0=关）；也可以直接在服务器端口字段填整段，保存时自动拆分。

## 参数校验

| 参数 | 规则 |
|---|---|
| 客户端端口段 | 十进制 `起-止`，端点 1..65535 且起<止（可大段，如 30000-50000 共 20001 口） |
| 服务端真绑段 | `-listen` 段最多 64 口；更大段用单口监听 + iptables REDIRECT |
| 服务端告知段 | 协议字段最多 64 口，不覆盖客户端显式配置段 |
| 跳跃间隔 | `0` 关闭，或 ≥ `5s` |
| 传输 | 仅 UDP 有意义；显式 fake-TCP 与非零间隔组合报错，auto 仅在实际走 UDP 时应用跳跃 |

## 注意事项

- 入口端口本身被封时，新客户端冷启动无法获知端口段（还没连上过）；已连接过的会话可在段内其他端口继续。大段配置下首握手仍走入口端口，入口被封时定时跳跃无法自救冷启动。
- 大段 REDIRECT 只适用于 UDP；fake-TCP 不适用。conntrack 压力取决于并发与跳跃频率，不是段宽本身。
- 若丢包/限速针对整个 IP 或整段 UDP，跳跃没有帮助；建议同台服务端改前改后对照测速验证。
- 验收看成功握手的基准端口随间隔推进，不要要求抓包中所有 UDP 包整齐切到同一端口（质量择优的 trial flow 会同时存在）。

## 许可证

沿用上游许可证，见仓库内 LICENSE 文件；商用授权条件以上游为准。
