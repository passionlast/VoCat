# Vocat 0.4.10：Debian x86_64 + USB CCID 的 2degrees 激活实验

本分支基于 Vocat `v0.4.10`（`d7c9d1d`），为已写入实体 eUICC 的 2degrees Profile 添加实验性兼容支持。无需 EC20；Vocat 现有 PC/SC 后端可通过 USB CCID 读卡器调用卡内 AKA 鉴权。

代码测试不能验证运营商是否接受首次激活。必须用你自己的卡实测，并以 2degrees 账户从 Pre-Use / pending activation 变为 Active 为准；IMS 注册成功、SIP 200 OK 或呼叫瞬间挂断都不能单独证明激活成功。

## 修改内容

- 为 IKEv2 增加 PRF HMAC-SHA-512（7）、AUTH HMAC-SHA-512-256（14），以及对应密钥派生、校验和。
- Linux XFRM 和用户态 ESP 均支持 `hmac-sha2-512-256`：64 字节认证密钥、32 字节截断校验值。
- 2degrees 专用 IKE/ESP 提案为 AES-256-CBC + SHA-512，IKE 使用 DH Group 2。其他运营商的提案顺序保持原有行为。
- 2degrees 配置不发送 `P-Access-Network-Info`，与 NekokoLPA2 的运营商 profile 未要求 PANI 的行为一致；这不改变承载网络实际经过 Wi-Fi/ePDG 的事实。
- 识别归属 PLMN `53024` 且 ICCID 前缀为 `896424` 的 SIM，使用 `epdg.ims.2degrees.net.nz`、IMS AES-CBC、iPhone User-Agent、GSMA IMEI 格式的 `+sip.instance`、`P-Early-Media: supported`。
- 没有 IMEI 的 CCID 使用 Vocat 已有的零 IMEI 兼容值。`Cellular-Network-Info` 使用 NekokoLPA 源码中的归属 PLMN + 七位零小区占位格式：`53024` + `0000000`。它不是测得的真实小区信息。
- 兼容标准 P-CSCF 配置属性 20/21 与 Apple 旧属性 16384/16386。
- 仅恢复匹配上述配置的 SIM 手动呼出 `200`。其他号码、其他运营商、蜂窝 AT 拨号、Telegram 拨号及自动拨号任务继续使用原有禁用逻辑。
- 新增“语音检测 → 2degrees 激活”窗口，提供设备选择、拨号、SIP 状态、挂断、音频收听和数字键盘。通话最长五分钟；关闭窗口不挂断，重新打开可恢复当前设备的通话。
- 音频仅协商当前 Vocat 能编解码的 G.711 PCMA/PCMU。按键优先使用 SIP INFO；明确返回 405/415/469/501 时回退至 G.711 带内双音。SIP 超时不自动重发按键，避免重复输入。此实现未协商 RTP telephone-event，也不声称具备 AMR 双向编解码。

## 1. 获取可执行文件

进入本 Fork 的 Actions，选择分支 `chatbox/2degrees-activation` 的 **2degrees Debian build** 成功运行，下载 artifact `vocat-0.4.10-2degrees-linux-amd64`。解压后包含：

- `vocat-linux-amd64`
- `SHA256SUMS`

将两个文件传到 Debian 同一个目录，例如：

```sh
scp vocat-linux-amd64 SHA256SUMS 用户名@虚拟机IP:/tmp/
```

在 Debian 验证：

```sh
cd /tmp
sha256sum -c SHA256SUMS
chmod +x vocat-linux-amd64
./vocat-linux-amd64 version
```

应显示 `0.4.10-2degrees`。也可自行构建：先在 `web` 运行 `npm ci && npm run build`，再在仓库根目录以 `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o vocat-linux-amd64 ./cmd/vocat` 构建。

## 2. 确认你的 systemd 安装路径

```sh
sudo systemctl show vocat --property=ExecStart --no-pager
sudo systemctl cat vocat
```

官方脚本默认程序路径为 `/opt/vocat/bin/vocat`，数据库通常为 `/opt/vocat/data/vocat.db`，配置为 `/etc/vocat/env`（仓库示例服务可能使用 `/etc/vocat/vocat.env`）。以下命令适用于上述默认程序和数据目录；自定义安装先按实际路径调整。

## 3. 停服务、备份并替换

在数据库备份期间停止服务，防止复制到不一致的 SQLite 状态。无需重新运行安装脚本，也无需删除原有数据库或配置。

```sh
sudo systemctl stop vocat
backup_dir="/opt/vocat/backup-$(date +%Y%m%d-%H%M%S)"
sudo install -d -m 700 "$backup_dir"
sudo cp -a /opt/vocat/bin/vocat "$backup_dir/vocat"
sudo tar -czf "$backup_dir/config-data.tar.gz" -C / etc/vocat opt/vocat/data
sudo install -m 755 /tmp/vocat-linux-amd64 /opt/vocat/bin/vocat
sudo systemctl start vocat
sudo systemctl status vocat --no-pager
```

