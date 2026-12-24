# 启动脚本与常用地址

## 启动 / 停止脚本

| 脚本 | 作用 |
|---|---|
| `start-rabbitmq.bat` | 启动 RabbitMQ（AMQP 5672 + 网页控制台 15672），并等待端口就绪 |
| `stop-rabbitmq.bat` | 停止 RabbitMQ |
| `start-all.bat` | 一键启动 RabbitMQ + 5 个后端服务 + Vue 前端（各自新开窗口） |
| `run-rabbitmq.bat` | 内部调用，设置 Erlang/RabbitMQ 环境变量并启动 RabbitMQ 服务 |

电脑重启后：双击 `start-rabbitmq.bat` 即可重新启动 RabbitMQ；或者直接双击 `start-all.bat` 启动整个项目。

## 浏览器地址

| 页面 | 地址 | 说明 |
|---|---|---|
| **RabbitMQ 管理控制台** | http://127.0.0.1:15672 | 账号 `guest`，密码 `guest`（仅本机可访问） |
| **前端页面** | http://127.0.0.1:5173 | 需要先启动后端服务 |
| **API 示例** | http://127.0.0.1:8080/douyin/feed/ | 视频流接口 |
| WebSocket 私信推送 | ws://127.0.0.1:8080/douyin/ws/?token=... | 登录后由前端自动建立，不需要浏览器直接打开 |
| pprof 性能分析 | http://127.0.0.1:6060/debug/pprof/ | 由 `PPROF_ADDR` 配置，设为 `off` 可关闭 |

## RabbitMQ 页面怎么看消息

进入 http://127.0.0.1:15672 后：

- **Queues and Streams**
  - `douyin.count.events`：计数事件消费队列（点赞/评论/关注）
  - `douyin.video.process`：视频封面异步处理队列（base-service worker pool 消费）
  - `douyin.dead.queue`：死信队列（消费失败超过 3 次的消息）
  - 点进队列 → **Get Messages** 查看消息内容（Ack Mode 选 `Nack message requeue true`）；**Purge** 清空队列
- **Exchanges**
  - `douyin.events`：业务事件交换机（topic），routing key 为 `favorite.like`、`video.process` 等
  - `douyin.dlx`：死信交换机
- **Connections / Channels / Consumers**：查看 `base-service` 消费者连接

正常消费并 ACK 后消息会从队列删除，所以平时队列为 0 是正常的。想看消息堆积：先停 `base-service`，再触发点赞/评论/关注，刷新队列页面看 Ready 数量。

持久化事件记录在 MySQL 表 `local_messages`：

```sql
SELECT id, event_type, status, retry_count, created_at, sent_at, payload
FROM douyin.local_messages ORDER BY id DESC LIMIT 20;
```

## 服务与端口

| 服务 | 端口 | 入口 |
|---|---|---|
| douyin-api（HTTP 网关） | 8080 | `go run ./douyin-api/cmd` |
| base-service（用户/视频 + MQ 消费者） | 8887 | `go run ./base-service/cmd` |
| favorite（点赞） | 8881 | `go run ./interaction-service/server/favorite` |
| comment（评论） | 8882 | `go run ./interaction-service/server/comment` |
| social-service（关注/私信） | 8886 | `go run ./social-service/cmd` |
| frontend（Vite 开发服务器） | 5173 | `cd frontend && npm run dev` |
| RabbitMQ AMQP | 5672 | 账号 `guest / guest` |

## 限流规则

登录重试限流（Redis 滑动窗口 + Lua，超限返回 HTTP 429 和 `Retry-After`）：

| 接口 | 维度 | 限制 | Redis key |
|---|---|---|---|
| `POST /douyin/user/login/` | IP | 10 次/分钟 | `ratelimit:login:<ip>` |

## RabbitMQ 安装与日志

- Erlang：`F:\tools\erlang`
- RabbitMQ Server：`F:\tools\rabbitmq\rabbitmq_server-4.4.2`
- 数据/配置/日志目录：`F:\tools\rabbitmq\data`
- 日志文件：`F:\tools\rabbitmq\data\log\rabbit@LAPTOP-M8RDA7D3.log`
- 环境变量（已通过 setx 持久化）：`ERLANG_HOME=F:\tools\erlang`、`RABBITMQ_BASE=F:\tools\rabbitmq\data`
- ffmpeg 便携版：`F:\tools\ffmpeg\ffmpeg-master-latest-win64-gpl\bin\ffmpeg.exe`（已写入 `.env` 的 `FFMPEG_PATH`）

查看日志：

```bash
tail -f F:/tools/rabbitmq/data/log/rabbit@LAPTOP-M8RDA7D3.log
```
