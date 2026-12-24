# MiniDouyin

基于 **Go + Gin + gRPC + MySQL + Redis** 的短视频后端微服务项目，配套 **Vue 3 + Vite** 前端，实现抖音核心功能：注册登录、视频流、视频发布、点赞、评论、关注/粉丝/好友、私信聊天。

## 技术栈

- **后端**：Go 1.26、Gin（HTTP 网关）、gRPC + Protobuf（服务间通信）、GORM（MySQL）、go-redis、RabbitMQ（事件驱动计数）、gorilla/websocket（私信实时推送）、JWT（HS256）、zap、PBKDF2 密码哈希、字典树敏感词过滤
- **数据库/缓存/消息**：MySQL 8、Redis 6+（计数 Hash + Lua 原子脚本 + Pipeline 批量读取 + 分布式锁定时回写）、RabbitMQ 3.13+/4.x（持久化队列 + Publisher Confirm + 手动 ACK + 死信队列 + 本地消息表兜底）
- **前端**：Vue 3（`<script setup>`）+ Vite，原生 CSS 深色短视频风格，无 UI 组件库依赖

## 架构与服务

```
浏览器 (Vue 3 / Vite :5173)
        │ HTTP /douyin/*、/media/*
        ▼
  douyin-api (:8080)  ── HTTP 网关：鉴权、参数校验、敏感词、转发 gRPC、/media 静态资源
        │ gRPC（共享长连接 + keepalive + 10s 超时）
        ├── base-service (:8887)         用户注册/登录/详情、视频发布/列表/视频流
        │                                + RabbitMQ 消费者（重算并更新 Redis 计数）
        ├── favorite (:8881)             点赞/取消点赞、喜欢列表（生产者）
        ├── comment (:8882)              评论发布/删除/列表（生产者）
        └── social-service (:8886)       关注/取关、关注/粉丝/好友列表、私信（生产者）
        │
        ├── MySQL（库名 douyin，建表见 init.sql；local_messages 本地消息表）
        ├── Redis（video:<id> / user:<id> 计数缓存，douyin-api 每 5 秒回写 MySQL）
        └── RabbitMQ（交换机 douyin.events → 队列 douyin.count.events → base-service 消费）
```

## 功能清单

### 后端接口（HTTP 网关，统一前缀 `/douyin`）

| 方法 | 路径 | 登录 | 说明 |
|---|---|---|---|
| POST | `/user/register/` | 否 | 注册（用户名/密码，JSON 或表单）；成功返回 user_id + token |
| POST | `/user/login/` | 否 | 登录，返回 user_id + token |
| POST | `/user/logout/` | 是 | 退出登录，删除 Redis 中 token 使其立即失效 |
| GET | `/user/?user_id=...` | 是 | 用户详情（含关注/粉丝/获赞/作品/喜欢计数、is_follow） |
| GET | `/feed/?latest_time=...` | 可选 | 视频流，按时间倒序游标分页（`next_time` 为毫秒时间戳） |
| POST | `/publish/action/` | 是 | 发布视频（multipart：token、title、data） |
| GET | `/publish/list/?user_id=...` | 是 | 用户发布列表 |
| POST | `/favorite/action/` | 是 | 点赞/取消点赞（action_type=1/2） |
| GET | `/favorite/list/?user_id=...` | 是 | 用户喜欢列表 |
| POST | `/comment/action/` | 是 | 发布/删除评论（action_type=1/2、video_id、comment_text/comment_id） |
| GET | `/comment/list/?video_id=...` | 可选 | 评论列表（带 token 时返回评论者 is_follow） |
| POST | `/relation/action/` | 是 | 关注/取消关注（to_user_id、action_type=1/2） |
| GET | `/relation/follow/list/?user_id=...` | 是 | 关注列表 |
| GET | `/relation/follower/list/?user_id=...` | 是 | 粉丝列表 |
| GET | `/relation/friend/list/?user_id=...` | 是 | 好友列表（互关，含最新消息与方向 msgType） |
| POST | `/message/action/` | 是 | 发送私信（to_user_id、action_type=1、content） |
| GET | `/message/chat/` | 是 | 聊天记录（to_user_id、pre_msg_time 毫秒增量） |
| GET | `/ws/?token=...` | 是 | WebSocket 长连接（私信实时推送，握手时校验 JWT + Redis） |

