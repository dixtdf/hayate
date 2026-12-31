# Hayate 疾风

Hayate 在内网编排多台 OpenWrt 的测试时间。路由器直接连接指定节点，控制中心只保存任务和报告。Go 二进制内嵌 Vue 3 + TypeScript 控制台，使用 SQLite WAL，不需要 Nginx。

## 当前能力

- 用户提供的 `internal/catalog/cnspeed_nodes.json` 共 596 条，随服务端、Agent 和 LuCI 构建。运行时不请求 GitHub 或第三方节点库。目录是静态快照，未逐个确认节点的运营商归属或在线状态。
- 控制台支持思维导图、缩放与平移、按出口分组、节点搜索、按客户端查看历史、单测、取消和每日编排预览。
- 默认模式是 TCP 建连时延。每次尝试四次，报告成功连接的平均时延、相邻样本时延差的平均绝对值和建连失败率。TCP 建连失败率不能等同于 ICMP 丢包率。
- 上下行传输需要有效的测速会话。仓库提供传输实现和本地会话适配接口。当前没有随包分发 CAICT 会话提供器，公网带宽测试尚未联调。不要将静态目录或本地回环结果当作公网测速成功的证明。

## 在 127.0.0.1 部署

在具有这个 LAN 地址的 Docker 主机上，从项目根目录执行以下命令。

```sh
docker compose up -d --build
docker compose ps
curl -fsS http://127.0.0.1:8585/healthz
```

使用本地验收产物时，也可以把 `out/hayate-deploy-0.1.0.zip` 复制到主机并解压，进入解压后的目录。下列命令只加载当前主机架构对应的镜像，两份归档的本地标签都是 `hayate:local`。保持 HAYATE_IMAGE 和 HAYATE_BIND 未设置。

```sh
sha256sum -c SHA256SUMS
case "$(uname -m)" in
  x86_64) docker load -i hayate-docker-amd64.tar ;;
  aarch64|arm64) docker load -i hayate-docker-arm64.tar ;;
  *) echo "未提供当前架构镜像" >&2; exit 1 ;;
esac
docker compose up -d --no-build --pull never
docker compose ps
curl -fsS http://127.0.0.1:8585/healthz
```

浏览器打开 `http://127.0.0.1:8585`。Compose 默认仅发布该 IPv4 地址的 TCP 8585。若在其他主机试用，可设置 `HAYATE_BIND=127.0.0.1`。SQLite 位于命名卷 `hayate-data` 内的 `/data/hayate.db`。备份时先停止服务再复制整个数据目录，保留 WAL 文件。更新时执行同一条构建命令，勿删除卷。

按内网需求，网页和客户端均不做身份认证。可访问端口的设备能注册、读取和修改任务，请在网络侧限制来源，勿直接映射公网。客户端只能接收本地快照中的目标与固定测试类型，服务端不能传入执行命令或会话提供器路径。

## 接入 OpenWrt

1. 用 `opkg print-architecture` 或 `apk --print-arch` 确认架构，取同一架构下的两个安装包。24.10 使用 IPK，25.12 使用 OpenWrt APK。LuCI 依赖 luci-base、rpcd、jshn。
2. 将两个包上传到路由器独立目录。使用匹配的包管理器安装。
3. 在 LuCI「服务 → Hayate 网络测速」填写控制中心 IP、端口，启用并保存应用。保留路由器原有 LuCI 登录。首次启动将随机设备 ID 持久化到 UCI，同一 ID 不能克隆给其他路由器。
4. 登录控制台的客户端页面，指定本地节点和出口组。新设备默认不自动发起流量。选「自动编排」预览时间，确认应用后每天执行一次。也可在设备设置单独开启每日任务。

```sh
# OpenWrt 24.10
opkg install ./hayate-agent*.ipk ./luci-app-hayate*.ipk

# OpenWrt 25.12，仅在系统已信任与 frp-admin 相同的公钥时执行
apk --no-network add ./hayate-agent*.apk ./luci-app-hayate*.apk

# 排障
/etc/init.d/hayate status
ubus call hayate status
logread -e hayate
```

