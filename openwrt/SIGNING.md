# OpenWrt APK 固定签名

Hayate 和 frp-admin 的新构建共用同一把 P-256 私钥。位置和恢复步骤见 [AGENTS.md](../AGENTS.md)。公钥副本为 `openwrt/frp-admin.pub`。公钥 SPKI DER 的 SHA-256 为 `4ef2852cf0c7993d1c07e92ebfa46f5cdc2d9d748e49b7bf17e270a55a387a14`。两个构建器在生成任何 APK 前都先校验参考公钥及私钥派生的公钥。缺失或不一致时退出。打包后再用 apk verify 验签。

## 首次安装与迁移

旧版 frp-admin v0.72.1-admin.9 使用临时签名。需要保留旧包回退能力时，请保留旧公钥。新公钥只需安装一次。先在具备 OpenSSL 的可信机器上核对上述指纹，切勿只依赖匿名发布站点的下载内容。把已核实的文件放入路由器 /tmp 后执行下列命令。

```sh
# 在可信机器上校验公钥
openssl pkey -pubin -in frp-admin.pub -pubout -outform DER | openssl dgst -sha256

# 在 OpenWrt 25.12 上用独立文件名保存，原有公钥不受影响
cp /tmp/frp-admin.pub /etc/apk/keys/frp-admin-shared.pem
apk verify ./hayate-agent.apk ./luci-app-hayate.apk
apk --no-network add ./hayate-agent.apk ./luci-app-hayate.apk
```

`sh openwrt/verify-release.sh /path/to/*.apk` 使用空信任目录和仅含新公钥的目录分别验证，前者必须被拒绝，后者必须成功。脚本无需私钥，不修改系统信任目录。旧版临时签名不会通过新公钥验证。

## 构建 Hayate APK

Linux 需要 fakeroot 和 OpenWrt 25.12 ImageBuilder 的宿主机 apk 工具。设置环境变量 `APK_TOOL` 为工具的绝对路径。不要将私钥放进仓库或构建产物。

```sh
export OPENWRT_APK_KEY_FILE="$HOME/.hayate-signing/apk.pem"
python3 openwrt/package.py check-key
python3 openwrt/package.py ipk --arch x86_64
fakeroot python3 openwrt/package.py apk --arch x86_64 --bin out/bin/hayate-agent-amd64
```

Actions 仅在签名步骤临时写入仓库 Secret `OPENWRT_APK_PRIVATE_KEY`，离开签名步骤时清理文件。IPK 更新包和 APK 更新包均使用同一身份签署 ZIP 内清单。首次手工安装 IPK 前请使用可信渠道校验签名，后续 LuCI 更新自动使用内嵌公钥。
