# MiniDouyin 后端

基于 Go + Gin + gRPC + MySQL + Redis 的短视频后端（微服务架构）。

## 服务与端口

| 服务 | 默认端口 | 启动入口 |
|---|---|---|
| douyin-api（HTTP 网关） | 8080 | `go run ./douyin-api/cmd` |
| base-service（用户/视频） | 8887 | `go run ./base-service/cmd` |
| favorite（点赞） | 8881 | `go run ./interaction-service/server/favorite` |
| comment（评论） | 8882 | `go run ./interaction-service/server/comment` |
| social-service（关注/私信） | 8886 | `go run ./social-service/cmd` |

## 目录结构

```
common/
  config/      统一配置（.env 加载、必填项校验）
  constant/    跨服务公共常量
  errcode/     统一业务状态码
  redisutil/   Redis 计数读取/增减/定时回写（Pipeline + Lua + 分布式锁）
douyin-api/    HTTP API 网关（Gin）、鉴权中间件、敏感词过滤
base-service/  用户注册/登录/详情、视频发布/列表/视频流
interaction-service/  点赞与评论服务
social-service/       关注关系与私信服务
init.sql       MySQL 建表与索引
BUGS.md        问题修复记录与验证
```

## 本地启动

1. 初始化数据库：

```bash
mysql -uroot -p123456 --default-character-set=utf8mb4 < init.sql
```

2. 准备配置：复制 `.env.example` 为根目录 `.env` 并填写（`.env` 不提交到 git）：

```dotenv
MYSQL_DSN=root:123456@tcp(127.0.0.1:3306)/douyin?charset=utf8mb4&parseTime=True&loc=Local
JWT_SECRET=换成一个随机长密钥
WORD_FILTER_FILE=pub_sms_banned_words.txt
```

`MYSQL_DSN` 和 `JWT_SECRET` 为必填项，缺失时启动直接报错退出。其余配置见 `.env.example`。

3. 启动五个服务（项目根目录执行）：

```bash
go run ./base-service/cmd
go run ./interaction-service/server/favorite
go run ./interaction-service/server/comment
go run ./social-service/cmd
go run ./douyin-api/cmd
```

4. 验证：`GET http://127.0.0.1:8080/douyin/feed/`。

## 前端（Vue 3 + Vite）

前端代码统一放在 `frontend/` 目录：

```bash
cd frontend
npm install
npm run dev      # 开发服务器 http://127.0.0.1:5173
npm run build    # 生产构建输出到 frontend/dist
```

开发模式下 Vite 会把 `/douyin` 和 `/media` 代理到 `http://127.0.0.1:8080`，先启动五个后端服务再打开前端即可。

页面功能：登录/注册（含退出登录）、推荐视频流（视频播放、点赞、评论、关注作者）、发布视频（本地上传）、个人主页（作品/喜欢/关注/粉丝/好友）、关注/取关、私信聊天（好友列表 + 消息轮询）。

## 说明

- 视频上传默认使用本地存储（`STORAGE_MODE=local`，文件保存在 `UPLOAD_DIR`，经 API `/media` 静态访问）；如需七牛云存储，设置 `STORAGE_MODE=qiniu` 及 `QINIU_*` 环境变量。
- 登录/注册返回 JWT token，同时写入 Redis（登录 24h / 注册 30 天）；请求通过 `?token=...` 携带；退出登录调用 `POST /douyin/user/logout/`。
- 时间字段统一为 Unix 毫秒级 BIGINT（`init.sql` 顶部有约定说明）。