统一响应格式：

```json
{ "status_code": 0, "status_msg": "success", "...": "业务字段" }
```

业务状态码定义见 `common/errcode`：`0` 成功、`400` 参数/业务状态错误、`401` 未登录/过期、`403` 无权限、`404` 资源不存在、`500` 服务端内部错误。

### 前端页面（`frontend/`）

- 未登录可浏览推荐视频流；
- 登录/注册弹窗、退出登录（桌面侧栏、窄屏顶部栏、个人主页均可退出）；
- 推荐 Feed：视频播放、加载更多、点赞/取消赞、评论列表/发评论/删自己的评论、关注/取关作者、进入作者主页；
- 发布视频：选择本地视频 + 标题上传；
- 个人主页：资料、作品、喜欢、关注、粉丝、好友；
- 私信：好友列表、聊天记录、发送消息；登录后建立 WebSocket 长连接，收到 `new_message` 事件立即增量拉取新消息，WebSocket 断开时自动回退到 3 秒轮询并自动重连。

## 目录结构

```
douyin-api/              HTTP 网关（Gin）：路由、鉴权中间件、参数校验、gRPC 客户端、敏感词过滤
base-service/            用户与视频 gRPC 服务
interaction-service/     点赞（server/favorite）与评论（server/comment）gRPC 服务 + gorm-gen DAO
social-service/          关注关系与私信 gRPC 服务
common/
  config/                统一配置（.env 加载、环境变量、必填项校验）
  constant/              跨服务公共常量与提示文案
  errcode/               统一业务状态码
  mq/                    RabbitMQ 拓扑/发布/消费封装 + 本地消息表兜底重试
  redisutil/             Redis 计数读写、Lua 原子脚本、定时回写与分布式锁
frontend/                Vue 3 + Vite 前端
  src/api.js             后端接口封装
  src/components/        AuthModal / FeedView / VideoCard / CommentPanel / PublishModal / ProfileView / ChatView / Avatar
  src/App.vue            布局、登录态、页面切换
init.sql                 MySQL 建表与索引
.env.example             配置模板
BUGS.md                  问题修复记录与验证
```

## 本地启动

环境要求：Go 1.26+、Node.js 18+、MySQL 8、Redis、RabbitMQ（3.13+ / 4.x，本地可用 Docker 或 Windows 安装包，默认 AMQP 端口 5672）。

### 1. 初始化数据库

```bash
mysql -uroot -p --default-character-set=utf8mb4 < init.sql
```

### 2. 配置 `.env`

复制 `.env.example` 为项目根目录 `.env`（已被 `.gitignore` 忽略，不要提交），必填项：

```dotenv
MYSQL_DSN=root:你的密码@tcp(127.0.0.1:3306)/douyin?charset=utf8mb4&parseTime=True&loc=Local
JWT_SECRET=换成一个随机长密钥
```

其它常用配置（均有默认值，见 `.env.example`）：