Agent 主动连接 `ws://控制中心:8585/api/v1/agent/ws`，每 4 秒交换一次状态，控制台 45 秒未收到心跳显示离线。服务端按北京时间把所选设备均分在同一天的窗口内，最小间距一分钟。出口组为空表示独立出口。分组相同或目标 IP 与端口相同的任务互斥。手动任务在同设备优先排队，10 分钟未领取则过期。每日任务可以在当天剩余窗口补测，执行中断最长占用 120 秒。

计划时刻是允许执行的起点。控制中心每 5 秒调度一次，临近分钟结束时应用计划，或设备恢复上线时，补测任务可能与下一时段一起排队。共享线路的设备请填写相同出口组。需要所有任务依次执行时，将全局并发设为 1。

控制中心离线时可从 LuCI 单测，此时无法协调其他设备的占用。报告存放于 `/tmp/hayate/outbox.json`，重连后按任务 ID 补报，最多保留 64 条待报结果。默认可跨进程重启，路由器断电会清除临时目录。LuCI 中的出口设备接受 Linux 设备名，例如 `pppoe-wan`，留空使用默认路由。

## 节点目录和本地会话

目录字段为 name、source、carrier、province、city、host_ip、port。端口为字符串，source 为 cnspeed。节点 ID 使用 IP 和端口组成，查找入口位于 `internal/catalog/catalog.go`。手工更新快照后要重建并同步升级服务端与客户端，节点数量发生变化时也要更新快照回归断言。未实现动态目录获取。

带宽测试使用本机管理员部署的 `/usr/libexec/hayate-session`。仅在取得可用会话接口后启用。它接收当前节点 IP、端口、出口设备名三个参数，须在 10 秒内将对应节点的有效短期会话值写入标准输出，失败返回非零值。路径只接受本机启动参数，输出不记录在报告。没有提供器时，可直接单测 TCP 时延。不要把长期凭据写入节点库或固件。

上下行适配器使用 HTTP 单连接，默认每方向 8 秒、512 MiB 应用数据上限。下载统计实际读取的响应字节，上传统计得到成功响应的完整请求体字节，不含重传、协议开销或最后未确认的数据。应用速率为传输计数除以耗时，不能与官方 App 的多连接算法等同。包含带宽测试的计划若缺少有效会话会标为失败，同时保留可用的 TCP 指标。

## 本地开发与检验

需要 Go 1.24 或更新版本、Node 22.12+ 或 24、Python 3.11+ 和 OpenSSL。构建脚本从仓库根目录执行。

```sh
npm --prefix web ci
npm --prefix web run build
go test ./...
go vet ./...
go build -o hayate-server ./cmd/hayate-server
go build -o hayate-agent ./cmd/hayate-agent
./hayate-server -listen 127.0.0.1:8585 -data ./data
```

开发前端时可另开终端运行 `npm --prefix web run dev`。测试通过进程内临时节点和独立 SQLite 库验证，未向目录中公网地址发送测试流量。

```sh
python3 openwrt/package.py ipk --arch x86_64
python3 openwrt/check.py out/ipk
```

支持的架构见 `openwrt/package.py` 中的 ARCHES。输出位于 `out/ipk/<架构>/`。签名要求见 [OpenWrt 签名说明](openwrt/SIGNING.md)。

## ReleaseHub 更新和发布

