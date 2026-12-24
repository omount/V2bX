# V2bX

[![](https://img.shields.io/badge/TgChat-UnOfficialV2Board%E4%BA%A4%E6%B5%81%E7%BE%A4-green)](https://t.me/unofficialV2board)
[![](https://img.shields.io/badge/TgChat-YuzukiProjects%E4%BA%A4%E6%B5%81%E7%BE%A4-blue)](https://t.me/YuzukiProjects)

A V2board node server based on multi core, modified from XrayR.  
一个基于多种内核的V2board节点服务端，修改自XrayR，支持V2ay,Trojan,Shadowsocks协议。

**注意： 本项目需要搭配[修改版V2board](https://github.com/wyx2685/v2board)**

## 特点

* 永久开源且免费。
* 支持Vmess/Vless, Trojan， Shadowsocks, Hysteria1/2多种协议。
* 支持Vless和XTLS等新特性。
* 支持单实例对接多节点，无需重复启动。
* 支持限制在线IP。
* 支持限制Tcp连接数。
* 支持节点端口级别、用户级别限速。
* 配置简单明了。
* 修改配置自动重启实例。
* 支持多种内核，易扩展。
* 支持条件编译，可仅编译需要的内核。

## 功能介绍

| 功能        | v2ray | trojan | shadowsocks | hysteria1/2 |
|-----------|-------|--------|-------------|----------|
| 自动申请tls证书 | √     | √      | √           | √        |
| 自动续签tls证书 | √     | √      | √           | √        |
| 在线人数统计    | √     | √      | √           | √        |
| 审计规则      | √     | √      | √           | √         |
| 自定义DNS    | √     | √      | √           | √        |
| 在线IP数限制   | √     | √      | √           | √        |
| 连接数限制     | √     | √      | √           | √         |
| 跨节点IP数限制  |√      |√       |√            |√          |
| 按照用户限速    | √     | √      | √           | √         |
| 动态限速(未测试) | √     | √      | √           | √         |

## TODO

- [ ] 重新实现动态限速
- [ ] 完善使用文档

## 软件安装

### 一键安装

```
wget -N https://raw.githubusercontent.com/wyx2685/V2bX-script/master/install.sh && bash install.sh
```

### 手动安装

[手动安装教程](https://v2bx.v-50.me/v2bx/v2bx-xia-zai-he-an-zhuang/install/manual)

## 构建
``` bash
# 通过-tags选项指定要编译的内核， 可选 xray， sing, hysteria2
GOEXPERIMENT=jsonv2 go build -v -o build_assets/V2bX -tags "sing xray hysteria2 with_quic with_grpc with_utls with_wireguard with_acme with_gvisor" -trimpath -ldflags "-X 'github.com/InazumaV/V2bX/cmd.version=$version' -s -w -buildid="
```

## 配置文件及详细使用教程

[详细使用教程](https://v2bx.v-50.me/)

## 免责声明

* 此项目用于本人自用，因此本人不能保证向后兼容性。
* 由于本人能力有限，不能保证所有功能的可用性，如果出现问题请在Issues反馈。
* 本人不对任何人使用本项目造成的任何后果承担责任。
* 本人比较多变，因此本项目可能会随想法或思路的变动随性更改项目结构或大规模重构代码，若不能接受请勿使用。

## 赞助

[赞助链接](https://v-50.me/)

## Thanks

* [Project X](https://github.com/XTLS/)
* [V2Fly](https://github.com/v2fly)
* [VNet-V2ray](https://github.com/ProxyPanel/VNet-V2ray)
* [Air-Universe](https://github.com/crossfw/Air-Universe)
* [XrayR](https://github.com/XrayR/XrayR)
* [sing-box](https://github.com/SagerNet/sing-box)

## Stars 增长记录

[![Stargazers over time](https://starchart.cc/wyx2685/V2bX.svg)](https://starchart.cc/wyx2685/V2bX)

### Grant metering pilot (default off)

Only enable this on one **single-core Xray VLESS** node after its API pilot
has been enabled. Set `ApiConfig.GrantSpoolDir` to an absolute persistent
private directory, unique to this API instance. Use one writer per node ID.
A container must mount this directory across restarts. Use a 1–29 second pull interval and a 1–30 second push interval.
A node is eligible only after a subsequent poll confirms the last successfully
applied revision via `X-Grant-Applied` with no pending batches. A failed checkpoint, missing spool or
45 seconds without a successful checkpoint and flush suppresses this header
even if user polls continue to succeed. Restart to change the node configuration in this mode.
Omitting the directory retains the legacy UID reporting path.

* A full `/api/v1/server/UniProxy/user` snapshot must echo
  `X-Grant-Protocol: 1` and supply a strictly increasing `X-Grant-Revision`.
  Both requests use `grant_version=1`, the protocol header and the regular
  node authentication. Every credential requires a grant and Unix lease expiry.
* The Xray collector persists raw per-grant deltas to disk before subtracting
  them from the counters, including during credential removal. It sends the
  oldest pending batch to `/api/v1/server/UniProxy/grant-push` until HTTP 200
  includes the matching `batch_id` and `status: ok`. Never clear the spool
  to resolve a failed ack. Restart after preserving the spool and fixing the
  upstream problem. Unsampled memory counters are not crash durable.
* Leases are checked locally once per second. A stale user feed or unconfirmed
  metering for 120 seconds removes access. These are scheduling targets, not a
  strict byte ceiling. Sing, Hy2, multi-core selectors and unrestricted
  fallback access are excluded.

### Restricted fallback pilot

Use a dedicated Xray VLESS node with the grant settings above and
`ApiConfig.FallbackOnly` set to true. Disable VLESS fallback forwarding.
Both sides of the user feed must send `X-Grant-Fallback: 1`. Every user must
have `fallback: true` and a nonempty `fallback_domains` array of exact
lowercase ASCII DNS names. Failed refreshes revoke the active snapshot.
Changes to a user's allowlist disconnect their existing sessions.

Clients must send domain destinations over TCP 443 with matching visible TLS
SNI. IP destinations, UDP, ECH (including GREASE) and wildcard policies are
unsupported. The node uses the system resolver, rejects mixed private/public
answers and pins the validated address to its own freedom outbound. Use a
trusted resolver and origins that enforce SNI and HTTP authority agreement.
The encrypted HTTP Host and URL are invisible to the node. Exclude shared
origins allowing cross-host routing, open proxies and relays. Verify login,
support, payment and unrelated-site denial through a real tunnel before rollout.

Run with `GOEXPERIMENT=jsonv2`: `go test ./api/panel ./core/xray ./core/xray/app/dispatcher ./node -run 'TestGrant|TestLease|TestFallback' -count=1`.
Tests that perform external ACME registration require the explicit
`acme_integration` build tag.

### Grant quota

Upgrade the API schema and node together. Managed nodes negotiate `X-Grant-Quota: 1` and request payload bytes via `POST /api/v1/server/UniProxy/grant-credit`. Each grant shares its allowance across connections and both directions. The durable grant-push batch includes unused bytes in `returned`. Replay the same batch until acknowledged. The API releases any remaining balance 45 seconds after grant expiry on a five-second sweep. Late batches for recovered grants are acknowledged without debiting the user. A failed write returns credit locally. A successful write measures forwarding, not a client read.
