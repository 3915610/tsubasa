#!/usr/bin/env bash
# SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
set +x
set -euo pipefail
umask 077
export LC_ALL=C

repo=https://github.com/3915610/tsubasa
installer=https://raw.githubusercontent.com/3915610/tsubasa/main/deploy/install.sh
service=tsubasa-tun.service
unit=/etc/systemd/system/$service
conf=/etc/tsubasa
env_file=$conf/tun.env
fw_file=$conf/tun-install.firewall
binary=/usr/local/bin/tsubasa-tun
tag=tsubasa-tun-install

port=
port_given=0
range_arg=
name=tsubasa
password=
password_given=0
obfs=1
uninstall=0
install_option=0
non_interactive=0
work=

die() { printf '错误：%s\n' "$*" >&2; exit 1; }
warn() { printf '提示：%s\n' "$*" >&2; }
need() { command -v "$1" >/dev/null 2>&1 || die "缺少命令：$1"; }

usage() {
    cat <<'EOF'
用法：bash deploy/install.sh [选项]
  无参数            从终端进入中文部署菜单，确认后才部署；无终端时使用默认配置
  --non-interactive 跳过菜单；不传部署选项时按原默认值部署，适用于自动化
  --port PORT       指定入口 UDP 端口，未指定端口段时只监听该端口
                    两项均未指定时，复用已有入口；首次从 20000–60000 随机选择未占用的 UDP 端口
  --range A-B       启用端口跳跃；未传 --port 时入口取段首
                    最多 64 口逐口监听，入口须在段内；更大段用 REDIRECT 转到入口，入口可在段外
  --range none      显式使用单端口，不跳跃；选端口规则与不传 --range 相同
  --password PASS   指定密码；默认复用已有密码，否则生成 24 位随机密码
  --name NAME       节点显示名，默认 tsubasa
  --no-obfs         关闭 Obfs
  --uninstall       卸载，保留配置备份；不要与部署选项混用
  -h, --help        显示帮助
EOF
}

while (( $# )); do
    case "$1" in
        --port|--range|--password|--name)
            (( $# >= 2 )) || die "$1 缺少参数"
            install_option=1
            case "$1" in
                --port) port=$2; port_given=1 ;;
                --range) [[ -n $2 ]] || die '--range 不能为空'; range_arg=$2 ;;
                --password) password=$2; password_given=1 ;;
                --name) name=$2 ;;
            esac
            shift 2 ;;
        --no-obfs) obfs=0; install_option=1; shift ;;
        --non-interactive) non_interactive=1; shift ;;
        --uninstall) uninstall=1; shift ;;
        -h|--help) usage; exit 0 ;;
        *) die "未知参数：$1" ;;
    esac
done
(( !uninstall || !install_option )) || die '--uninstall 不能与部署选项混用'

