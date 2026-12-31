# OpenWrt APK 签名密钥

Hayate 和 frp-admin 从 2026-12-31 起共用一把固定 P-256 签名密钥。不要自动生成、覆盖或换钥。

- 本机私钥位于 `$HOME/.hayate-signing/apk.pem`，公钥位于同目录 `frp-admin.pem`。均由本机用户管理。
- GitHub 两个公开仓库 `dixtdf/hayate` 和 `dixtdf/frp-admin` 的 Actions 仓库 Secret 均名为 `OPENWRT_APK_PRIVATE_KEY`，内容是同一把 PEM 私钥。Secret 只能写入和使用，无法从 GitHub 下载原值。
- Git 只保留公钥和位置说明。内网仓库临时签名分支不作为密钥备份。不得把私钥、工作目录或凭据打入公开仓库、日志、制品或 ReleaseHub。
- Hayate 公钥为 `openwrt/frp-admin.pub`，frp-admin 公钥为 `packaging/openwrt/frp-admin.pub`。
- 公钥 SPKI DER 的 SHA-256 为 `4ef2852cf0c7993d1c07e92ebfa46f5cdc2d9d748e49b7bf17e270a55a387a14`。旧版 v0.72.1-admin.9 使用不同的临时密钥。旧版只需首次迁移时核对并导入新公钥。
- 本地构建使用 `OPENWRT_APK_KEY_FILE`。在 Git Bash 中执行下列命令，结果必须与以上指纹一致。私钥不存在或指纹不一致时停止签名，联系维护者恢复。

```sh
export OPENWRT_APK_KEY_FILE="$HOME/.hayate-signing/apk.pem"
openssl pkey -in "$OPENWRT_APK_KEY_FILE" -pubout -outform DER | openssl dgst -sha256
```

## Hayate 发布

内网主仓库为 origin，GitHub 构建镜像为 github。发布前检查 RELEASE.md。ReleaseHub 地址为 https://unraid.111808.xyz:8098，公开应用 hayate，ID 为 `app_ef71f9d64e96f3d070922dcde44b867e`。发布和更新验证见 README.md。节点快照由用户维护，勿自动覆盖。