应用标识为 `hayate`，通道为 `stable`，ID 为 `app_ef71f9d64e96f3d070922dcde44b867e`。默认源为 [ReleaseHub](https://unraid.111808.xyz:8098)，接口见 [客户端契约](https://unraid.111808.xyz:8098/api/docs/ai-integration.md) 和 [OpenAPI](https://unraid.111808.xyz:8098/api/docs/openapi.json)。全程使用 UTF-8 和 HTTPS。不需要登录或传递令牌。

**首次安装**请从[发布清单](https://unraid.111808.xyz:8098/api/v1/apps/hayate/releases)中下载对应架构和包管理器的 ZIP。OpenWrt 的 APK 是 Linux 软件包，与 Android 无关。APK 公钥迁移步骤见 [SIGNING.md](openwrt/SIGNING.md)。控制中心离线部署包的公开版默认绑定本机，内网发布时请通过 HAYATE_BIND 指定实际 LAN 地址。

**客户端更新**位于 LuCI 服务菜单的 Hayate 页面，展开「关于 Hayate · 软件更新」。可在设置中修改 HTTPS 更新源，保存后生效。选择检查更新，阅读更新说明，确认后下载并安装。必需更新会显示提示。回退需人工处理。首次手工安装没有 ZIP 摘要时，更新器会提示首次同步。此后只在包管理器成功后原子写入 `/etc/hayate/installed.json`，包含版本、修订、附件 ID 和完整 ZIP 的 SHA-256。更换手工安装包时请备份并移走旧的身份文件，再执行首次同步。

检查接口使用 `os=openwrt`、设备实际架构、`package=zip` 和 `variant=apk` 或 `ipk`。只下载确认时返回的不可变地址，校验长度、包摘要、ECDSA 签名和内部文件摘要。检查期间目标发生变化时须重新确认。更新器拒绝未确认身份、匹配冲突、跨站重定向和错误签名。网络错误、限流或服务端故障有限次退避重试。校验失败不会启动安装。原生包管理器处理安装，建议先备份配置，无法保证断电或多包安装中断时自动回滚。只安装 Agent 的设备可用 `hayate-agent update check`、`hayate-agent update status` 和 `hayate-agent update install <检查返回的sha256>`，均在路由器本地执行。仅安装 Agent 时跳过 LuCI 包。

**显式发布**可手动运行 OpenWrt packages 工作流，选择 `publish_hub`。普通打包不会发布。也可以在本机准备 10 个架构的 `out/ipk`、`out/apk` 和两个 Docker 镜像归档后，核对 [RELEASE.md](RELEASE.md) 并运行下列命令。Python 需要 3.11+，另需 OpenSSL 和 curl。发布前应核对下载的 Actions 归档及各架构 SHA256SUMS。

```sh
export OPENWRT_APK_KEY_FILE="$HOME/.hayate-signing/apk.pem"
python3 packaging/deploy.py
python3 packaging/releasehub.py bundle
HAYATE_TEST_BUNDLE="$PWD/out/releasehub/hayate-x86_64-ipk.zip" go test ./internal/update -count=1
python3 packaging/releasehub.py publish
# 只验证已发布附件
python3 packaging/releasehub.py verify
```

脚本将 `RELEASE.md` 作为 notes，按稳定文件名、同版本 `overwrite=true` 和 `mode=merge` 公开发布。随后匿名检查每种平台，重新下载并比较全部文件字节。可通过 RELEASEHUB_URL 改写发布目标。发行包只包含 OpenWrt 客户端、公钥和部署包，私钥和原始源码不上传到 Hub。公开服务允许匿名发布，更新器只接受内嵌公钥签发的更新清单。控制中心由运维人员按 Docker 部署流程升级。

## 主仓库与 Actions

主仓库为 `origin`。构建远端为 `https://github.com/dixtdf/hayate.git`。本地名称分别为 origin 和 github。不要直接从私有工作区推送完整历史至公开仓库。公开构建副本使用独立历史，并把部署地址替换为回环地址。外发前确认用户提供的节点快照可公开分发，任何私钥、数据库、开发环境文件都不应进入提交。

- check.yml 在推送和 PR 上执行 Go、Web、IPK 和 Compose 冒烟测试。测试客户端退出后会删除并重建容器，验证 SQLite 命名卷中的注册记录仍在。
- openwrt.yml 支持手动运行或 v 开头的标签。先生成并检查 IPK，再单独运行签名受限的 APK 作业。缺少同钥私钥时 APK 作业退出，已完成的 IPK 仍保留在 Actions 产物中。
- docker.yml 可手动构建或使用 v 开头的标签，发布 linux/amd64 和 linux/arm64 至 ghcr.io/dixtdf/hayate。完成发布后可将 HAYATE_IMAGE 设为该镜像的明确标签，使用 `docker compose pull && docker compose up -d --no-build`。工作流也会用 `packaging/deploy.py` 生成离线部署包，保存在 hayate-offline 产物中。

实际验收范围见 GOAL.md。