| 变量 | 默认 | 说明 |
|---|---|---|
| `REDIS_ADDR` / `REDIS_PASSWORD` / `REDIS_DB` | `127.0.0.1:6379` / 空 / `0` | Redis 连接 |
| `RABBITMQ_URL` | `amqp://guest:guest@127.0.0.1:5672/` | RabbitMQ 连接串 |
| `WORD_FILTER_FILE` | `pub_sms_banned_words.txt` | 敏感词词库路径 |
| `STORAGE_MODE` | `local` | 视频存储：`local` 本地存储、`qiniu` 七牛云 |
| `UPLOAD_DIR` | `uploads` | 本地上传目录 |
| `MEDIA_BASE_URL` | `http://127.0.0.1:8080/media` | 本地媒体访问前缀 |
| `VIDEO_WORKERS` | `4` | 视频封面异步处理 worker pool 大小 |
| `FFMPEG_PATH` | `ffmpeg` | ffmpeg 可执行文件路径（可填绝对路径） |
| `QINIU_ACCESS_KEY` / `QINIU_SECRET_KEY` / `QINIU_BUCKET` / `QINIU_DOMAIN` / `QINIU_USE_HTTPS` / `QINIU_ZONE` | 空 / ... / `false` / `huabei` | 仅 `STORAGE_MODE=qiniu` 时需要 |
| `API_PORT` / `PPROF_ADDR` | `8080` / `127.0.0.1:6060` | API 端口 / pprof（设为 `off` 关闭） |
| `BASE_SERVICE_ADDR` / `SOCIAL_SERVICE_ADDR` / `FAVORITE_SERVICE_ADDR` / `COMMENT_SERVICE_ADDR` | `127.0.0.1:8887` 等 | 下游 gRPC 地址（同时作为服务监听地址） |
| `LOG_DIR` | `./log` | interaction-service 日志目录 |
| `WS_ALLOWED_ORIGINS` | 空 | WebSocket 额外允许的跨域 Origin（逗号分隔；同源和 localhost 默认允许） |

### 3. 启动 RabbitMQ

本地 Docker：

```bash
docker run -d --name rabbitmq -p 5672:5672 -p 15672:15672 rabbitmq:3-management
```

Windows 无 Docker 时安装 Erlang/OTP + RabbitMQ Server，确保 AMQP `5672` 端口可访问；管理页面 `http://127.0.0.1:15672`（默认 `guest/guest`，仅本机）。
RabbitMQ 未启动时业务写操作仍会提交 MySQL，事件会记录到 `local_messages` 等待重试协程补发。

Windows 本地便捷脚本（当前机器 RabbitMQ 安装在 `F:\tools`）：

- `scripts\start-rabbitmq.bat`：启动 RabbitMQ 并等待 5672 就绪
- `scripts\stop-rabbitmq.bat`：停止 RabbitMQ
- `scripts\start-all.bat`：一键启动 RabbitMQ + 5 个后端服务 + 前端（各自新开窗口，关闭窗口/Ctrl+C 停止）

浏览器访问地址、RabbitMQ 控制台账号、队列说明和日志路径见 [`scripts/README.md`](scripts/README.md)。

### 4. 启动后端（项目根目录，各开一个终端）

```bash
go run ./base-service/cmd
go run ./interaction-service/server/favorite
go run ./interaction-service/server/comment
go run ./social-service/cmd
go run ./douyin-api/cmd
```

### 5. 启动前端

```bash
cd frontend
npm install
npm run dev        # http://127.0.0.1:5173
```

Vite 开发服务器已配置代理：`/douyin` 和 `/media` → `http://127.0.0.1:8080`，先启动后端再打开前端即可。生产构建：

```bash
npm run build      # 输出 frontend/dist
```

## 关键设计说明

