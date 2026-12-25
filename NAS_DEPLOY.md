# 血染钟楼 AI 说书人 — NAS 单容器公网部署指南

本方案将 **Vue 前端 + Go 后端 + WebSocket** 打包进 **单个约 30MB 的 Alpine 容器**，仅暴露一个 HTTP 端口（容器内 `8080`，默认映射 NAS `18080`），兼容 x86_64 与 ARM64 架构 NAS（群晖 DSM、飞牛 fnOS、威联通 QNAP、Unraid、通用 Linux）。

---

## 一、快速部署

### 方式 A：直接拉取 GitHub Actions 自动构建的 GHCR 镜像（推荐，NAS 零编译）

推送代码到你自己的 GitHub 仓库后，`.github/workflows/docker-nas.yml` 会自动跑完 Go 单测并构建 **`linux/amd64` + `linux/arm64`** 双架构镜像推送到 `ghcr.io/<你的用户名小写>/<仓库名小写>:latest`（无需额外配置 Secret，直接用内置 `GITHUB_TOKEN`）。

> 若你的 GitHub 仓库为**私有仓库**，在 NAS 首次拉取前需任选其一：
> * 在 GitHub 仓库右侧 **Packages → 包设置 → Change visibility** 改为 Public（镜像里不含任何 `.env` 密钥，公开镜像本身是安全的）；或
> * 在 NAS 终端执行一次 `echo <GitHub PAT> | docker login ghcr.io -u <用户名> --password-stdin`。

在 NAS 任意目录（如 `/volume1/docker/botc`）只需放 `docker-compose.ghcr.yml` 和 `.env.nas` 两个文件：

```bash
cp .env.nas.example .env.nas
# 编辑 .env.nas：填入 BOTC_IMAGE、JWT_SECRET、ACCESS_PASSCODE 和 OpenAI 兼容 API Key
vi .env.nas

# 拉取镜像并启动
docker compose -f docker-compose.ghcr.yml pull
docker compose -f docker-compose.ghcr.yml up -d
```

以后每次你向 GitHub `git push` 后，等 Actions 变绿，在 NAS 上执行两行即可 10 秒升级：
```bash
docker compose -f docker-compose.ghcr.yml pull && docker compose -f docker-compose.ghcr.yml up -d
```

---

### 方式 B：在 NAS 上直接用源码构建（适合内网无法直连 ghcr.io 时）

将整个项目目录上传（或 `git clone`）到 NAS（例如 `/volume1/docker/botc-auto-dm`），在 NAS 终端中执行：

```bash
cd /volume1/docker/botc-auto-dm

# 1. 创建配置文件并填写 JWT_SECRET / ACCESS_PASSCODE / 大模型 API Key
cp .env.nas.example .env.nas
vi .env.nas

# 2. 构建并后台启动单容器（首次构建约 1~3 分钟）
docker compose -f docker-compose.nas.yml up -d --build

# 3. 验证服务健康
curl http://127.0.0.1:18080/health
# 返回 ok 即启动成功
curl http://127.0.0.1:18080/v1/llm/health
# 看到 "enabled": true 即 AI 说书人已生效
```

---

## 二、配置公网域名反向代理（务必开启 WebSocket！）

前端生产构建已启用**全同源模式（same-origin）**：
* API 自动走当前域名的 `/v1/*`；
* WebSocket 自动走 `wss://<当前域名和端口>/ws`；
* 大厅的「扫码进房二维码」与「复制邀请链接」会自动带上你的公网域名（含非标端口如 `:8443`）。

按你使用的反代工具选一种配置：

### 1. 群晖 DSM 内置反向代理
1. 打开 **控制面板 → 登录门户 → 高级 → 反向代理服务器 → 新增**；
2. 来源：协议 `HTTPS`，主机名 `botc.你的域名.com`，端口 `443`（或家宽自定义端口如 `8443`）；
3. 目的地：协议 `HTTP`，主机名 `127.0.0.1`，端口 `18080`；
4. **切到「自定义标题」标签页 → 点击「新增」→ 选择「WebSocket」**（自动补齐 `Upgrade` 和 `Connection` 头，**不加这一步会一直显示未连接**）；
5. 切到「高级设置」，把代理读取超时调大为 `3600` 秒。

### 2. Lucky / Nginx Proxy Manager / 飞牛反代
* 目标地址填 `http://127.0.0.1:18080`（如反代和本服务在同一个 Docker 网络内则填 `http://botc-ai-storyteller:8080`）；
* 开启 **SSL / HTTPS**；
* **勾选「WebSocket 支持（WebSockets Support）」**。

### 3. Caddy（最简 3 行）
```caddyfile
botc.你的域名.com {
    reverse_proxy 127.0.0.1:18080
}
```

### 4. 标准 Nginx
```nginx
server {
    listen 443 ssl http2;
    server_name botc.你的域名.com;

    # ssl_certificate / ssl_certificate_key 按你的证书路径配置

    location / {
        proxy_pass http://127.0.0.1:18080;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;

        # WebSocket 必需配置
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection "upgrade";
        proxy_read_timeout 3600s;
        proxy_send_timeout 3600s;
    }
}
```

---

## 三、公网安全建议

1. **务必在 `.env.nas` 中设置 `ACCESS_PASSCODE`**：开启后，陌生人打开域名无法创建房间或消耗你的 OpenAI API 额度；朋友首次在首页输入一次口令即可自动记住。
2. **务必修改 `JWT_SECRET`**：用 `openssl rand -hex 32` 生成随机密钥。
3. **手机端 PWA 安装**：部署到 HTTPS 公网域名后，iPhone Safari（分享 → 添加到主屏幕）和 Android Chrome（右上角菜单 → 安装应用）都可以直接安装成独立全屏 App 图标。
4. **服务端历史战绩持久化**：全员历史战绩与胜率榜会自动落盘至容器内的 `/app/data/match_history.json`，并通过 Docker 命名卷 `botc_data` 持久化；执行 `docker compose pull && up -d` 升级镜像或重启 NAS 均不会丢失战绩。