valid_port() {
    [[ $1 =~ ^[0-9]{1,5}$ ]] && (( 10#$1 >= 1 && 10#$1 <= 65535 ))
}

redirect=-
client_port=
client_range=
validate_install_options() {
    if (( port_given )); then
        valid_port "$port" || die '--port 必须是 1–65535 的整数'
        port=$((10#$port))
    fi
    if [[ -n $range_arg && $range_arg != none ]]; then
        [[ $range_arg =~ ^([0-9]{1,5})-([0-9]{1,5})$ ]] || die '--range 必须是 A-B 或 none'
        first=${BASH_REMATCH[1]}
        last=${BASH_REMATCH[2]}
        valid_port "$first" && valid_port "$last" || die '端口段端点必须在 1–65535'
        first=$((10#$first))
        last=$((10#$last))
        (( first < last )) || die '端口段起点必须小于终点'

        if (( !port_given )); then port=$first; fi
        client_range=$first-$last
        if (( last - first + 1 <= 64 )); then
            (( port >= first && port <= last )) || die '小段真监听时，--port 必须在端口段内'
        else
            redirect=$first:$last
        fi
    fi
    [[ -n $name && ! $name =~ [[:cntrl:]] ]] || die '节点名不能为空或含控制字符'
    if (( password_given )); then
        [[ -n $password && ! $password =~ [[:cntrl:]] ]] || die '密码不能为空或含控制字符'
    fi
}

lock_deployment() {
    (( EUID == 0 )) || die '请以 root 运行（例如使用 sudo）'
    [[ $(uname -s) == Linux && -d /run/systemd/system ]] || die '需要由 systemd 管理的 Linux 主机'
    need systemctl
    systemctl show --property=Version --value >/dev/null 2>&1 || die '无法连接 systemd 系统管理器'
    need flock
    mkdir -p /run/lock
    exec 9>/run/lock/tsubasa-tun-install.lock
    flock -n 9 || die '另一个部署或卸载进程正在运行'
}

cleanup() { if [[ -n $work ]]; then rm -rf -- "$work"; fi; }
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

ipt() { iptables -w 5 "$@"; }

# 只匹配带本安装器标记的规则，不删除管理员自行添加的 ACCEPT/REDIRECT。
change_rule() {
    local action=$1 table=$2 chain=$3 rc
    shift 3
    if ipt -t "$table" -C "$chain" "$@" 2>/dev/null; then
        if [[ $action == delete ]]; then
            ipt -t "$table" -D "$chain" "$@" || die "无法删除 $table/$chain 防火墙规则"
        fi
    else
        rc=$?
        (( rc == 1 )) || die "无法检查 $table/$chain 防火墙规则（iptables 退出码 $rc）"
        if [[ $action == add ]]; then
            ipt -t "$table" -I "$chain" 1 "$@" || die "无法添加 $table/$chain 防火墙规则"
        fi
    fi
}

ufw_rule() {
    local action=$1 spec=$2 rules status line base present=0 owned=0
    if ! command -v ufw >/dev/null 2>&1; then return 0; fi
    if [[ $action == add ]]; then
        status=$(ufw status) || die '无法读取 ufw 状态'
        [[ $status == 'Status: active'* ]] || return 0
    fi
    # show added 在 ufw 不活动时也可查询已保存的规则。
    rules=$(ufw show added) || die '无法查询 ufw 已配置规则'
    while IFS= read -r line; do
        base=${line%% comment *}
        case "$base" in
            "ufw allow $spec/udp"|"ufw allow in $spec/udp"|\
            "ufw allow proto udp from any to any port $spec"|\
            "ufw allow in proto udp from any to any port $spec")
                present=1
                case "${line#"$base"}" in
                    " comment '$tag'"|" comment \"$tag\""|" comment $tag") owned=1 ;;
                esac
                ;;
        esac
    done <<< "$rules"
    if [[ $action == add && $present == 0 ]]; then
        ufw allow "$spec/udp" comment "$tag" || die "无法同步 ufw UDP $spec 规则"
    elif [[ $action == delete && $owned == 1 ]]; then
        ufw --force delete allow "$spec/udp" || die "无法删除 ufw UDP $spec 规则"
    fi
}

load_firewall() {
    old_input=
    old_redirect=-
    old_port=
    local extra=
    if [[ -f $fw_file ]]; then
        read -r old_input old_redirect old_port extra < "$fw_file" || die "无法读取 $fw_file"
        [[ $old_input =~ ^[0-9]{1,5}(:[0-9]{1,5})?$ &&
           $old_redirect =~ ^(-|[0-9]{1,5}:[0-9]{1,5})$ &&
           -z $extra ]] && valid_port "$old_port" || die "防火墙状态文件无效：$fw_file"
    fi
}

firewall() {
    local action=$1 accept=$2 redir=$3 target=$4
    need iptables
    ipt -t filter -S INPUT >/dev/null || die '无法访问 iptables INPUT 链'
    if [[ $redir != - ]]; then
        ipt -t nat -S PREROUTING >/dev/null || die '无法访问 iptables nat PREROUTING 链'
    fi
    if [[ $action == delete && $redir != - ]]; then
        change_rule delete nat PREROUTING -p udp --dport "$redir" -m comment --comment "$tag" \
            -j REDIRECT --to-ports "$target"
    fi
    ufw_rule "$action" "$accept"
    change_rule "$action" filter INPUT -p udp --dport "$accept" -m comment --comment "$tag" -j ACCEPT
    if [[ $action == add && $redir != - ]]; then
        change_rule add nat PREROUTING -p udp --dport "$redir" -m comment --comment "$tag" \
            -j REDIRECT --to-ports "$target"
    fi
}

persist_firewall() {
    # 在 VPN 停止时保存，避免把本服务临时创建的网关规则一起保存。
    if command -v netfilter-persistent >/dev/null 2>&1 &&
       [[ -x /usr/share/netfilter-persistent/plugins.d/15-ip4tables ]]; then
        netfilter-persistent save || warn '防火墙持久化失败，请检查 netfilter-persistent 配置'
    else
        warn 'iptables 规则未持久化。请用 iptables-persistent/netfilter-persistent 或现有防火墙管理器同步；否则重启后需重新部署。'
    fi
}

if (( uninstall )); then
    lock_deployment
    load_firewall
    if [[ -f $unit ]]; then
        systemctl disable --now "$service" || die "无法停用 $service"
    elif systemctl is-active --quiet "$service"; then
        systemctl stop "$service" || die "无法停止 $service"
    fi
    if [[ -n $old_input ]]; then
        firewall delete "$old_input" "$old_redirect" "$old_port"
        persist_firewall
    fi
    rm -f -- "$unit" "$env_file" "$binary" "$fw_file"
    systemctl daemon-reload
    systemctl reset-failed "$service" 2>/dev/null || true
    printf '已卸载。保留 %s 目录、tun.env.bak-* 备份和系统日志；备份含密码，请按需清理。\n' "$conf"
    exit 0
fi

# 不执行 env 文件。单口从 -listen 读取；旧的真监听段优先复用安装器
# 防火墙状态中与该段匹配的入口，状态缺失时复用段首。
reuse_port() {
    local line raw= saved= start end i seen=0
    local invalid='旧配置的监听端口无法识别，请用 --port 明确指定'
    local -a words=()
    while IFS= read -r line || [[ -n $line ]]; do
        if [[ $line =~ ^[[:blank:]]*TSUBASA_FLAGS[[:blank:]]*=(.*)$ ]]; then
            raw=${BASH_REMATCH[1]}
            seen=1
        fi
    done < "$env_file"
    (( seen )) || return 0

    raw=${raw#"${raw%%[![:blank:]]*}"}
    raw=${raw%"${raw##*[![:blank:]]}"}
    if [[ $raw == \"*\" || $raw == \'*\' ]]; then
        raw=${raw:1:${#raw}-2}
    fi
    IFS=$' \t' read -r -a words <<< "$raw"
    for ((i=0; i<${#words[@]}; i++)); do
        case "${words[i]}" in
            -listen)
                i=$((i + 1))
                saved=${words[i]-}
                ;;
            -listen=*) saved=${words[i]#-listen=} ;;
        esac
    done

    if [[ $saved =~ ^:([0-9]{1,5})-([0-9]{1,5})$ ]]; then
        start=${BASH_REMATCH[1]}
        end=${BASH_REMATCH[2]}
        valid_port "$start" && valid_port "$end" || die "$invalid"
        start=$((10#$start))
        end=$((10#$end))
        (( start < end )) || die "$invalid"
        port=$start
        if [[ $old_input == "$start:$end" && $old_redirect == - && -n $old_port ]] &&
           (( 10#$old_port >= start && 10#$old_port <= end )); then
            port=$((10#$old_port))
        fi
    elif [[ $saved == :* ]] && valid_port "${saved#:}"; then
        port=$((10#${saved#:}))
    else
        die "$invalid"
    fi
}

pick_random_port() {
    local first_port=20000 last_port=60000 count seed limit snapshot hex candidate offset i
    local -a tables=(/proc/net/udp)
    local -A occupied=()

    need od
    if [[ -e /proc/net/udp6 ]]; then tables+=(/proc/net/udp6); fi
    snapshot=$(awk 'FNR > 1 && split($2, addr, ":") == 2 { print toupper(addr[2]) }' "${tables[@]}") ||
        die '无法读取本机 UDP 端口占用情况，请检查 /proc/net/udp 或用 --port 明确指定'
    while IFS= read -r hex; do
        if [[ $hex =~ ^[0-9A-F]{4}$ ]]; then occupied[$hex]=1; fi
    done <<< "$snapshot"

    count=$((last_port - first_port + 1))
    limit=$((4294967296 - 4294967296 % count))
    while :; do
        seed=$(od -An -N4 -tu4 /dev/urandom) || die '随机端口生成失败'
        read -r seed <<< "$seed"
        [[ $seed =~ ^[0-9]{1,10}$ ]] || die '随机端口生成失败'
        if (( 10#$seed < limit )); then
            offset=$((10#$seed % count))
            break
        fi
    done

    # 从随机起点扫描一圈；端口较满时也不会因随机重试耗尽而漏掉空闲端口。
    for ((i=0; i<count; i++)); do
        candidate=$((first_port + (offset + i) % count))
        printf -v hex '%04X' "$candidate"
        if [[ ! ${occupied[$hex]+x} ]]; then
            port=$candidate
            return 0
        fi
    done
    die "UDP $first_port–$last_port 内没有空闲端口，请用 --port 明确指定"
}

# 不执行 env 文件。读取本脚本写入的双引号格式，也兼容常见的单引号和
# 不带空白/转义的旧密码；对其他手写格式明确报错，避免静默换密码。
reuse_password() {
    local line raw= c n i body seen=0
    while IFS= read -r line || [[ -n $line ]]; do
        if [[ $line =~ ^[[:blank:]]*TSUBASA_PASSWORD[[:blank:]]*=(.*)$ ]]; then
            raw=${BASH_REMATCH[1]}
            seen=1
        fi
    done < "$env_file"
    (( seen )) || return 0
    raw=${raw#"${raw%%[![:blank:]]*}"}
    raw=${raw%"${raw##*[![:blank:]]}"}
    if [[ $raw == \"*\" && ${#raw} -ge 2 ]]; then
        body=${raw:1:${#raw}-2}
        password=
        for ((i=0; i<${#body}; i++)); do
            c=${body:i:1}
            if [[ $c == '\' ]]; then
                n=${body:i+1:1}
                case "$n" in
                    '\'|'"'|'$'|'`') c=$n; i=$((i + 1)) ;;
                    '') die '旧密码的转义格式不受支持，请用 --password 明确指定' ;;
                esac
            elif [[ $c == '"' ]]; then
                die '旧密码的引号格式不受支持，请用 --password 明确指定'
            fi
            password+=$c
        done
    elif [[ $raw == \'*\' && ${#raw} -ge 2 ]]; then
        password=${raw:1:${#raw}-2}
        [[ $password != *"'"* ]] || die '旧密码的引号格式不受支持，请用 --password 明确指定'
    elif [[ $raw != *[[:space:]\"\'\\]* ]]; then
        password=$raw
    else
        die '旧密码格式不受支持，请用 --password 明确指定'
    fi
    [[ ! $password =~ [[:cntrl:]] ]] || die '旧密码含控制字符，请用 --password 明确指定'
}

menu_read() {
    # FD 8 单独连接控制终端；即使 bash 正从管道解析脚本也不动 stdin。
    printf '%s' "$1" >&8
    if [[ ${2-} == secret ]]; then
        IFS= read -r -s -u 8 answer || { printf '\n' >&8; die '输入中断，未部署'; }
        printf '\n' >&8
    else
        IFS= read -r -u 8 answer || die '输入中断，未部署'
    fi
}

deployment_menu() {
    local answer mode port_text password_text obfs_text lo hi
    printf '%s\n' '请选择端口模式：' \
        '  1) 随机固定单端口（默认，已有配置复用入口）' \
        '  2) 指定固定端口' \
        '  3) 端口跳跃范围' >&8
    while :; do
        menu_read '选择 [1/2/3，回车=1]：'
        case ${answer:-1} in
            1)
                mode=随机固定单端口
                port_text='复用已有入口；无已有入口时从 20000–60000 选择空闲 UDP 端口'
                break ;;
            2)
                mode=指定固定端口
                while :; do
                    menu_read '入口 UDP 端口（1–65535）：'
                    if valid_port "$answer"; then
                        port=$((10#$answer))
                        port_given=1
                        break
                    fi
                    printf '请输入 1–65535 的十进制整数。\n' >&8
                done
                port_text=$port
                break ;;
            3)
                mode=端口跳跃
                while :; do
                    menu_read '端口段（A-B，例如 30000-30063）：'
                    if [[ $answer =~ ^([0-9]{1,5})-([0-9]{1,5})$ ]]; then
                        lo=$((10#${BASH_REMATCH[1]}))
                        hi=$((10#${BASH_REMATCH[2]}))
                        if (( lo >= 1 && lo < hi && hi <= 65535 )); then break; fi
                    fi
                    printf '请输入 A-B，端点须满足 1 ≤ A < B ≤ 65535。\n' >&8
                done
                range_arg=$lo-$hi
                while :; do
                    menu_read "入口 UDP 端口（回车=$lo）："
                    answer=${answer:-$lo}
                    if ! valid_port "$answer"; then
                        printf '请输入 1–65535 的十进制整数。\n' >&8
                        continue
                    fi
                    port=$((10#$answer))
                    if (( hi - lo + 1 <= 64 && (port < lo || port > hi) )); then
                        printf '最多 64 口时逐口监听，入口须在 %s 内。\n' "$range_arg" >&8
                        continue
                    fi
                    port_given=1
                    break
                done
                port_text="$range_arg（入口 $port）"
                break ;;
            *) printf '请选择 1、2 或 3。\n' >&8 ;;
        esac
    done

    while :; do
        menu_read '节点名称（回车=tsubasa）：'
        name=${answer:-tsubasa}
        [[ ! $name =~ [[:cntrl:]] ]] && break
        printf '节点名称不能含控制字符。\n' >&8
    done
    while :; do
        menu_read '密码（不回显；回车=复用已有或随机生成）：' secret
        if [[ -z $answer ]]; then
            # 只预览密码来源；确认并取得部署锁后仍按原流程读取配置。
            if [[ -f $env_file ]]; then reuse_password; fi
            if [[ -n $password ]]; then password_text=复用已有; else password_text=随机生成; fi
            password=
            break
        elif [[ ! $answer =~ [[:cntrl:]] ]]; then
            password=$answer
            password_given=1
            password_text=自定义
            break
        fi
        printf '密码不能含控制字符。\n' >&8
    done
    answer=
    while :; do
        menu_read '开启 Obfs？[Y/n]：'
        case $answer in
            ''|[yY]) obfs=1; obfs_text=开; break ;;
            [nN]) obfs=0; obfs_text=关; break ;;
            *) printf '请输入 y 或 n，回车默认开启。\n' >&8 ;;
        esac
    done

    printf '\n部署摘要\n  模式：%s\n  端口：%s\n  节点名称：%s\n  Obfs：%s\n  密码：%s\n' \
        "$mode" "$port_text" "$name" "$obfs_text" "$password_text" >&8
    while :; do
        menu_read '确认部署？[Y/n]：'
        case $answer in
            ''|[yY]) return 0 ;;
            [nN]) printf '已取消，未做改动。\n' >&8; exit 0 ;;
            *) printf '请输入 y 或 n，回车表示确认。\n' >&8 ;;
        esac
    done
}

if (( !install_option && !non_interactive )); then
    # /dev/tty 节点可能存在但进程没有控制终端，以实际打开结果为准。
    if { exec 8<>/dev/tty; } 2>/dev/null; then
        if [[ -t 8 ]]; then
            deployment_menu
        else
            warn '无可用控制终端，按非交互默认配置部署'
        fi
        exec 8>&-
    else
        warn '无可用控制终端，按非交互默认配置部署'
    fi
fi

validate_install_options
lock_deployment
load_firewall

for cmd in git curl ip iptables tar mktemp install journalctl; do need "$cmd"; done
[[ -c /dev/net/tun ]] || die '缺少 /dev/net/tun；请在系统或容器中启用 TUN'
if [[ -z $port && -f $env_file ]]; then reuse_port; fi
if (( !password_given )); then
    if [[ -f $env_file ]]; then reuse_password; fi
    if [[ -z $password ]]; then
        need od
        need tr
        password=$(od -An -N12 -tx1 /dev/urandom | tr -d '[:space:]')
        [[ ${#password} == 24 ]] || die '随机密码生成失败'
    fi
fi

work=$(mktemp -d)
case "$(uname -m)" in
    x86_64) arch=amd64 ;;
    aarch64|arm64) arch=arm64 ;;
    *) die '仅支持 Linux amd64 和 arm64' ;;
esac

printf '正在克隆 %s 的 main 分支…\n' "$repo"
git clone --depth 1 --branch main "$repo.git" "$work/src" || die "克隆失败：$repo"
cd "$work/src"
required=$(awk '$1 == "go" {print $2; exit}' go.mod)
[[ -n $required ]] || die '无法从 go.mod 读取 Go 版本要求'

local_go=
if command -v go >/dev/null 2>&1; then
    local_go=$(GOTOOLCHAIN=local GOENV=off GOWORK=off go env GOVERSION 2>/dev/null) || local_go=
fi
if [[ $local_go =~ ^go([0-9]+)\.([0-9]+)(\.|$) ]] &&
   (( BASH_REMATCH[1] > 1 || (BASH_REMATCH[1] == 1 && BASH_REMATCH[2] >= 23) )); then
    go_cmd=$(command -v go)
else
    bootstrap=go1.23.4
    archive=$bootstrap.linux-$arch.tar.gz
    printf '正在下载官方引导工具链 %s…\n' "$bootstrap"
    curl -fsSL --proto '=https' --proto-redir '=https' --retry 2 \
        "https://go.dev/dl/$archive" -o "$work/$archive" || die '官方 Go 工具链下载失败'
    tar -xzf "$work/$archive" -C "$work" || die 'Go 工具链解压失败'
    go_cmd=$work/go/bin/go
    [[ -x $go_cmd ]] &&
        (cd "$work"; GOTOOLCHAIN=local GOENV=off "$go_cmd" version) ||
        die '下载的 Go 工具链无法运行'
fi

# 1.23.4 是引导版本，不是编译版本上限。auto 按 go.mod 的 go/toolchain
# 指令选择工具链；如果版本尚未发布或无法下载，不能靠下调 go.mod 来绕过。
export GOTOOLCHAIN=auto GOWORK=off GOENV=off
unset GOROOT
printf 'go.mod 要求 Go %s，正在选择工具链…\n' "$required"
"$go_cmd" version ||
    die "无法选择工具链；请检查 Go $required 是否已发布、Go 模块代理与校验服务是否可达，或预装满足要求的 Go"
CGO_ENABLED=0 GOOS=linux GOARCH="$arch" GOFLAGS='' \
    "$go_cmd" build -mod=readonly -buildmode=exe -trimpath -ldflags '-s -w' \
    -o "$work/tsubasa-tun" ./cmd/tsubasa-tun ||
    die "编译 cmd/tsubasa-tun 失败（go.mod 要求 Go $required）；旧服务未被修改"

# 尽量接近启动时检查空闲端口；复用的端口可能仍由旧服务监听，不重新抽取。
if [[ -z $port ]]; then pick_random_port; fi
client_port=$port
listen=$port
input=$port
if [[ -n $client_range ]]; then
    if [[ $redirect == - ]]; then
        listen=$client_range
        input=$first:$last
    elif (( port < first || port > last )); then
        # 段首也是可用的外部握手端口。保持客户端基准端口在段内。
        client_port=$first
    fi
fi

obfs_flag=-obfs
obfs_text=开
if (( !obfs )); then obfs_flag=-obfs=false; obfs_text=关; fi
flags="-mode server -listen :$listen -tun-addr 10.9.0.1/24 -gateway -fec $obfs_flag -streams -v"
encoded=${password//\\/\\\\}
encoded=${encoded//\"/\\\"}
printf 'TSUBASA_PASSWORD="%s"\nTSUBASA_FLAGS=%s\n' "$encoded" "$flags" > "$work/tun.env"
unset encoded

caps='CAP_NET_ADMIN CAP_NET_RAW'
if (( port < 1024 )) || [[ -n $client_range && $redirect == - && ${listen%-*} -lt 1024 ]]; then
    caps+=' CAP_NET_BIND_SERVICE'
fi
{
    printf '[Unit]\nDescription=tsubasa TUN VPN (%s)\n' "${name//%/%%}"
    cat <<'EOF'
Documentation=https://github.com/3915610/tsubasa
After=network-online.target
Wants=network-online.target

[Service]
Type=exec
EnvironmentFile=/etc/tsubasa/tun.env
ExecStart=/usr/local/bin/tsubasa-tun $TSUBASA_FLAGS
Restart=on-failure
RestartSec=5s
KillSignal=SIGTERM
TimeoutStopSec=20s
LimitNOFILE=1048576
EOF
    printf 'AmbientCapabilities=%s\nCapabilityBoundingSet=%s\n' "$caps" "$caps"
    cat <<'EOF'
DeviceAllow=/dev/net/tun rw
NoNewPrivileges=yes
# -gateway 需要写入 IPv4 转发设置，不启用 ProtectKernelTunables。
ProtectHome=yes
ProtectControlGroups=yes
RestrictNamespaces=yes
LockPersonality=yes

[Install]
WantedBy=multi-user.target
EOF
} > "$work/$service"

mkdir -p "$conf"
if [[ -f $env_file ]]; then
    backup=$(mktemp "$env_file.bak-$(date -u +%Y%m%dT%H%M%SZ)-XXXXXX")
    install -o root -g root -m 600 "$env_file" "$backup"
    printf '已备份旧配置：%s\n' "$backup"
fi
if [[ -f $unit ]] || systemctl is-active --quiet "$service"; then
    systemctl stop "$service" || die "无法停止旧服务 $service"
fi
if [[ -n $old_input && ( $old_input != "$input" || $old_redirect != "$redirect" || $old_port != "$port" ) ]]; then
    firewall delete "$old_input" "$old_redirect" "$old_port"
fi

install -o root -g root -m 755 "$work/tsubasa-tun" "$binary"
install -o root -g root -m 600 "$work/tun.env" "$env_file"
install -o root -g root -m 644 "$work/$service" "$unit"
# 先记录新规则参数，保证即使添加中途失败，下次重配或卸载也能清理。
printf '%s %s %s\n' "$input" "$redirect" "$port" > "$work/firewall"
install -o root -g root -m 600 "$work/firewall" "$fw_file"
firewall add "$input" "$redirect" "$port"
persist_firewall

startup_failed() {
    journalctl -u "$service" -n 50 --no-pager >&2 || true
    die "$service 启动失败。请检查上方日志；修复后重跑，或用 --uninstall 清理。"
}
systemctl daemon-reload || die 'systemd daemon-reload 失败'
systemctl enable --now "$service" || startup_failed
sleep 2
systemctl is-active --quiet "$service" || startup_failed

valid_ipv4() {
    local octet
    [[ $1 =~ ^([0-9]{1,3})\.([0-9]{1,3})\.([0-9]{1,3})\.([0-9]{1,3})$ ]] || return 1
    for octet in "${BASH_REMATCH[@]:1}"; do
        (( 10#$octet <= 255 )) || return 1
    done
}
server_ip=$(curl -4 -fsS --connect-timeout 3 --max-time 6 https://ifconfig.me/ip 2>/dev/null) || server_ip=
if ! valid_ipv4 "$server_ip"; then server_ip='探测失败，请手动填服务器公网 IPv4 或域名'; fi

printf '\n服务状态：%s（active）\n实际监听：UDP %s\n' "$service" "$listen"
if [[ $redirect != - ]]; then
    printf '对外跳跃段：UDP %s → %s（IPv4 REDIRECT）\n' "$client_range" "$port"
fi
if [[ -n $client_range ]]; then
    printf '入口端口已固定；用相同端口参数重复运行或升级时不变。\n'
else
    printf '端口已固定；不指定新端口或端口段时，重复运行或升级会复用该端口。\n'
fi
printf '\n客户端填写：\n  节点名：%s\n  服务器：%s\n  端口：%s\n' "$name" "$server_ip" "$client_port"
if [[ -n $client_range ]]; then
    printf '  Port Range：%s\n  Port Hop Seconds：30\n' "$client_range"
fi
printf '  FEC：开\n  Obfs：%s\n  Paths：4\n  密码：%s\n' "$obfs_text" "$password"
printf '请妥善保存密码；本次部署只在此处显示一次。公网 IP 探测不验证入站可达性。\n'
printf '\n卸载：curl -fsSL %s | sudo bash -s -- --uninstall\n' "$installer"