- **鉴权**：登录/注册签发 HS256 JWT 并写入 Redis（登录 TTL 24h、注册 30 天）；请求通过 `?token=...` 携带；API 中间件统一校验 JWT 签名/过期时间/`sub` 与 Redis uid 一致；退出登录删除 Redis token 立即失效。
- **Redis 计数**：点赞数、评论数、获赞数、喜欢数、关注/粉丝数先写 Redis Hash；生产者用 Lua 脚本原子完成“置脏标记 + HIncrBy”；`douyin-api` 每 5 秒抢分布式锁后用 SCAN 扫描脏 key，写 MySQL 成功后按快照条件复位脏标记（Lua），避免新操作被旧回写清标记丢更新；读取支持 Pipeline 批量查询和 MySQL 兜底。
- **MQ 事件驱动计数**：点赞/取消赞、评论新增/删除、关注/取关在同一个 MySQL 事务中写业务关系表和 `local_messages`，提交后直接发布到 RabbitMQ topic 交换机 `douyin.events`（Publisher Confirm + 持久化消息）；发布失败由各业务服务内的轻量重试协程扫描 `local_messages` 补发；`base-service` 常驻消费者从队列 `douyin.count.events` 拉取事件（手动 ACK，失败重试 3 次后进入死信队列 `douyin.dead.queue`），以 MySQL 关系表为事实源重算绝对计数并通过 Lua 写入 Redis（消费幂等：`mq:consumed:<event_id>`）；原有 5 秒 ticker 继续把 Redis 计数回写 MySQL 计数列。
- **视频上传与异步封面处理**：默认 `STORAGE_MODE=local`，上传请求内同步保存视频文件到 `uploads/videos/` 并写 `videos`（`status=0` 处理中）、更新 `work_count`、初始化 Redis 计数，同事务写 `local_messages(video.process)`，提交后发布到 RabbitMQ；`base-service` 内的固定 `VIDEO_WORKERS` 个 goroutine（worker pool）从 `douyin.video.process` 队列消费任务，调用 ffmpeg 截取封面到 `uploads/covers/`，成功后更新 `cover_url`、`status=1`（失败标记 `status=2`），视频本身在发布返回后即可播放，封面稍后出现；服务启动时还会为历史 `cover_url` 为空的本地视频补发一次处理事件。设置 `STORAGE_MODE=qiniu` 时保留同步上传视频+封面的七牛流程。
- **时间字段**：业务时间统一为 Unix **毫秒**时间戳 BIGINT（`videos.created_time`、`message.create_time`、`favorites.create_time`、`comments.create_date`）；`comments.deleted_at` 为 GORM 软删除 DATETIME。
- **错误处理**：API 层 HTTP 状态码区分 400/401/403/404/500，下游业务错误统一 HTTP 200 + body `status_code`；RPC 传输错误统一 HTTP 500 并返回；敏感词在 API 中间件与服务层双重校验。
- **数据库索引**：`user(name)` 唯一索引；`attention(user_id,to_user_id)` 唯一索引；`videos(created_time,video_id)` 支持视频流游标分页；`favorites(user_id,create_time,video_id)` 支持喜欢列表；`comments(video_id,deleted_at,create_date)` 支持评论列表；`message(user_id,to_user_id,create_time)` 支持聊天查询。
- **WebSocket 私信推送**：登录后前端连接 `ws://host/douyin/ws/?token=...`，`douyin-api/ws` 的 Hub 按 `uid -> 多条连接` 管理在线连接（支持多标签页/多设备）；握手调用 `util.VerifyToken` 校验 token，`CheckOrigin` 限制跨域来源；发私信成功后 API 给在线接收方推送 `new_message` 轻量通知，前端收到后立即调用增量聊天接口拉取 MySQL 中的真实消息；退出登录会关闭该用户所有连接；队列/连接读写各有独立 goroutine，服务端定时 Ping、客户端超时断开，断线前端指数退避重连并回退轮询。
- **登录重试限流**：`douyin-api/util/ratelimit.go` 基于 Redis ZSet 滑动窗口 + Lua 原子脚本（使用 Redis 服务端 TIME）；登录接口 `POST /douyin/user/login/` 按 IP 限制 10 次/分钟，防止暴力重试/撞密码；超限返回 HTTP 429 + `{"status_code":429,"status_msg":"请求过于频繁，请稍后再试"}` 和 `Retry-After` 响应头；Redis 异常时 fail-open 放行并记录 warn 日志；key 形如 `ratelimit:login:<ip>`。
- **日志脱敏**：API 访问日志中 `token`、`password`、`comment_text`、`content` 查询参数统一替换为 `REDACTED`，避免 JWT 等敏感信息泄漏到日志。

## 后续可扩展

- 列表分页上限与评论排序（当前 FavoriteList/VideoList/CommentList/MessageChat 首次全量返回）；
- 通知中心 / 私信 WebSocket 推送 / 视频异步处理（可复用现有 RabbitMQ）；
- 单元/集成测试包、Docker Compose 一键部署与 Nginx 托管前端；
- 私有化部署时使用 Docker Compose（mysql/redis/rabbitmq/5 个服务/nginx），通过环境变量注入配置，`uploads/` 挂载 volume。
