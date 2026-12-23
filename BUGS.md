# MiniDouyin Bug 清单（按模块分类）

> 扫描日期：2026-12-22（全项目手写 Go 代码 + `init.sql` 复查）
> 用途：集中修复时的唯一清单。修复后把对应条目标记 `[已修]` 并写验证方式。
> 优先级：**P0** 崩溃/鉴权绕过/数据写错·丢数据；**P1** 核心功能错误；**P2** 一致性/性能/安全加固；**P3** 工程化/清理。
> 状态：`[待修]` / `[已修]`。

---

## 修复进度（按模块）

### 1. douyin-api（2026-12-22 主体修复完成）

- **用户逐条确认保留**：API-01、API-02、API-03（含 .env 加载、四个服务地址 env 化及引用代码改造）、API-04、API-05、API-06、API-07、API-08（按保留处理）、API-09、API-10、API-11、API-12（含在中间件判空改动中）、API-13（handler 不再重复鉴权，取不到 uid 按内部错误 500 处理）、API-14（四个中间件复用 rejectSensitive/abortSensitive）、API-15（wordFilter 预编译正则 + findAll 合并重复逻辑）、API-16（findAll 修复重叠敏感词漏匹配 + 去重）、API-17（去掉拼音插入，只保留敏感词原文匹配）、API-18（新增 normalizeLetters 统一字母归一化，去掉正则清洗）。
- **2026-12-23 补齐 API 剩余项**：
  - API-24：注册/登录优先从 JSON 请求体 / 表单请求体读取 username/password，兼容旧 URL Query 写法（`readCredentials`）。
  - API-34：`VideoPublish` 改为通过 gRPC 调用 base-service 的 `VideoPublish`（PublishReq.Data 传文件字节，放宽 gRPC 消息到 220MB、上传超时 2 分钟）；API 层不再直接写 MySQL/调七牛/ffmpeg。
  - API-35：base-service 实现 `local`（默认，存 `UPLOAD_DIR`，经 API `/media` 静态访问）与 `qiniu`（环境变量 + `QINIU_ZONE` 可选 huabei/huadong/huanan/beimei/xinjiapo）两种存储；本地模式无 ffmpeg 时允许空封面继续；新视频初始化 Redis 计数。API 增加标题 UTF-8 校验。新增 `UPLOAD_DIR` 配置与 `/media` 静态路由。
  - API-47：interaction-service `FavoriteList` 服务层校验 token（无效返回 401 业务码），`user_id<=0` 时默认查询当前登录用户。
  - API-19（P3 审计/热更新）：非功能 bug，暂不处理。

