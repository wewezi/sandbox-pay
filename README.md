# Mintweft

沙箱支付系统，支持下单、收银台、退款、异步回调、项目令牌和团队权限。支付宝与 PayPal 接入真实沙箱 API；native 用于本地模拟或人工确认收款。

后端 Go + chi，存储 SQLite（纯 Go 驱动），前端 TypeScript + Lit + Vite。前端嵌入 Go 二进制，运行时只需一个服务进程。

## 页面预览

截图使用测试数据。

![支付总览：待核对退款、失败回调与交易统计](docs/images/payment-overview.png)

<details>
<summary>订单、回调与手机端</summary>

**订单与退款核对**

![订单列表：退款查询操作保持可见](docs/images/orders.png)

**回调异常与手动重发**

![重试已用完的回调记录与手动重发入口](docs/images/callbacks.png)

**手机端首屏**

<img src="docs/images/payment-overview-mobile.png" alt="手机端支付总览首屏" width="390">

</details>

## 运行

需要 Go 1.26.3+、Node.js 22.12+ 和 pnpm 12.18.0（版本在 `package.json` 中固定）。在项目根目录执行：

```sh
cp .env.example .env
node -e "console.log(require('node:crypto').randomBytes(32).toString('hex'))"
```

将生成的随机值填入 `.env` 的 `JWT_SECRET`，然后：

```sh
pnpm install --frozen-lockfile
pnpm build
go run . create-admin admin your_password
go run .
```

访问 <http://localhost:18080>。`create-admin` 默认创建超级管理员，同名账号会重置密码和角色。

## 配置

配置写入 `.env`，进程环境变量优先。完整选项见 [.env.example](.env.example)。

| 配置 | 默认值 / 用途 |
|---|---|
| `PORT` | `18080` |
| `DB_FILE` | `data/sandbox-pay.db`，相对路径按服务工作目录解析 |
| `CLIENT_URL` | 本地留空；对外访问时填写固定 HTTPS 地址 |
| `ENABLE_SANDBOX` | `true`，控制测试下单、场景模拟和数据重置 |
| `DEMO_DATA_MODE` | `false`；开启后暂停自动回调、场景任务、订单过期和维护任务 |
| `NOTIFY_ALLOW_PRIVATE_NETWORK` | `false`；向 localhost 或内网接收方回调时设为 `true` |
| `TRUSTED_PROXY_CIDRS` | 留空；经反向代理部署时填写可信代理来源网段 |

渠道凭证留空时，该渠道不可用，但服务可以启动：

| 渠道 | 配置 |
|---|---|
| 支付宝沙箱 | `ALIPAY_APP_ID`、`ALIPAY_PRIVATE_KEY`、`ALIPAY_PUBLIC_KEY` |
| PayPal 沙箱 | `PAYPAL_CLIENT_ID`、`PAYPAL_CLIENT_SECRET`；仅支持 `sandbox` |

支付宝通知需要可访问的 `CLIENT_URL`，本地联调可使用 HTTPS 隧道。native 收款信息仅用于展示，系统不自动核验银行到账。

## 开发

按上面的步骤配置 `.env` 后，在项目根目录执行：

```sh
pnpm install --frozen-lockfile
pnpm dev
```

`pnpm dev` 会先构建前端，满足 Go 内嵌静态资源的编译要求，再同时启动 Go 后端和 Vite 前端。按 `Ctrl+C` 或任意服务退出时，会一起停止两个服务。

也可以在两个终端分别启动（单独启动后端前需先执行一次 `pnpm build`）：

```sh
# 后端
pnpm dev:backend

# 前端
pnpm dev:frontend
```

前端默认地址为 <http://localhost:5173>，将 `/v1/api` 和 `/health` 代理到后端。代理默认跟随 `.env` 的 `PORT`，可用 `VITE_API_TARGET` 覆盖。本地开发保持 `CLIENT_URL` 留空。

## API

在后台「API令牌」页创建令牌，完整值仅在创建时展示。接入方使用 `Authorization: Bearer <apiKey>`。