若备份命令失败，先解决备份问题再替换。备份包含账号及卡相关数据，请只保存在你控制的设备。浏览器刷新后版本应为 `0.4.10-2degrees`；必要时强制刷新缓存。

## 4. 读卡器和卡的准备

1. 将 USB CCID 设备直通给 Debian 虚拟机；宿主 Windows 与虚拟机不能同时占用它。
2. 确认 2degrees Profile 已下载到实体 eUICC 且已启用。手机内部 eSIM 不能通过外接读卡器访问；已经消费的 eSIM 激活二维码也不能假定可以再次下载。
3. Debian 需要 PC/SC 服务；如果 Vocat 已识别读卡器并读取 ICCID，通常不需要重装。尚未准备时：

   ```sh
   sudo apt update
   sudo apt install pcscd libccid
   sudo systemctl enable --now pcscd.socket
   ```

4. 关闭同时访问这张卡的其他 LPA/读卡程序。不要在呼叫期间切换 Profile 或拔卡。
5. 在 Vocat 设备列表选择该 PC/SC 读卡器，在卡策略中启用 WiFi Calling，并执行重连。观察运营商配置 ID 是否为 `2degrees-nz-53024`、ePDG 是否为 `epdg.ims.2degrees.net.nz`，等待 IMS Ready。

## 5. 手动拨打 200

1. 打开 **语音检测 → 2degrees 激活**。
2. 选择对应读卡器，默认先使用 **TEL 格式（phone-context）**，点 **拨打 200**。
3. 如果 TEL 格式仍收到 480 且账户未激活，可在结束当前通话后选择 **SIP 格式（user=phone）**，由你手动再试一次。两种格式都是同一个 200，只是 SIP Request-URI 的表示不同；备用格式用于比较核心网的号码解析行为，不保证能解除运营商策略限制。
4. 通话进入 active 或 early_media 且有可用 G.711 音频时，可点 **收听语音**。听到 IVR 要求后再按键，不预设所有 SIM 都需要相同输入。
5. 按需挂断。刷新 2degrees 账户，确认是否变成 Active；账户未变化就不能认定成功。

如果很快出现 SIP 403/488/5xx 或对端挂断，保留状态码与时间，检查后台。论坛作者曾报告秒挂后后台仍变为 Active，但这只是个案。

## 6. 排障

```sh
sudo journalctl -u vocat -n 200 --no-pager
sudo systemctl status pcscd.socket --no-pager
lsusb
```

- **没有读卡器**：先检查虚拟机 USB 直通、PC/SC 服务，以及宿主或其他程序是否占用。
- **仍命中 `ipcc-2degrees-53024`**：检查卡实际归属 PLMN、ICCID 前缀及本地运营商配置覆盖。新规则要求同时匹配 `53024` 与 `896424`，不会把其他 SIM 自动当成 2degrees。
- **NO_PROPOSAL_CHOSEN / unsupported integrity**：检查是否真正运行新二进制；旧版本不支持这里的 SHA-512 组合。
- **隧道建立却没有 P-CSCF**：记录配置回复属性；本分支同时支持标准与 Apple 旧属性。
- **IMS 未就绪**：先排查隧道、AKA、SIP 注册日志。拨号入口要求 IMS Ready；不会回退到蜂窝通话。
- **只有 AMR/AMR-WB**：此分支的双向音频只支持 G.711；不能通过添加一个配置值获得 AMR 编解码能力。
- **浏览器没有声音**：手动点收听；浏览器需要允许音频播放。此功能不需要麦克风授权。
- **按键超时**：先听提示再决定是否再按；超时可能表示网络已收到，程序不会自动重复发送。

分享日志前遮盖 IMSI、完整 ICCID、电话号码、认证信息和令牌。

## 7. 回滚

将下列目录替换为第 3 步实际创建的备份目录：

```sh
sudo systemctl stop vocat
sudo install -m 755 /opt/vocat/backup-实际时间/vocat /opt/vocat/bin/vocat
sudo systemctl start vocat
```

本分支没有引入数据库迁移；通常只需恢复旧二进制。官方更新脚本可能覆盖自定义程序，更新后需重新检查版本和此分支的兼容改动。

## 参考与验证边界

- 用户提供的论坛实测：https://forum.naixi.net/thread-17031-1-1.html
- NekokoLPA 2 配置：`iebb/NekokoLPA2` 的 `mobilecore/internal/vowifi/carrier/data/profiles/2degrees_nz.yaml`，以及 `imscore/register.go` 的蜂窝信息占位格式。
- 本分支包含 SHA-512 HMAC 标准向量、IKE/ESP 加密和篡改检测、运营商匹配、拨号限制、SIP 拒绝 ACK、网页拨号/按键/挂断测试。
- 本仓库维护者及自动化测试没有接触你的 SIM，也没有实测这张卡的首次激活；运行结果仍取决于运营商策略与实际网络。