- **已修**：API-01~06、API-08~16（API-17 拼音设计暂留、API-18 仅修 `scanner.Err()`/空行）、API-20~23、API-25~33、API-35（凭据改环境变量，机房仍 ZoneHuabei；本地存储模式留改造阶段）、API-36~58。
- **仍待处理（后续/改造阶段）**：API-19（审计/热更新，P3 增强，暂不处理）。其余 API 条目（含 API-24/34/35/47）均已修复。
- **主要改动**：
  - `globalinit/constant/common.go`：DSN/Redis/敏感词路径/七牛配置支持环境变量覆盖；新增上传大小/表单内存常量。
  - `global/global.go`：DB/Redis 连接失败直接启动失败；移除未用的 `GRPCSocial`/锁。
  - `globalinit/router.go`：新增 CORS 中间件；`util/authMiddleware.go`：校验 Redis token、解析 uid 并写入 gin.Context（`CurrentUID`）。
  - 路由 `router/user.go`：user detail、publish/list、relation/*、message/* 挂 `AuthMiddleware`；`PublishVideo`/`CommentMiddleware` 保留各自校验。
  - `util/middleware.go`：统一敏感词拦截、补 `return`、`WorldFilter==nil` 保护；`PublishVideoMiddleware` 用 `MaxBytesReader` 限制 200MB 并在读取标题前解析表单。
  - `util/wordFilter.go`：预编译正则、合并 Find 逻辑、修复重叠敏感词漏匹配、检查 `scanner.Err()`、空行跳过、`InitWordFilter` 返回 error。
  - `util/redisUtil.go`：重写。SCAN 替代 KEYS；缺字段/解析失败不写 0、不清脏标记；写库失败保留脏标记；只复位实际成功字段的标记；启动加载不覆盖 Redis 已有值；修 `GetVideoFavoriteAndCommentCount`/`GetUserAllUserData` 的 nil 指针与错误判断；生产端确保完整 Hash、先置脏标记再 HIncrBy；去掉 `DecreaseFollowCount` 多余 client 参数。
  - 新增 `api/clients.go`：全局共享 gRPC 客户端（base/social/favorite/comment）+ `rpcContext` 10s 超时，替换所有每请求 Dial/Close；删除 `util/grpcConnUtils.go`（坏的未用连接池）。
  - `api/user.go`、`api/video.go`、`api/favorite.go`、`api/comment.go`、`api/message.go`、`api/useraction.go`：参数校验、错误分支先 return 不访问 nil resp、HTTP 状态码与业务码分离（HTTP 200 + body status_code，参数错误 400、未登录 401、上游失败 500）；`VideoPublish` token 校验/临时文件安全命名与清理/七牛返回 error/ffmpeg 失败即返回/`result.Error` 检查/新视频初始化 Redis 计数；`VideoStream` 批量查 IsFavorite、去掉调试输出、非法 `latest_time` 返回 400。
- **验证**：`go build ./...` 通过；启动 5 个服务 curl 冒烟：随机 token 查详情返回 401、空参数注册 400、Feed 无 token 返回 5 条且带 alice token 时 `is_favorite` 与 `favorites` 表一致（[1,2,4,5] → true/true/false/true/true）、非法 `latest_time` 400、favorite/comment/relation/message 非法参数 400、无 token 401、publish/list 正常；测试后已停止临时服务。


---

## 0. 已修复 / 已完成的改动

- ✅ 编译修复：`interaction-service/dao/gen/gormGen.go`、`interaction-service/test.go`、`base-service/test/video_test.go`、`base-service/proto/favorite/favorite.pb.go`、`social-service/proto/favorite/favorite.pb.go` 的旧 import 路径改为 `demotest/...`；`go.mod` 升级 `golang.org/x/tools v0.54.0`、`go 1.26.0`。
- ✅ 本地配置：4 处 MySQL/Redis 地址改本地（root/123456@127.0.0.1:3306/douyin、127.0.0.1:6379 无密码）；`GRPCSocial` 笔误 `0.0.0.1` → `127.0.0.1`；`WordFilterFilePath` 指本地词库。新增 `init.sql`。
- ✅ `douyin-api/api/video.go` `VideoStream`：补 RPC err 判断（日志 + 500 JSON + return），删除空 `if err != nil {}`。
- ✅ `douyin-api/api/video.go` `VideoList`：补 Dial err 判断（defer 前）和 RPC err 判断（500 JSON + return）。
- ✅ `douyin-api/api/user.go` `GetUserDetail` / `UserRegister` / `UserLogin`：三个 RPC error 分支补 `return`（已用 base-service 关闭 + curl 验证返回单次 500 JSON 不 panic）。
- 说明：`base-service/handler/video.go` `VideoStream` 的 `pageSize` 当前工作区为 `5`（原提交为 `3`，Day 3 分页实验改过）；不在 bug 清单内，但修 bug 时注意当前值。

---

## 1. douyin-api

### 1.1 启动 / 全局 / 路由（`cmd/main.go`、`global/global.go`、`globalinit/*`、`router/*`）

- **API-01 [P0]** `global/global.go:59`：`DB, _ = gorm.Open(...)` 忽略错误，DB 连不上时后续请求在 `global.DB` 上 panic；应检查 error 并启动失败。
- **API-02 [P0]** `cmd/main.go:41`：`util.InitWordFilter()` 失败只打日志不阻止启动 → `WorldFilter == nil`，任何走敏感词中间件的请求 panic。应启动失败或兜底空过滤器。
- **API-03 [P2]** 配置硬编码：`global/global.go`、`globalinit/constant/common.go` 的 DSN/Redis/敏感词绝对路径 `F:/...`；应统一环境变量/配置文件。
- **API-04 [P2]** `global/global.go:27,75`：`GRPCSocial` 在 init 里 Dial 但业务接口（message/useraction）并没用它，仍每请求重新 Dial；`GRPCConnRWMutex` 声明未使用。应统一为共享客户端或删除。
- **API-05 [P3]** `globalinit/logger.go`：`zap.NewDevelopment()` 的 error 被忽略；使用开发 logger 且进程退出未 `Sync()`。
- **API-06 [P2]** `globalinit/router.go`：注释说加 CORS 中间件但实际没有配置任何 CORS；前端跨域（不经 Vite 代理/同源 Nginx 时）会被浏览器拦截。
- **API-07 [P3]** `cmd/main.go`：pprof goroutine 端口冲突只打日志（本地 6060 被占已复现）；无优雅退出、无 `context` 关闭逻辑。
- **API-08 [P2]** `util/grpcConnUtils.go`：`defer pool.Close()` 在函数返回前把池关闭，返回的连接已失效；`grpcpool.New/Get` 的 error 被忽略；函数实际未被使用。应删除或改为全局共享 client。
- **API-09 [P3]** `router/*.go`：鉴权中间件只挂在 favorite 路由；relation/message 路由无中间件，token 校验散落在下游 handler；与 README“api 层负责鉴权”不符。

### 1.2 鉴权 / 中间件 / 敏感词（`util/authMiddleware.go`、`middleware.go`、`wordFilter.go`）

- **API-10 [P0]** `util/authMiddleware.go:22-33`：`AuthMiddleware` 只判断 `c.Query("token") != ""`，不查 Redis/JWT，任意非空 token（如 `abc`）即可通过点赞路由的中间件。应校验 token 在 Redis 存在（后续可加 JWT 验签）并把 uid 注入 context。
- **API-11 [P2]** `util/middleware.go` 四个中间件：`c.Abort()` 后缺 `return`（当前靠 Gin 的 `abortIndex` 机制碰巧不继续执行，写法脆弱）；敏感词响应不统一（`UserRegister/PublishVideo/MessageAction` 返回 HTTP 200 + `status_code:"500"` 字符串；`CommentMiddleware` 返回 `CommentActionErrCode`；token 为空返回 401 `{"error":...}`）。
- **API-12 [P1]** `util/middleware.go:42,70,88,107`：`WorldFilter.FindWords*` 未判 `WorldFilter == nil`，词库加载失败时 panic。
- **API-13 [P2]** `util/middleware.go` `CommentMiddleware`：`uid` 用 `strconv.ParseInt` 忽略错误（坏数据变 uid=0）；handler 里又查一次 Redis；`CommentMiddleware` 注释写读请求头实际读 query。
- **API-14 [P2]** `util/middleware.go`：四个中间件逻辑重复，可抽公共函数；`errors.New("内容含有敏感信息！").Error()` 无意义分配；`CommentMiddleware` 对空 `comment_text` 不检查。
- **API-15 [P1]** `util/wordFilter.go`：`FindWords`/`FindWordsNoUserId` 每次调用都 `regexp.MustCompile`，且两函数完全重复；应包级预编译 + 合并。
- **API-16 [P1]** `util/wordFilter.go:142-147`：重叠敏感词漏匹配（词库 "ab"+"bc"，文本 "abc" 只命中 "ab" 后跳到 `i=j` 跳过 "bc"）；同时前缀词会重复命中（"ab","abc" 在 "abc" 返回两个）。
- **API-17 [P1]** `util/wordFilter.go:72-86`：拼音过滤误伤严重：`strings.Join(row, ", ")` 把多音字用 ", " 拼接，`insertWord` 又跳过非字母 → `"mi, mi"` 变 `"mimi"`，导致正常用户名 `mimi_test` 被拦；应重新设计拼音匹配（按整词拼音、不加分隔或单独索引）。
- **API-18 [P2]** `util/wordFilter.go`：`insertWord` 跳过非字母，`unicode.IsLetter` 把数字/标点抹掉（`"a1b"` 等价 "ab"）；`scanner.Err()` 未检查（超长行 >64KB 静默失败）；空行会 `root.isEnd=true`；正则标点集合不完整（emoji 等留在文本中打断匹配）。
- **API-19 [P3]** `util/wordFilter.go`：`SearchResult.UserID` 只进日志未落库；敏感词只匹配不替换/记录审计；词库只在启动加载，不能热更新。

### 1.3 `api/user.go`

- **API-20 [P1]** `GetUserDetail`：`ctx.JSON(200, gin.H{"status_msg": "success"})` 写死 `"success"`，即使 `resp.StatusCode != 0`（如 403/500）也返回成功文案。
- **API-21 [P1]** `GetUserDetail` / `UserRegister` / `UserLogin`：`grpc.Dial` 出错只打日志不 return，随后 `defer userConn.Close()` 在 `userConn == nil` 时会 panic；应判错返回 500（或改用全局共享 client）。
- **API-22 [P3]** 日志文案错误：`UserRegister` 和 `UserLogin` 的 Dial 日志写成 `[GetUserDetail]` / `调用【UserRegister】`；`UserLogin` 进入日志写 `开始调用【UserRegister】方法`。
- **API-23 [P2]** 三个接口每次请求都 `grpc.Dial` + `defer Close`，`context.Background()` 无超时；应共享长连接 client + 带超时 context。
- **API-24 [P2]** 注册/登录参数通过 URL Query 明文传递密码（POST 但读 `ctx.Query`），会被访问日志/代理记录；应改为表单或 JSON body。
- **API-25 [P2]** 三个接口均无输入校验（空用户名/空密码直接发给下游）；错误响应格式与成功响应不统一（无 `status_code/status_msg`）。

### 1.4 `api/video.go`

#### VideoPublish（上传）

- **API-26 [P0]** `VideoPublish` token 为空分支缺 `return`：写了 400 仍继续解析上传文件、传七牛、写库，最后还可能再写一次 200 JSON。
- **API-27 [P0]** `VideoPublish:206-211`：`value, err := global.RS.Get(token).Result()` 只判断 `value == "0"`；空/无效 token 得到 `value == ""` 进入 else，`Atoi("")` 得 0 → **未登录也能上传并插入 `user_id=0` 的视频**，最后 `UPDATE user WHERE id=''` 影响 0 行；Redis err 未检查；`value=="0"` 分支写完 401 也无 return。
- **API-28 [P0]** `VideoPublish:191-197`：`extractVideoFrame` 失败写 500 JSON 后缺 `return`，继续上传不存在的封面（`imagePath="err"`）并写库、再写 200。
- **API-29 [P0]** `VideoPublish:237,247`：`if result != nil` 恒真（`*gorm.DB` 永远非 nil），`global.DB.Create(&video)` 失败也返回“视频上传成功！”；应判 `result.Error`；`work_count` 更新失败只检查 `RowsAffected==0` 打日志，未检查 `r.Error`。
- **API-30 [P1]** `VideoPublish:183`：第一次 `qiniuUpload` 返回值被忽略（失败返回 `"err"` 不中止）；`imagePath = qiniuUpload(...)` 失败时把 `"err"` 当封面 URL 写库；`PlayURL` 手动拼写死域名，与 `qiniuUpload` 重复。
- **API-31 [P1]** 本地临时文件：上传文件名为 `时间戳 + "_" + handler.Filename`，客户端原名可含 `../`（路径穿越）、同秒同名覆盖、相对路径依赖进程 cwd；视频临时文件在函数末尾 `os.Remove`，但 `out.Close` 在 defer 里晚于 Remove（Windows 删不掉）且删除 err 被空 `if` 吞；封面 jpg **从未删除**；`LoadLocation` 失败提前 return 跳过清理。
- **API-32 [P1]** `ParseMultipartForm(32<<24)` 因前面 `FormValue("token")` 先触发默认 32MB 解析而实际不生效；只有内存阈值，无文件大小限制、无文件类型校验（任意文件都能走到 ffmpeg）。
- **API-33 [P2]** 新发布的视频没有初始化 Redis `video:<id>` Hash；后续被点赞时会产生残缺 Hash，定时回写可能把 `comment_count` 覆盖为 0（见 API-48 / COM-04）。应发布后初始化或写回逻辑兼容缺字段。
- **API-34 [P2]** 上传直接在 API 层写 MySQL（`videos` / `user.work_count`），没走 base-service gRPC，破坏分层；上传/截帧同步阻塞请求，可异步化。
- **API-35 [P2]** 七牛 accessKey/secretKey/bucket/域名/Zone 硬编码（原作者凭据，不可用），`UseHTTPS=false`；需要环境变量 + `local/qiniu` 存储开关。`extractVideoFrame` 依赖系统 PATH 有 ffmpeg。
- **API-36 [P3]** 返回体 `{"message":"视频上传成功！"}` 与其它接口 `{status_code,status_msg,...}` 不一致。

#### VideoStream（视频流）

- **API-37 [P1]** `VideoStream:306-316`：`latest_time` 用 `Atoi` 且忽略 error，`""`/`"abc"`/`"-1"` 都变 0 或负数；缺少参数校验；`fmt.Println("参数为空")` 调试残留。
- **API-38 [P1]** `VideoStream:324-329`：`grpc.Dial` 出错只打日志，`defer videoconn.Close()` 在 nil 时 panic；`context.Background()` 无超时；每请求 Dial/Close 且错误的日志文案写成 `[GetUserDetail]`。
- **API-39 [P1]** `VideoStream:373-388`：逐条视频查 `favorites`（N+1），且 `uid` 为空时仍查库；应一次 `WHERE user_id=? AND video_id IN (?)` 或在 base-service 返回时补全；查询错误只按 RowsAffected 判断。
- **API-40 [P2]** `VideoStream`：用 `global.RS.Get(token).Val()` 未检查 Redis err；`reqtime := int64(resp.NextTime)` 冗余转换；两处 `fmt.Println` 调试输出。
- **API-41 [P2]** `VideoStream`：`ctx.Query("token")` 把 token 原样传下游，invalid token 被当匿名；HTTP 始终 200（业务码在 body），其它接口却把业务码当 HTTP 状态码，风格不统一。

#### VideoList（发布列表）

- **API-42 [P1]** `VideoList`：每次请求 `grpc.Dial` + keepalive 参数（短连接上 keepalive 无意义）+ `context.Background()` 无超时；应共享 client。
- **API-43 [P2]** `VideoList`：`user_id` 未校验（空/非数字直接传下游）；成功响应业务码 0 但 HTTP 200，统一错误码问题同 API-41。

### 1.5 `api/favorite.go`

- **API-44 [P1]** `init()` Dial 失败直接 panic；全局 `conn` 未保存、进程退出无法关闭；`FavoriteList` 传入 gin `ctx` 作为 RPC context，无超时。
- **API-45 [P1]** `FavoriteList` / `FavoriteAction` 把业务状态码直接当 HTTP 状态码：`ctx.JSON(int(resp.StatusCode), ...)`，会返回 505/510 等非标准 HTTP 状态；错误分支返回 `{"error": ...}` 与成功响应结构不统一。
- **API-46 [P1]** `FavoriteAction`：`uid` ParseInt 错误被忽略；`FavoriteList` 用 `user_id` ParseInt 失败返回 HTTP 500 `{"error"}`；日志文案写成 `CommentAction`；params 非空/非数字校验不全。
- **API-47 [P2]** `FavoriteAction` 先由 `AuthMiddleware` 判非空再自己查 Redis，重复校验；`FavoriteList` 未使用 token（任何登录/未登录都可查任意用户喜欢列表），隐私/鉴权语义不明确。

### 1.6 `api/comment.go`

- **API-48 [P1]** `CommentAction`：`ctx.JSON(0, ...)` 把 HTTP 状态码传 0（非规范，依赖 Gin 容错）；成功 HTTP 状态与业务码混用；错误响应结构不统一；`CommentList` 同样用 `ctx.JSON(int(resp.StatusCode), ...)`。
- **API-49 [P1]** `CommentAction`：token 在中间件与 handler 查两次 Redis；`ParseInt(uid)` 错误忽略；`strconv.ParseInt(vidStr)` 错误日志 `%s` 传 int64 格式不对（vet 告警）；`fmt.Println(vidStr)` 调试残留。
- **API-50 [P3]** `CommentList`：token 为空只打 Error 日志（正常可选参数不该打 Error）；日志文案/参数缺失；传 gin ctx 给 RPC 无超时；`init()` Dial 失败 panic 且连接未关闭。

### 1.7 `api/message.go`

- **API-51 [P0]** `UserMessageAction:47-54` 与 `UserMessageChat:97-105`：RPC 出错时 `resp` 通常为 nil，错误分支却访问 `resp.StatusCode/resp.StatusMsg/resp.MessageList` → 空指针 panic。
- **API-52 [P1]** `UserMessageAction:25-32`：Dial 出错只打日志，`defer relationConn.Close()` 在 nil 时 panic；`UserMessageChat:72-83` 完全不检查 Dial err，直接 `defer conn.Close()` 可能 panic。
- **API-53 [P1]** `UserMessageAction` / `UserMessageChat`：`strconv.Atoi` 忽略错误（`to_user_id`、`action_type`、`pre_msg_time` 非法变 0；`pre_msg_time` 毫秒时间戳应 `ParseInt(...,10,64)`，32 位平台会溢出）；`fmt.Println(resp)` 调试残留；`context.Background()` 无超时；每请求 Dial + keepalive 无效（`UserMessageChat`）。
- **API-54 [P2]** `UserMessageChat` 日志文案写成 `UserMessageAction`；message 路由没有登录中间件，token 校验完全靠下游。

### 1.8 `api/useraction.go`

- **API-55 [P0]** 4 个接口的 RPC 错误分支都访问 `resp.StatusCode/resp.UserList`，而 `resp` 可能为 nil → panic。
- **API-56 [P1]** 4 个接口：Dial 出错只打日志，`defer relationConn.Close()` 在 nil 时 panic；每请求 Dial（无共享连接、无 keepalive）；`context.Background()` 无超时。
- **API-57 [P1]** 4 个接口：`strconv.Atoi` 忽略 error（`to_user_id` / `action_type` / `user_id` 非法变 0 → 下游用 0 处理）；`fmt.Println(resp)` 调试残留。
- **API-58 [P3]** 日志文案复制错：Follower/Friend 接口日志全写 `UserRelationFollowList`；没有登录中间件，API 层不校验 token。

---

## 2. base-service

### 2.1 启动 / 全局（`cmd/main.go`、`global/*`）

- **BASE-01 [P0]** `global/global.go:37`：`gorm.Open` 忽略 error；Redis 无 Ping 检查。
- **BASE-02 [P2]** 配置硬编码（DSN/Redis）；`global/constant/common.go`、`favorite.go`、`comment.go` 定义重复且基本未被引用（死配置）。
- **BASE-03 [P3]** `cmd/main.go`：无优雅退出；panic 风格错误；`-ip/-port` 默认 127.0.0.1；无消息大小限制。

### 2.2 `handler/user.go`

- **BASE-04 [P0]** `UserRegister` 在 DB 查询非 `ErrRecordNotFound` 错误、或 `Create` 失败、或 `SignedString` 失败时走到 `return nil, nil`；API 层拿到 `resp == nil, err == nil` 后访问 `resp.StatusCode` → **API 进程 panic**。所有分支必须返回有效 resp 或 error。
- **BASE-05 [P0]** `UserLogin:196-197`：`strings.Split(user.Password, "$")` 后直接取 `[2]`、`[3]`，若密码格式异常（历史数据/手工数据）→ panic；注册/登录都应校验分段长度。
- **BASE-06 [P0]** `UserRegister`：不校验 `username`/`password` 为空/纯空白/长度（实测空用户名空密码能注册成功并占用 id）；应加参数校验。
- **BASE-07 [P1]** 用户名查重是“先查再插”，且 `user.name` 无唯一索引 → 并发注册可产生重名；应加 `UNIQUE` 索引 + 捕获重复键错误。
- **BASE-08 [P1]** `UserLogin:139-145 / 214-222`：JWT `SignedString` 出错只打印仍继续返回空 token（登录）；`global.RS.Set` 失败被忽略（登录只打印/注册空 `if`），token 没写进 Redis 却返回给前端。
- **BASE-09 [P1]** `UserDetail:249-251`：只用 `req.Token != ""` 判登录，`uid := RS.Get(token)` 得到空串时 `Intuid=0` 仍继续查库返回资料（实测随机 token `abc123` 能查详情）；应校验 Redis 存在且 uid 有效。
- **BASE-10 [P0]** `UserDetail:270`：`util.GetUserAllUserData(int64(Intuid))` 用的是**当前请求者** id，不是被查目标 `userId` → 查别人时 FollowCount/FollowerCount/TotalFavorited/FavoriteCount 显示成请求者自己的（数据错误）。
- **BASE-11 [P1]** `UserDetail`：`userId` 是字符串未校验数字；查询任意 DB 错误都返回 403 "您尚未注册"（错误类型不分）；`attention` 查询错误未检查；token 为空返回 StatusCode 500 "登录已经过期,请重试" 与未登录码不一致。
- **BASE-12 [P2]** `UserRegister`/`UserLogin`：JWT 密钥 `"my-secret-key"` 硬编码；`exp`（注册30天/登录24h）从不校验；Redis token TTL=0 永不过期、旧 token 不清理；注册注释说“不存token”但实际存了；登录日志文案等。
- **BASE-13 [P3]** `UserRegister`：`fmt.Println("not exit")` 调试残留；`rand.Seed` 旧写法（Go 1.20+ 不需要）；`genMd5` 死代码；头像/背景写死外链 Bing/知乎图片可能失效；`result.Error == gorm.ErrRecordNotFound` 建议 `errors.Is`。

### 2.3 `handler/video.go`

#### VideoList（发布列表）

- **BASE-14 [P1]** `VideoList:62`：只判 `req.Token != ""`，不查 Redis 验证 token（乱填非空 token 也通过）；应验证并取当前 uid。
- **BASE-15 [P1]** `VideoList:83-84`：SQL `LEFT JOIN favorites ON videos.video_id = favorites.video_id` 未限制 `favorites.user_id = 当前用户` → `isfavourite` 实际是“**任意人**赞过”，语义错误。
- **BASE-16 [P1]** `VideoList:83`：SQL 别名 `isfavourite` 与 GORM 字段 `IsFavorite` 对应列名 `is_favorite` 对不上 → `video.IsFavorite` 实际恒 false。
- **BASE-17 [P1]** `VideoList:119`：`PlayUrl: video.CoverURL` 写错，应 `video.PlayURL`；`CommentCount` 没赋值恒 0（`FavoriteCount, _, _ := ...` 把评论数和 error 丢了）。
- **BASE-18 [P1]** `VideoList:110`：`Author.IsFollow: false` 写死；应对当前登录用户查 `attention`。
- **BASE-19 [P1]** `VideoList:105-117`：作者计数（FollowCount/FollowerCount/TotalFavorited/FavoriteCount）取的是 DB `user` 表旧值，没走 Redis `GetUserAllUserData`，与 VideoStream 不一致（最多滞后 5 秒/更多）。
- **BASE-20 [P2]** `VideoList`：无分页一次返回全部作品；`fmt.Println(req.UserId)` 调试残留；查不到用户时 `StatusMsg: "error"`；视频查询失败把 `err.Error()` 直接返回前端（泄露 SQL/DB 细节）。

#### VideoPublish（死代码 RPC）

- **BASE-21 [P2]** `VideoPublish:139-202`：HTTP 入口从未调用（`douyin-api` 无 `baseSrvClient.VideoPublish` 调用），整段是死代码；还引用不同 bucket `"tokendouyin"`、同一份硬编码七牛密钥；`PutFile(..., uploadFileName, uploadFileName, ...)` 把要上传的 key 名当本地路径（临时文件实际叫 `temp_video.*`）→ 必然上传失败；所有错误只 `fmt.Println` 仍返回 status 200 "success"；`TempFile` 失败后 `tmpFile.Name()` 会 nil panic；临时文件未 Close。建议删除或重构成统一上传服务。

#### VideoStream（视频流）

- **BASE-22 [P1]** `VideoStream:245-250`：`if result.Error != nil {}` 空分支，查询失败仍返回 StatusCode 0 + 空列表；`for _, videos := range videos` 循环变量遮蔽外层切片；`nextTime` 循环在错误判断之前、取倒序最后一条（本页最早那条），空页 nextTime=0。
- **BASE-23 [P1]** `VideoStream:238`：`created_time < ?` 严格小于，多条视频同一时间戳且等于 `next_time` 时，下一页会漏掉其它同时间戳视频（需 `(created_time, video_id)` 组合游标或 `<=` 去重）。
- **BASE-24 [P1]** `VideoStream:257-263`：每条视频单独 `Table("user").Where(video.UserID).Find(&user)`（N+1）；`Where(video.UserID)` 依赖主键简写；查不到用户不报错得到零值 Author；查询错误未检查。
- **BASE-25 [P1]** `VideoStream:271-278`：每条视频再查一次 Redis 计数（`GetVideoFavoriteAndCommentCount`）和用户计数（`GetUserAllUserData`），error 被 `_` 丢弃（残缺 Hash/兜底 nil 指针问题见 API-45/46、INT/COM 相关）；每条视频再查一次 `attention` 判 IsFollow（N+1）。
- **BASE-26 [P1]** `VideoStream:301`：`IsFavorite: video.IsFavorite` 来自 DB 恒 false（正确值由 API 层重查 favorites 补），误导且对非 HTTP 调用的 gRPC 消费者是错的。
- **BASE-27 [P2]** `VideoStream`：`page := 1`、`offset := (page-1)*pageSize` 恒 0 是死代码；`resp := vpb.VideoStreamResp{}` 定义后又被整体覆盖；`resp.VideoList = videoList` 后面 literals 又设一次；`pageSize` 写死（当前 5，原提交 3），无分页大小参数；未校验 `LatestTime` 负数/超大；`Intuid, _ := Atoi(uid)` 忽略错误，token 无效/未登录为 0。
- **BASE-28 [P2]** `VideoStream`：查询无 `context` 超时/取消（gRPC ctx 未用于 GORM `WithContext`）；一次最多 5 条但每个都多查询，性能随条数线性变差。

### 2.4 base-service 其他

- **BASE-29 [P1]** `util/redisUtil.go`（472 行）：与 `douyin-api/util/redisUtil.go` 重复且无调用方，包含同样的 `KEYS`、nil 指针 fallback、`GetUserAllUserData`、`DecreaseFollowCount` 参数遮蔽等 bug；改一份漏一份。应合并为公共包（并考虑配置）。
- **BASE-30 [P2]** `util/jwtUtil.go`：`GenerateToken/VerifyToken/GetToken/SetToken` 全部未被调用；`jwtSecret = "your_jwt_secret_key"` 与 `handler/user.go` 的 `"my-secret-key"` 不一致；`SetToken` 存 token→token，与登录接口 token→userId 约定不一致。删除或统一密钥/约定后启用。
- **BASE-31 [P3]** `model/UserInfo.go` 的 `Video.CreatedTime time.Time` 与 MySQL `videos.created_time BIGINT` 类型不一致（模型当前未使用）；`model/video/videoinfo.go` 等重复模型定义。

---

## 3. interaction-service

### 3.1 全局 / 启动 / DAO（`global/*`、`server/*`、`dao/*`、`model/*`）

- **INT-01 [P0]** `global/global.go:50`：`DB, _ = gorm.Open(...)` 忽略 error；且直接 import `demotest/douyin-api/globalinit/constant` 读配置（业务服务反向依赖 API 模块，耦合/重复配置问题）。
- **INT-02 [P2]** `global/loggerInit.go`：`defer InfoLogger.Sync()` 等写在 `init()` 里，init 返回时立即执行并非进程退出时；日志路径 `./log/info`、`./log/error` 相对工作目录；`MaxSize: 1`（1MB）偏小；多套 logger 不统一。
- **INT-03 [P2]** `server/favorite/favorite.go`、`server/comment/comment.go`：无优雅退出；地址来自 `douyin-api` 的 constant（硬编码 8881/8882）；日志标签用错常量（`CommentServiceClientName` / `UserServiceClientName`）。
- **INT-04 [P2]** `dao/gen/gormGen.go`：`OutPath: "./dao"` 相对执行 `go run` 时的工作目录（从项目根执行会生成到根目录 `./dao`，与 README 说明不一致）；生成配置 `WithoutContext` 但 handler 使用 `dao.Q.WithContext` 需重新生成核对；生成器函数与运行服务无关。
- **INT-05 [P1]** `model/comment.go:25-30`：`CommentId` 未标 `primaryKey;autoIncrement`，`Create` 后不回填自增 id（实测评论响应 `Id` 缺失/0）；tag `gorm:"autoCreateTime"column:"create_date"` 缺空格（go vet 告警，`column` 设置无效，靠默认 snake_case 恰好为 `create_date`）；`CreateDate *time.Time` 可能为 nil，多处直接 `.Format` 会 panic。
- **INT-06 [P3]** `model/favorite.go` / `videoinfo.go`：`Favorite` 无复合主键声明（依赖表 PK）；`User.IsFollow` 是查询载体非数据库列，GORM 映射时依赖默认命名；模型文件/生成 DAO 手工与生成混用易漂移。
- **INT-07 [P1]** `interaction-service/handler/favorite_test.go`、`comment_test.go`、`test.go`：测试依赖真实 DB/Redis/服务（`test.go` 是旧式 main 测试）；断言与实际返回/数据状态不一致，不能直接当回归测试；`go test ./...` 不可靠，后续需要整理。

### 3.2 `handler/favorite.go`

- **INT-08 [P0]** `FavoriteList:495-561` 的 `getVids` / `getAuthorIds`：goroutine 内并发 `ids = append(ids, ...)`，slice append 非并发安全 → 数据竞争丢视频 id（实测喜欢列表出现 `[1, null, 4]`）；同时去重逻辑 `Load`→`append`→`Store` 非原子，同一 id 可能重复 append。应加互斥锁/改为按索引或 channel 收集。
- **INT-09 [P0]** `GetUser:573-588`：`var user *model.User; First(&user)`（`**model.User`）；条件 `if err != nil && !errors.Is(err, gorm.ErrRecordNotFound)` 导致 `ErrRecordNotFound` 时进入 else，解引用 nil `user.ID` → panic；应 `var user model.User; First(&user)` 并单独处理 ErrRecordNotFound。
- **INT-10 [P0]** `GetUser:581-586`：`user.FollowCount = followerCount` 之后又被 `user.FollowCount = followCount` 覆盖，`user.FollowerCount` 从未赋值恒 0（字段写反；`FavoriteList` 中 135-142 行同样 `u.FollowCount = followerCount; u.FollowCount = followCount`，`FollowerCount` 恒 0）。
- **INT-11 [P0]** `GetVideo:444-488`：`var video *model.Video; Find(&video)` 无记录时 `video` 仍 nil，下一行 `video.UserID` panic；`GetVideoFavoriteAndCommentCount` 返回顺序 (favoriteCount, commentCount, err) 被接收成 `commentCount, favoriteCount, err` → **点赞数和评论数接反**；`GetUser` 失败时 `videoRet.Author` 为 nil，调用方 `GetVideo(vid).Author.Id`（like/cancelLike 348/412 行）会 panic。
- **INT-12 [P0]** `like:341-364`：`Create`、`LikeVideo`、`IncreaseFavoriteCount`、`IncreaseTotalFavorited` 四步全都写成 `err = ...`，前面错误被覆盖只检查最后一个；**并发点赞**时先查后插竞态：两个请求都过 `ErrRecordNotFound` 检查，一个 insert 主键冲突失败但被后续 Redis 操作覆盖 err → 两次都加了 Redis 计数（计数偏大）；无事务，部分失败不回滚。`cancelLike:407-413` 同样覆盖 delete/Redis err，且 `if err != nil` 把任何查询错误都当“未点赞”。
- **INT-13 [P1]** `FavoriteAction:245-275`：用 `GetVideoFavoriteAndCommentCount` 判视频是否存在、用 `GetUserAllUserData` 判用户是否存在——两者在 Redis 缺 key 时回退 MySQL 的实现存在 nil 指针/ParseInt 等问题（见 API-45/46 / COM 共享 util）；用户不存在返回的是视频错误码 `VideoFavoriteCountErrCode`（503），错误码混用；没有校验 `ActionType` 前置（在 handler 里才判 1/2）。
- **INT-14 [P1]** `FavoriteList:77-80`：DAO 查询无 `Order`，返回顺序不稳定；`GetVideos`/`GetUsers` 出错返回空切片但外层仍返回成功空列表（错误被吞）；`videoMap`/`authorsMap` 找不到时 `videoList[i]` 留 nil（返回数组含 null 元素）；组装视频用 `videos` 表 DB 计数而不是 Redis 实时计数（与 VideoStream 取数不一致）。
- **INT-15 [P2]** `FavoriteList`：用 `sync.Map` + 每元素一个 goroutine 填 map/组装列表（最多 `MaxConcurrency=5000`）属于过度设计且内存/调度开销大；goroutine 不响应 ctx 取消；无分页，一次返回全部喜欢视频。
- **INT-16 [P2]** `FavoriteList`/`IsFavorite`：不校验 `request.Token`（服务层完全信任调用方传的 `UserId`）；`IsFavorite` 的 `isFavorite` 查到/没查到都返回 StatusCode 0（只有 DB 错误才改码），包装函数又把任何 err 标成 `VideoNotExistCode`；`GetVideo` 的 `IsFavorite` 写死 true。
- **INT-17 [P3]** `GetVideos`/`GetUsers`：`Where("video_id In ?", ids)` / `Where("id In ?", ids)` 写法非标准（建议 `IN ?`），空切片时 SQL 行为需确认；错误只打日志；`GetUserAllUserData` error 在多个列表循环中被 `_` 丢弃；`ctx` 参数在 GET 列表未用于查询超时。

### 3.3 `handler/comment.go`

- **INT-18 [P0]** `getUids:433-457`：与 favorite 同款并发 `ids = append(ids, uid)` 数据竞争（丢 uid → 评论用户信息为空）；去重非原子。
- **INT-19 [P0]** `CommentAction:273,275-288`：`*request.CommentText` / `*request.CommentId` 未判 nil 直接解引用会 panic；action=2 时 `ParseInt(*commentIdStr)` 失败后没有 return，继续以 `commentId=0` 调 `deleteComment`（虽然 err 块内新变量，不影响外层）；`GetUser` 失败分支返回 `resp, err`（非 nil err）与其他业务失败返回 `nil err` 不一致，API 层会当 RPC 500。
- **INT-20 [P0]** `CommentAction:264-268`：把关注数/粉丝数写反：`user.FollowCount = u.FollowerCount`、`user.FollowerCount = u.FollowCount`（叠加 GetUser 的赋值 bug，两个字段最终都是错的）。
- **INT-21 [P0]** `addComment:405-407`：`Create` 失败时 `addCommentErr(cmt, err, resp)` 传的是 `resp` 指针副本（此时还是 nil），函数内重新赋值不影响调用方 → 错误响应丢失；应直接构造返回或传 `**resp`/返回值。`cmt.CreateDate.Format` 若 CreateDate 为 nil 会 panic。
- **INT-22 [P1]** `deleteComment:357-359`：DAO 软删除的 err 被 `err = util.DelComment(videoId)` 覆盖，删除失败仍会扣 Redis 评论数；`util.AddComment`/`DelComment` 错误调用方忽略；评论计数与 comments 表无事务，删除成功但 Redis 失败会不一致。
- **INT-23 [P1]** `CommentList:100-103`：查询没有 `Order`（评论顺序不保证，按需求应按时间倒序/正序明确）；无分页；`cmt.CreateDate` 为 nil 时 `.Format` panic；只返回 `MM-DD`（`01-02`）丢失年份。
- **INT-24 [P1]** `CommentList:119-144 / 149-186`：`getUids` 竞态 + `sync.Map`/goroutine 池过度设计；`GetUsers` 出错返回空切片，评论者缺失时返回空 `pb.User{}`（Id=0）而非跳过/报错；评论用户信息用 DB 的 `us.FollowCount/FollowerCount` 与 DB `IsFollow`（非 Redis 实时计数、未按当前用户计算关注状态）。
- **INT-25 [P2]** `comment.go:36-50`：`init()` 连 base-service 8887 的 `userServiceClient` 从未使用，Dial 失败直接 panic，连接未关闭；应删除；`CommentList` 错误日志写成 `FavoriteServiceName`；`GetVideoFavoriteAndCommentCount` 的 error 被当作视频不存在判断存在 fallback 缺陷（见共享 util）。
- **INT-26 [P3]** `CommentAction` 无敏感词校验（靠 API 中间件，直接 gRPC 调用可绕过）；评论内容无长度限制；`ActionType` 其他值返回错误码 512 但布局不统一；`GetUser` 在 CommentAction 里被调用但返回的 `u` 已是带错误计数的数据。

---

## 4. social-service

### 4.1 启动 / 全局 / util（`cmd/main.go`、`global/*`、`util/*`）

- **SOC-01 [P1]** `cmd/main.go:29-53`：解析了 `-ip`/`-port` 但 `net.Listen("tcp", "127.0.0.1:8886")` 写死地址，flag 不生效；无优雅退出。
- **SOC-02 [P0]** `global/global.go:46`：`DB, _ = gorm.Open(...)` 忽略错误；配置硬编码；`conn *grpc.ClientConn` 声明未使用。
- **SOC-03 [P1]** `util/redisUtil.go`（512 行）：与 douyin-api/base 的副本重复且是较旧版本；`InitRedisData`、`WriteRedisVideoToMySQL`、`WriteRedisUserToMySQL` 等在 social-service 中**没有调用方**（main 不调用也无 ticker），关注计数回写完全依赖 douyin-api 进程的 ticker；若 social 单独部署/Redis 为空，HIncrBy 会建残缺 Hash，回写时把缺字段写成 0 覆盖 MySQL（COM-04）。包含同款 `KEYS`、nil 指针 fallback、`GetUserAllUserData`、`DecreaseFollowCount` 参数遮蔽等 bug，修复需三份同步或合并公共包。
- **SOC-04 [P2]** `util/jwtUtil.go`：全部方法未被 handler 调用；`jwtSecret = "your_jwt_secret_key"` 与 base-service `"my-secret-key"` 不一致；`SetToken` 存 token→token，与登录 token→userId 不一致；属死代码/历史残留。

### 4.2 `handler/relation.go`

- **SOC-05 [P0]** `UserRelationAction:90-133`：
  - 关注前不查是否已关注，`attention` 无唯一约束 → 重复关注插入多行、Redis `followCount/followerCount` 重复 +1（实测）；取消关注 `DELETE` 一次删掉该对全部重复行，Redis 只 -1 → 计数永久偏大。
  - 未校验目标用户是否存在。
  - **TO_user_id=0 的坑**：`attention := Attention{}` 后仅当 `Intuid != 0 && req.ToUserId != 0` 才赋值；若 `to_user_id=0`（API `Atoi` 非法参数会变 0）仍执行 `Create(&attention)`，插入一行 `(0,0)` 并给 `user:<to_user_id>.followerCount` +1 → 脏数据。
  - `ActionType` 只有 `==1` 是关注，其他所有值（0/3/…）都走取消逻辑；应限定 1/2。
  - 插入失败 `return &resp, err` 返回非 nil error，API 错误分支再访问 nil resp 会 panic（见 API-55）。
  - 两次 Redis 增减 error 未检查；`fmt.Println(err)` 调试残留。
- **SOC-06 [P1]** `UserRelationAction:134-154`：取关 `Delete` 不检查 `result.Error`（DB 错误时 RowsAffected=0 被当 "faili to delete data"）；`Unscoped` 无关；文案拼写 `faili`。
- **SOC-07 [P1]** `UserRelationFollowList:203-206`：JOIN 查询没有 `DISTINCT/GROUP BY`，attention 重复行导致同一用户重复出现（实测 3 条重复关注 → 列表 3 个相同用户）；`Find` 的 error 未检查；`req.UserId` 不校验；每个用户一次 Redis 查询 N+1（`GetUserAllUserData` error 忽略）。
- **SOC-08 [P1]** `UserRelationFollowList:218`：`IsFollow: true` 写死（TODO），应按当前登录 Intuid 是否关注该用户计算；关注列表的 IsFollow 与粉丝列表的 IsFollow 语义不一致。
- **SOC-09 [P1]** `UserRelationFollowerList:274-277`：JOIN 查询无 `DISTINCT/GROUP BY`（重复关注 → 粉丝列表重复用户）；`Find` error 未检查；每个粉丝一次 DB attention 查询 + 一次 Redis 查询（N+1）；错误忽略。
- **SOC-10 [P0/P1]** `UserRelationFriendList:361-368`：两次 JOIN attention 无 `DISTINCT/GROUP BY`，重复关注时行数相乘（如 3×2=6 条重复）；`Find` error 返回 `nil, err`（API 空指针风险）；无 `req.UserId` 校验。
- **SOC-11 [P1]** `UserRelationFriendList:375-382,400-401`：最新消息只查 `user_id=Intuid AND to_user_id=v.ID`（**只查“我发给对方”一个方向**），若最新消息是对方发给我的会漏；查询错误分支为空（错误被吞）；`MsgType: int64(message.ActionType)` 语义错误——proto `FriendUser.msgType` 表示消息方向（0=当前请求者收到的，1=当前请求者发出的），应按 `message.UserId == Intuid` 计算；未命中消息时 Message 空、MsgType 0。
- **SOC-12 [P2]** `UserRelationFriendList`：`fmt.Println(Intuid)` 调试残留；`IsFollow: true` 写死；每个好友一次 message 查询 + 一次 Redis 查询（N+1）；无分页。
- **SOC-13 [P2]** 三个列表：`Intuid, _ := strconv.Atoi(uid)` 忽略错误；Redis Get error 未检查；`WorkCount` 取 DB 旧值，其余计数取 Redis（一致性口径不一致）；`userList` 空时为 nil（JSON 为 null 而非 []）；`GetUserAllUserData` error 被 `_` 丢弃（Redis 残缺/兜底 nil 指针风险）。
- **SOC-14 [P3]** 三个列表都要求登录（Intuid==0 返回 500 "请先登录"），但错误码用 500 而非 401/403且 HTTP 200；`FollowList` 不校验 `req.UserId` 是否存在。

### 4.3 `handler/message.go`

- **SOC-15 [P1]** `MessageAction:68-107`：不校验 `Content` 为空/纯空白/长度；不校验 `ToUserId` 合法（>0、存在）；允许给自己发消息；不校验 `ActionType`（任意值都插入）；敏感词只靠 API 中间件（直接 gRPC 可绕过）；token/Redis error 忽略；`Atoi` 错误忽略；失败返回 StatusCode 403/500 但 HTTP 200（API 层统一包装），与其他服务错误码风格不一。
- **SOC-16 [P0]** `MessageChat:182-206`（增量分支，`PreMsgTime != 0`）：
  - **没有校验 `Intuid == 0`**（未登录/无效 token 也会执行查询）；
  - 只查 `user_id = req.ToUserId AND to_user_id = Intuid`（**只包含对方→我**），漏掉“我→对方”的新消息（实测复现）；
  - `_ = global.DB...Error` 忽略查询错误；
  - `create_time > ?` 严格大于，同一毫秒边界消息可能漏；无分页。
- **SOC-17 [P1]** `MessageChat:151-181`（首次全量分支）：无 `ORDER BY`（消息顺序不保证；实测碰巧按插入顺序）；无分页/条数上限（历史多了全量返回，内存/带宽风险）；查询 error 未检查；`strconv.Itoa(int(m.CreateTime))` 用 `int` 截断风险（应用 `FormatInt(...,10)`）；`ToUserId` 不校验；`PreMsgTime` 单位毫秒需与前端一致。
- **SOC-18 [P3]** Message 响应不包含 `action_type`（proto 无此字段）；没有 `MessageAction` 撤回/扩展 action 逻辑（仅预留 `ActionType`）；消息表只增不删、无已读状态/未读数。

---

## 5. 数据库 / `init.sql`

- **[已修] DB-01 [P1]** `attention` 表无 `(user_id, to_user_id)` 唯一约束（主键都没有）→ 重复关注产生多行；应加 `PRIMARY KEY (user_id, to_user_id)` 或 `UNIQUE KEY`（加之前先清理既有重复行）。
  - 修复：`init.sql` 增加 `UNIQUE KEY uk_attention_pair (user_id, to_user_id)`，本地已 `ALTER TABLE` 生效；social-service 关注插入依赖唯一索引 1062 判重、列表查询去掉 DISTINCT。
- **[已修] DB-02 [P1]** `user.name` 只有普通索引 `idx_user_name`，无唯一约束 → 并发注册同名用户可能成功；应加 `UNIQUE KEY`（或应用层锁 + 唯一索引）。
  - 修复：`init.sql` 改为 `UNIQUE KEY idx_user_name (name)`，本地已生效；base-service 注册捕获 MySQL 1062 返回“用户名已经存在”。
- **[已修] DB-03 [P2]** `comments` 软删除查询常用 `WHERE video_id=? AND deleted_at IS NULL [ORDER BY create_date]`，现有索引 `comment_video(video_id)` 未覆盖 `deleted_at`/`create_date`；评论列表又要按时间排序，可考虑 `(video_id, deleted_at, create_date)`。
  - 修复：`init.sql` 增加 `idx_comments_video_deleted_created (video_id, deleted_at, create_date)`（替换旧 `comment_video`），本地已生效；EXPLAIN 命中新索引。
- **[已修] DB-04 [P2]** `favorites` 表 PK `(user_id, video_id)` 正确；`idx_favorites_video(video_id)` 有；可核对喜欢列表/点赞计数查询的执行计划（`EXPLAIN`）。
  - 修复：`init.sql` 增加 `idx_favorites_user_created (user_id, create_time, video_id)`，本地已生效；`FavoriteList` 查询 EXPLAIN 命中该索引：`Backward index scan; Using index`（无 filesort、覆盖索引）。
- **[已修] DB-05 [P2]** 视频流按 `created_time DESC` 翻页只用了单列索引；相同时间戳边界需要 `(created_time, video_id)` 组合索引/游标。
  - 修复：`init.sql` 用 `idx_videos_created_video (created_time, video_id)` 替换 `idx_videos_created_time`，本地已生效；`VideoStream` 游标查询 EXPLAIN 命中新索引 `range; Backward index scan`，无 filesort。
- **[已处理·记录结论] DB-06 [P2]** `message` 表有 `idx_message_pair(user_id,to_user_id,create_time)`，增量查询方向 `user_id=对方 AND to_user_id=我` 可用；首次 OR 双向查询可能走索引合并，需 `EXPLAIN`；聊天记录全量无 LIMIT。
  - 结论（2026-12-23）：首次全量与增量查询 EXPLAIN 均命中 `idx_message_pair`（`range`），但因 `OR` 两个方向区间合并后无法保序，仍 `Using filesort`（只排序单个会话消息，量小可接受）；追加 `msg_id` 进索引无法消除该 filesort，不做 DDL 改动。“首次全量无分页上限”记为已知限制，分页留到前端/工程化阶段。
- **[已修] DB-07 [P3]** `Message.CreateTime` 是 BIGINT 毫秒、`videos.created_time` 是 BIGINT 秒、`CreateDate/CreateTime` 是 DATETIME，时间类型不统一（文档/接口容易混）；时间存储依赖本地时区 `Asia/Shanghai`。
  - 修复（2026-12-23）：业务时间统一为 `BIGINT` Unix 毫秒级时间戳（`videos.created_time`、`message.create_time`、`favorites.create_time`、`comments.create_date`；`comments.deleted_at` 仍为 GORM 软删除 DATETIME）。
  - `init.sql` 同步字段类型/注释与本机数据迁移（原有秒级 `videos.created_time` ×1000，DATETIME 用 `UNIX_TIMESTAMP(...)*1000`）。
  - 代码：base-service 发布写 `UnixMilli()`；interaction-service `Favorite`/`Comment` 模型改 `int64` 并创建时手动填毫秒，`formatCommentDate` 改毫秒转完整日期，gorm-gen DAO 字段改 `Int64`；视频流 `latest_time`/`next_time` 语义统一为毫秒（proto 字段仍是 int64，无需改定义；`.proto` 中“精确到秒”注释未动）。
  - 验证：`go build ./...` 通过；启动 5 服务实测：视频流返回/游标 `next_time=1797580600000` 正常翻页，上传入库 `created_time` 毫秒，评论创建/列表格式化日期正确（库内毫秒），点赞入库 `create_time` 毫秒且喜欢列表倒序正常；测试数据已清理并停服务。
- **[不处理] DB-08 [P3]** 仓库原本无建表 SQL；当前 `init.sql` 是本地整理重建的，与 README 所述索引（如 `user(name,password)` 联合索引、`idx_delete_comment` 等）不完全一致；上线前需核对最终 DDL。
  - 结论（2026-12-23）：README 内容较老，不修改；建表与索引统一以 `init.sql` 为准。

---

## 6. 跨模块 / 公共问题（去重后的共性项）

- **[已修·同步补偿] COM-01 [P0] 双写一致性**：点赞/评论/关注 = MySQL 关系表同步写 + Redis 计数同步写 + 5 秒异步回写；没有事务/补偿；任一步失败两边长期不一致；回写失败无重试（见 API-45、INT-12、SOC-05、SOC-03、COM-02）。
  - 已有修复：各写入步骤单独检查 error；点赞成功路径 Redis 失败回滚 favorites 行；回写 MySQL 失败保留脏标记，下一轮 5 秒 ticker 自动重试；唯一索引防重复关系行。
  - 2026-12-23 补齐失败回滚：
    - `interaction-service/handler/favorite.go` `cancelLike`：保留原点赞记录，Redis 减计数任一步失败则恢复已减计数并重新插入原记录（含原 create_time），返回错误。
    - `interaction-service/handler/comment.go` `addComment`：`AddComment` 失败硬删除刚插入评论并返回错误；`deleteComment`：`DelComment` 失败恢复 `deleted_at=NULL` 并返回错误。
    - `social-service/handler/relation.go`：关注/取消关注 Redis 计数失败时反向恢复已改计数并恢复/删除 `attention` 行，返回失败让用户可重试。
  - 边界：若 Redis 整体不可用导致回滚步骤本身也失败，同步补偿无法保证 100%，彻底方案留待工程化阶段（Redis Stream/outbox + 重试/对账）。已验证 `go build ./...` 与点赞/取消、评论增删、关注/取关成功路径冒烟，失败分支未做故障注入实测。
- **[已修] COM-02 [P1] Redis 回写设计缺陷（三份 redisUtil 均有）**：
  - `KEYS video:*` / `KEYS user:*` 阻塞 Redis → 已改 `SCAN`；
  - 回写流程“读 flag → 写 MySQL → flag 置 false”非原子 → 已改 Lua 条件复位（仅当当前计数等于回写前快照值时清脏标记，期间有新操作则保留脏标记下一轮再写）；`Updates` error 保留脏标记；video 两个标记分别按快照条件复位，user 四个字段全部仍等于快照才复位；
  - 多实例重复扫描/写库 → ticker 每轮先 `SET lock:douyin:redis_writeback token NX PX 15s` 抢锁，结束用 Lua 校验 token 释放；
  - 启动 `InitRedisData` 覆盖 Redis/丢 5 秒窗口 → 已有 key 不覆盖；
  - `ParseInt("")` 当 0 写回 → 缺失/非法字段跳过并保留脏标记；读取残缺 Hash 时从 MySQL 补齐；
  - 生产端 `HSet flag` + `HIncrBy` 非原子、初始化覆盖 → 初始化改 Lua `HSETNX` 只补缺失字段；增减+置脏标记合并为单个 Lua 脚本；
  - `defer ticker.Stop()` 永不执行/无优雅退出 → 已修（stopCh 返回 stop 函数）。
  - 遗留：更彻底的 Redis Stream/outbox 事件驱动留到工程化升级阶段。
- **[已修] COM-03 [P1] 三份重复 redisUtil**：已抽成公共包 `common/redisutil/redisutil.go`，通过 `Init(rs, db)` 由各服务 `global.init` 注入连接（不依赖 proto，避免 user.proto 重复注册）；删除 `douyin-api/util/redisUtil.go`、`base-service/util/redisUtil.go`、`social-service/util/redisUtil.go`；base/interaction/social/api 全部改为调用公共包。
- COM-02/03 验证（2026-12-23）：`go build ./...` 通过；启动五服务实测登录/视频流/点赞与取消/喜欢列表/评论增删/取关与关注/好友列表均正常；等待 5 秒 ticker 后 MySQL 计数正确更新、Redis 脏标记复位为 false、分布式锁已释放，测试数据已清理并停止服务。
- **[已修] COM-04 [P1] gRPC 连接管理**：绝大多数 API 每请求 `Dial`+`Close`；`grpcConnUtils.go` 坏连接池未使用。
  - 已完成：删除 `grpcConnUtils.go`；新增 `douyin-api/api/clients.go` 全局共享客户端（base 的 user/video 共用一个 conn，social 的 message/relation 共用一个 conn），配置 keepalive（30s/10s/PermitWithoutStream）与 220MB 消息上限，rpc 调用统一 `rpcContext` 10s 超时随 HTTP 请求取消。
  - 2026-12-23 补齐：`clients.go` 保留 `favoriteConn/commentConn/baseConn/socialConn` 引用并新增 `CloseClients()`，`douyin-api/cmd/main.go` 优雅退出时调用；`interaction-service/server/favorite`、`comment` 的 gRPC 服务端补 `KeepaliveEnforcementPolicy{MinTime:5s, PermitWithoutStream:true}`，与 base/social 对齐，避免客户端 30s keepalive ping 被服务端默认策略判 `too_many_pings`。
  - 验证：`go build ./...` 通过。
- **[已修] COM-05 [P1] 鉴权体系**：JWT 只生成不验签、`exp` 不校验、密钥硬编码且不一致；Redis token TTL=0 永不过期、无退出/失效；`AuthMiddleware`、`UserDetail`、`VideoList` 等只判 token 非空。
  - 已完成：JWT 密钥统一从 `constant.JWTSecret`（env `JWT_SECRET`，默认值仍待上线替换，属 COM-07）；登录写 Redis TTL 24h、注册 30d，JWT `exp` 与之一致；API `AuthMiddleware`/`CommentMiddleware` 验签 + Redis 校验；服务层校验 token Redis 映射。
  - 2026-12-23 补齐：
    - `douyin-api/util/authMiddleware.go` 抽出 `VerifyToken(token) (int64, error)`：JWT 仅允许 HS256、校验签名/未过期、要求 `exp` 存在且 `sub` 为正整数；查 Redis token→uid；要求 Redis uid 与 JWT `sub` 一致；`AuthMiddleware`、`CommentMiddleware` 共用。
    - `douyin-api/api/video.go` `VideoPublish` 改用 `util.VerifyToken`（补上上传接口的 JWT 校验）。
    - 新增退出登录接口 `POST /douyin/user/logout/`（`AuthMiddleware` 保护，删除 Redis token 使其立即失效）。
  - 验证：`go build ./...` 通过；启动 base/api 实测：有效 token 查详情 200、篡改 token 查详情 401、篡改 token 上传 401、logout 返回成功且原 token 查详情 401、重复 logout 401；测试 token 已从 Redis 删除，服务已停。
- **[已修] COM-06 [P1] 错误/状态码体系**：HTTP 状态码、业务码、gRPC error 混用；多处错误分支缺 `return` 或访问 nil `resp`。
  - 前期已修：API 层业务错误不再当 HTTP 状态码、RPC err 统一 HTTP 500 JSON 并 return、参数错误 400 / 未登录 401、清理 `{error}` 结构。
  - 2026-12-23 统一标准：
    - 新增 `common/errcode/errcode.go`：`Success=0`、`BadRequest=400`、`Unauthorized=401`、`Forbidden=403`、`NotFound=404`、`InternalError=500`，全项目业务码统一引用；
    - 删除 `constant/favorite.go`、`constant/comment.go` 中 501–513 旧自定义码；
    - interaction-service favorite/comment：全部改用 `errcode`；`fail` 不再丢弃 `msg`，重复点赞/未点赞→400，视频/用户/评论不存在→404，敏感词→400，删他人评论→403，其余→500 并补具体文案；
    - base-service 注册/登录：空参数、用户名已存在、未注册、密码错误→400，哈希异常/DB/Redis/JWT 内部错误→500，token 无效→401，用户不存在→404；
    - social-service 关系/消息：已关注/未关注→400，未登录→401，其余改用 `errcode`；
    - API 敏感词中间件 `abortSensitive` 改 HTTP 400 + `status_code:400`。
  - 验证：`go build ./...` 通过；启动五服务实测：错误密码/未注册/重名注册→400+具体文案，重复点赞→400“重复点赞”，取消未点赞→400“未点赞”，评论不存在视频→404“视频不存在”，删不存在评论→404，敏感词评论→HTTP 400+status_code 400，重复关注→400“已经关注过了”，重复取关→400“未关注该用户”，空私信→400“消息内容不能为空”；测试数据已清理并停服务。
- **[已修] COM-07 [P0] 配置/密钥硬编码**：MySQL/Redis 地址、JWT 密钥、七牛 AK/SK/bucket/域名、敏感词路径散落多处（含原作者凭据，不可使用，仓库历史已包含）；上线前全部改环境变量/配置并把敏感值从源码移除。
  - 已完成：七牛 AK/SK 等已改环境变量且默认空；API 常量包已支持环境变量与 .env。
  - 2026-12-23 抽取统一配置：
    - 新增 `common/config/config.go`：统一加载 `.env`（`ENV_FILE`/`.env`/`../.env`/`../../.env`）并读取 MySQL、Redis、JWT、敏感词、存储/七牛、服务地址、API/pprof 端口、LOG_DIR 等配置；`MYSQL_DSN`、`JWT_SECRET` 改为必填，缺失启动即 `log.Fatal`；
    - 新增 `common/constant/constant.go` 存放跨服务通用服务名/提示文案；删除 `douyin-api/globalinit/constant/` 整个目录；
    - 四个服务 global、base JWT/上传配置、interaction gormGen/监听地址/日志目录、API 各文件全部改为引用 `common/config`；base-service 原 `uploadEnvOr` 直读环境变量已删除；不再有非 API 服务反向 import `douyin-api/globalinit/constant`；
    - 源码移除 `123456`/`my-secret-key`/`F:/Bytedance...` 等硬编码默认；本地值放根目录 `.env`（已加入 `.gitignore`，不提交），`.env.example` 补充必填项说明。
  - 验证：`go build ./...` 通过；空 `ENV_FILE` 启动报“缺少必需配置 MYSQL_DSN”退出；使用本地 `.env` 启动五服务，登录/视频流正常，测试 token 已 logout 且服务已停。
- **[已修] COM-08 [P2] 性能**：N+1 查询、批量读取与分页。
  - 前期已改：VideoStream / VideoList / relation 列表的批量 `IN` 查询与作者/视频/关注关系批量查询；各 Get 方法带 `WithContext(ctx)`；去除旧并发 append 竞态逻辑。
  - 2026-12-23 补齐 Redis 计数批量读取：`common/redisutil` 新增 `GetVideosFavoriteAndCommentCount(videoIDs)`（Pipeline 批量 HGETALL + 缺失兜底）；base VideoStream/VideoList、interaction FavoriteList 改用批量视频/作者计数；interaction CommentList 改用 `GetUsersAllUserData` 批量读评论者计数。
  - 遗留（按之前约定留到前端/工程化阶段）：FavoriteList/VideoList/CommentList/MessageChat 首次全量仍无分页上限；评论列表排序未强制（INT-23 跳过）；Redis Stream 异步回写见工程化改造。
- **[已修] COM-09 [P2] 日志/调试残留**：
  - 已删除 handler 中的 `fmt.Println` 调试输出（仅保留 gormGen 工具输出）；服务日志文案/服务名已修正；
  - 2026-12-23：API 访问日志由 `gin.Default()` 改为 `gin.New()` + 自定义 `accessLogMiddleware`，对 query 里的 `token`/`password`/`comment_text`/`content` 统一脱敏为 `REDACTED`（原 Gin 默认日志会把完整 JWT 打进 URL）；
  - interaction 日志目录改为 `config.LogDir` 且在 getLogWriter 中自动 `MkdirAll`；
  - 删除仓库里提交的 `api.log/base.log/comment.log/favorite.log/social.log/redislog.log/log/*.log` 运行日志，并加入 `.gitignore`（`.env`、`uploads/`、`log/`、`*.log`）。
  - 说明：API 使用 zap 开发 logger、interaction 使用 lumberjack 文件 logger 的差异保留（不影响功能）。
- **[已处理] COM-10 [P3] 重复代码/结构**：
  - 2026-12-23 删除未使用的重复生成 proto 包：`base-service/proto/favorite`、`social-service/proto/favorite`、`social-service/proto/user`（仅删 `*.pb.go`，保留 `.proto` 源）、`interaction-service/proto/user`、`interaction-service/proto/video` 的 `*.pb.go`；
  - 仍保留的必要 proto/model 副本（base user、social message/relation、interaction comment/favorite 等）因无 protoc 生成环境暂不合并。

---

## 7. 非 bug 的后续改造（工程化路线，供 Day 8–9 参考）

1. **有界并发 / worker pool**：`errgroup.SetLimit` 或自写固定 worker 池替换 `getVids/getAuthorIds/getUids` 的并发 append，批量 `IN` 查询减少 N+1；`go test -race`。
2. **gRPC 共享客户端**：初始化统一创建（keepalive + 超时 context），替换每请求 Dial/Close；删除坏连接池。
3. **Redis Stream 异步计数回写**：用消费组替代 5 秒 `KEYS` 轮询 + 脏标记；消费失败重试/死信；绝对计数幂等；用 dirty set/SCAN 作为过渡。
4. **配置环境变量化 + 本地存储模式**：所有 DSN/Redis/gRPC 地址/JWT/七牛配置从 env 读；上传支持 `local/qiniu` 开关（local 用 volume + Nginx `/media/`）。
5. **缓存与压测**：热点用户/视频缓存、缓存失效策略；`hey`/`wrk` 改造前后 QPS/p95 对比。
6. **前端（Vue3+Vite）**：登录/注册、Feed、发布、个人主页、喜欢、关注/粉丝/好友、私信（轮询 pre_msg_time）；开发代理 `/douyin` → 8080；配合修复 `play_url`/`is_favorite`、统一错误格式、本地上传。
7. **部署**：Docker Compose（mysql/redis/5 服务/nginx）+ 本地上传 volume + 环境变量 + HTTPS/域名（可选）。

---

## 8. 修复顺序建议

1. **先修 P0**：API-01/02/26/27/28/29/51/55、INT-08/09/10/11/12/18/19/20/21、BASE-04/05/06/10、SOC-02/05、COM-01/07。
2. **再修 P1 功能/数据正确性**：API-15~17/20~23/30~33/37~39/44~49/52~53/56~57、BASE-14~19/22~26、INT-13~14/22~24、SOC-07~11/15~17。
3. **再做 P2/P3 工程清理**：合并 redisUtil/util、统一配置与错误码、连接复用、去调试输出、补索引/唯一约束、删除死代码、修复测试。
4. 每个修复完成后在对应条目标 `[已修]` 并附验证方式（`go build ./...`、curl/http、SQL/Redis 状态对比）。