- 接入文档与调试：`/developer`
- OpenAPI：`/v1/api/openapi.json`，源码见 [openapi.json](internal/routes/openapi.json)
- Node.js 示例：[developer_example.mjs](internal/routes/developer_example.mjs)

```sh
curl http://localhost:18080/v1/api/gateway/pay \
  -H 'Authorization: Bearer YOUR_API_KEY' \
  -H 'Content-Type: application/json' \
  -d '{"amount":1,"productName":"测试订单","payMethod":"native","externalOrderNo":"demo-001"}'
```

金额单位为人民币元。下单重试复用 `externalOrderNo`；同一项目内金额与渠道一致时返回原订单。查单使用 `/v1/api/gateway/query`，传入 `orderNo` 或 `externalOrderNo` 中的一项。

回调使用项目独立密钥，按原始请求体、时间戳和 nonce 验证 HMAC-SHA256，并按事件去重；参考 Node.js 示例。

### 退款与重试

退款调用 `POST /v1/api/gateway/refund`。同一次退款重试须复用 `orderNo`、`requestId` 和金额；`pending` 表示尚未确认成功。无上游流水号的未知结果超过 30 分钟时需人工核对，不能换新 ID 重发。

退款回执的 `refundedAmount` 和 `currency` 统一为人民币元及 `CNY`；PayPal 已完成的退款另返回 `foreignRefundedAmount`、`foreignCurrency`，表示实际退回的外币金额。提交前的校验或余额拆分失败返回 `errorCode=REFUND_NOT_STARTED`，可修改请求；明确退款失败返回 `errorCode=REFUND_FAILED`，可用新的请求 ID 重新发起；网络结果未知时继续使用原 ID 和原金额。

支付宝已验签的成功通知可补记本地已过期订单，收银台也会查询上游结果。PayPal 过期后的原回调链接只查询已绑定的上游订单并恢复已完成付款，不会发起新的扣款。

## 部署

```sh
pnpm build
go build -ldflags="-s -w" -o mintweft .
./mintweft
```

部署需要二进制、运行配置和持久化数据库；Windows 可输出为 `mintweft.exe`。通过 HTTPS 对外服务时设置 `NODE_ENV=production`、`CLIENT_URL` 和可信代理网段。

服务优先读取工作目录的 `web/dist/`，否则使用内嵌前端。更新前端后重新构建 Go。数据库启动时自动迁移，升级前备份数据库和配置；在线备份使用后台「运行维护」，不要在运行中只复制 `.db` 文件。

数据库版本 6 为退款保存固定的上游金额。升级会保留历史退款记录；无法从原订单核对外币退款历史时，后续退款需要先人工对账。CSV 导出使用独立只读连接中的固定快照，导出期间新增、删除或更名不会改变本次导出的内容。API 请求体最多 1 MiB，请求读取最长 15 秒。

## 演示数据

此命令会清空应用数据。先停止服务并备份，设置 `ENABLE_SANDBOX=true`、`DEMO_DATA_MODE=true`，再执行：

```sh
go run . seed-demo --replace
go run .
```

恢复正常联调时，将 `DEMO_DATA_MODE` 改为 `false` 并重启。

## 检查

Go 编译和测试需要前端构建产物：

```sh
pnpm build
pnpm test:frontend
go test ./...
go vet ./...
```

前端回归测试使用本机 Chrome 或 Chromium 验证实际构建页面，拦截测试 API，不访问业务数据库。可通过 `FRONTEND_TEST_CHROME` 指定浏览器可执行文件；CI 的 Ubuntu runner 使用预装 Chrome。

## 源码

- `internal/routes`、`internal/httpx`：chi 路由、鉴权和 HTTP 中间件。
- `internal/services`、`internal/db`、`internal/gateways`：业务、数据访问和支付渠道。
- `web/`：页面与组件；页面路径在 `web/services/router.ts` 和 `internal/routes/static.go` 登记。
- IP 归属地使用[离线数据](internal/geoip/data/README.md)。

[MIT License](LICENSE)。
