// Package redisutil 是各服务共用的 Redis 计数工具（合并原 douyin-api / base-service / social-service 三份重复实现）。
//
// 数据结构：
//
//	video:<视频ID> Hash：favorite、comment、liked、commented
//	user:<用户ID>  Hash：totalFavorited、favoriteCount、followerCount、followCount、statusChanged
//
// 一致性措施（COM-02）：
//   - 初始化 Hash 使用 HSETNX 只补缺失字段，并发初始化不会覆盖已有计数；
//   - 生产者用 Lua 脚本把“置脏标记 + HIncrBy”合成一条原子命令；
//   - 回写 MySQL 成功后再用 Lua 条件复位脏标记：只有当前计数仍等于回写前的快照值才清标记，
//     期间有新操作修改了计数则保留脏标记，下一轮继续回写；
//   - 定时回写任务用 Redis 分布式锁保证多实例下只有一个进程执行回写。
package redisutil

import (
	"errors"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-redis/redis"
	"gorm.io/gorm"
)

var (
	client *redis.Client
	db     *gorm.DB
)

// Init 注入当前服务的 Redis 客户端与数据库连接，需在服务启动初始化阶段调用一次。
func Init(rs *redis.Client, gormDB *gorm.DB) {
	client = rs
	db = gormDB
}

// Video 映射 videos 表中计数相关字段。
type Video struct {
	VideoID       int64
	FavoriteCount int64
	CommentCount  int64
}

// userRow 映射 user 表中计数相关字段。
type userRow struct {
	Id             int64
	TotalFavorited int64
	FavoriteCount  int64
	FollowerCount  int64
	FollowCount    int64
}

// UserCounts 是用户 4 项计数的聚合结构。
type UserCounts struct {
	TotalFavorited int64
	FavoriteCount  int64
	FollowerCount  int64
	FollowCount    int64
}

// VideoCounts 是视频点赞/评论计数的聚合结构。
type VideoCounts struct {
	FavoriteCount int64
	CommentCount  int64
}

// Redis key 前缀常量
const (
	VideoRedisPrefix = "video:"
	UserRedisPrefix  = "user:"

	writebackLockKey = "lock:douyin:redis_writeback"
	writebackLockTTL = 15 * time.Second
)

// ---------- Lua 脚本 ----------

// initHashNXScript：对每个 (field, value) 执行 HSETNX，只补缺失字段，不覆盖已有值。
const initHashNXScript = `
for i = 1, #ARGV, 2 do
  redis.call('HSETNX', KEYS[1], ARGV[i], ARGV[i+1])
end
return 1
`

// incrWithFlagScript：原子地置脏标记并增减计数。
// ARGV[1]=脏标记字段名，ARGV[2]=计数字段名，ARGV[3]=增量。
const incrWithFlagScript = `
redis.call('HSET', KEYS[1], ARGV[1], 'true')
redis.call('HINCRBY', KEYS[1], ARGV[2], ARGV[3])
return 1
`

// clearVideoFlagScript：当前计数仍等于快照值才把脏标记复位为 false。
// ARGV[1]=标记字段（liked/commented），ARGV[2]=计数字段（favorite/comment），ARGV[3]=快照值。
const clearVideoFlagScript = `
if redis.call('HGET', KEYS[1], ARGV[1]) == 'true' and redis.call('HGET', KEYS[1], ARGV[2]) == ARGV[3] then
  redis.call('HSET', KEYS[1], ARGV[1], 'false')
  return 1
end
return 0
`

// clearUserFlagScript：四个计数字段都仍等于快照值才复位 statusChanged。
const clearUserFlagScript = `
if redis.call('HGET', KEYS[1], 'statusChanged') ~= 'true' then
  return 0
end
if redis.call('HGET', KEYS[1], 'totalFavorited') ~= ARGV[1] or redis.call('HGET', KEYS[1], 'favoriteCount') ~= ARGV[2] or redis.call('HGET', KEYS[1], 'followerCount') ~= ARGV[3] or redis.call('HGET', KEYS[1], 'followCount') ~= ARGV[4] then
  return 0
end
redis.call('HSET', KEYS[1], 'statusChanged', 'false')
return 1
`

// unlockScript：只有 value 等于自己的 token 时才删除锁，避免误删别人的锁。
const unlockScript = `
if redis.call('GET', KEYS[1]) == ARGV[1] then
  return redis.call('DEL', KEYS[1])
end
return 0
`

// setVideoFavoriteScript：绝对赋值视频点赞数并标记 dirty（MQ 消费者基于 MySQL 事实数据重算后调用）。
const setVideoFavoriteScript = `
redis.call('HSET', KEYS[1], 'favorite', ARGV[1])
redis.call('HSET', KEYS[1], 'liked', 'true')
return 1
`

// setVideoCommentScript：绝对赋值视频评论数并标记 dirty。
const setVideoCommentScript = `
redis.call('HSET', KEYS[1], 'comment', ARGV[1])
redis.call('HSET', KEYS[1], 'commented', 'true')
return 1
`

// setUserCountsScript：按 (field, value) 对绝对赋值用户计数字段并置 statusChanged=true。
const setUserCountsScript = `
redis.call('HSET', KEYS[1], 'statusChanged', 'true')
for i = 1, #ARGV, 2 do
  redis.call('HSET', KEYS[1], ARGV[i], ARGV[i+1])
end
return 1
`

// ---------- key 与解析工具 ----------

func videoKey(videoID int64) string {
	return VideoRedisPrefix + strconv.FormatInt(videoID, 10)
}

func userKey(userID int64) string {
	return UserRedisPrefix + strconv.FormatInt(userID, 10)
}

// parseInt64 解析字符串为 int64；空串或非法值返回 ok=false。
func parseInt64(s string) (int64, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

// scanKeys 用 SCAN 分批遍历匹配的 key（替代阻塞 Redis 的 KEYS 命令）。
func scanKeys(pattern string) ([]string, error) {
	var cursor uint64
	var keys []string
	for {
		batch, next, err := client.Scan(cursor, pattern, 100).Result()
		if err != nil {
			return nil, err
		}
		keys = append(keys, batch...)
		cursor = next
		if cursor == 0 {
			break
		}
	}
	return keys, nil
}

// ---------- Hash 初始化 ----------

// initVideoHash 用 HSETNX 补全视频 Hash 的缺失字段，已有计数字段不会被覆盖。
func initVideoHash(key string, video *Video) error {
	args := []interface{}{
		"favorite", strconv.FormatInt(video.FavoriteCount, 10),
		"comment", strconv.FormatInt(video.CommentCount, 10),
		"liked", "false",
		"commented", "false",
	}
	return client.Eval(initHashNXScript, []string{key}, args...).Err()
}

// initUserHash 用 HSETNX 补全用户 Hash 的缺失字段，已有计数字段不会被覆盖。
func initUserHash(key string, user *userRow) error {
	args := []interface{}{
		"totalFavorited", strconv.FormatInt(user.TotalFavorited, 10),
		"favoriteCount", strconv.FormatInt(user.FavoriteCount, 10),
		"followerCount", strconv.FormatInt(user.FollowerCount, 10),
		"followCount", strconv.FormatInt(user.FollowCount, 10),
		"statusChanged", "false",
	}
	return client.Eval(initHashNXScript, []string{key}, args...).Err()
}

// ---------- 定时初始化与回写 ----------

// InitRedisData 把 MySQL 中尚未在 Redis 里的视频/用户计数加载进 Redis（已有 key 不覆盖），
// 并启动定时回写 goroutine。返回值 stop 用于优雅退出时停止定时任务。
func InitRedisData(interval time.Duration) (stop func()) {
	if interval <= 0 {
		interval = 5 * time.Second
	}

	var videos []Video
	if err := db.Table("videos").Find(&videos).Error; err != nil {
		log.Printf("加载视频计数失败: %v", err)
	}
	for i := range videos {
		video := &videos[i]
		key := videoKey(video.VideoID)
		exists, err := client.Exists(key).Result()
		if err != nil {
			log.Printf("检查视频缓存失败 key=%s: %v", key, err)
			continue
		}
		if exists > 0 {
			continue
		}
		if err := initVideoHash(key, video); err != nil {
			log.Printf("初始化视频计数缓存失败 key=%s: %v", key, err)
		}
	}

	var users []userRow
	if err := db.Table("user").Find(&users).Error; err != nil {
		log.Printf("加载用户计数失败: %v", err)
	}
	for i := range users {
		user := &users[i]
		key := userKey(user.Id)
		exists, err := client.Exists(key).Result()
		if err != nil {
			log.Printf("检查用户缓存失败 key=%s: %v", key, err)
			continue
		}
		if exists > 0 {
			continue
		}
		if err := initUserHash(key, user); err != nil {
			log.Printf("初始化用户计数缓存失败 key=%s: %v", key, err)
		}
	}

	log.Printf("Redis 初始化完成，定时回写任务开始执行（间隔 %s）", interval)

	stopCh := make(chan struct{})
	var once sync.Once
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				runWritebackWithLock()
			case <-stopCh:
				return
			}
		}
	}()

	return func() {
		once.Do(func() { close(stopCh) })
	}
}

// runWritebackWithLock 抢到分布式锁才执行一轮回写，避免多实例重复扫描/写库。
func runWritebackWithLock() {
	token := fmt.Sprintf("%d-%d", os.Getpid(), time.Now().UnixNano())
	ok, err := client.SetNX(writebackLockKey, token, writebackLockTTL).Result()
	if err != nil {
		log.Printf("获取回写锁失败: %v", err)
		return
	}
	if !ok {
		return
	}
	defer func() {
		if err := client.Eval(unlockScript, []string{writebackLockKey}, token).Err(); err != nil {
			log.Printf("释放回写锁失败: %v", err)
		}
	}()

	WriteRedisVideoToMySQL()
	WriteRedisUserToMySQL()
}

// WriteRedisVideoToMySQL 把 Redis 中脏的视频计数写回 MySQL。
// 只有 MySQL 更新成功且计数未被新操作改动时才复位脏标记；解析失败或字段缺失时保留原值不写 0。
func WriteRedisVideoToMySQL() {
	keys, err := scanKeys(VideoRedisPrefix + "*")
	if err != nil {
		log.Printf("扫描视频计数 key 失败: %v", err)
		return
	}

	for _, key := range keys {
		videoIDStr := strings.TrimPrefix(key, VideoRedisPrefix)
		videoID, err := strconv.ParseInt(videoIDStr, 10, 64)
		if err != nil {
			log.Printf("无法解析视频 key: %s", key)
			continue
		}

		data, err := client.HGetAll(key).Result()
		if err != nil {
			log.Printf("读取视频计数失败 key=%s: %v", key, err)
			continue
		}

		liked := data["liked"] == "true"
		commented := data["commented"] == "true"
		if !liked && !commented {
			continue
		}

		updateData := make(map[string]interface{}, 2)
		var favoriteSnapshot, commentSnapshot string
		resetLiked := false
		resetCommented := false

		if liked {
			if favoriteCount, ok := parseInt64(data["favorite"]); ok {
				updateData["favorite_count"] = favoriteCount
				favoriteSnapshot = strconv.FormatInt(favoriteCount, 10)
				resetLiked = true
			} else {
				log.Printf("Redis 视频计数 favorite 缺失或非法，保留脏标记稍后重试 key=%s raw=%q", key, data["favorite"])
			}
		}
		if commented {
			if commentCount, ok := parseInt64(data["comment"]); ok {
				updateData["comment_count"] = commentCount
				commentSnapshot = strconv.FormatInt(commentCount, 10)
				resetCommented = true
			} else {
				log.Printf("Redis 视频计数 comment 缺失或非法，保留脏标记稍后重试 key=%s raw=%q", key, data["comment"])
			}
		}
		if len(updateData) == 0 {
			continue
		}

		if err := db.Model(&Video{}).Where("video_id = ?", videoID).Updates(updateData).Error; err != nil {
			// 写库失败：不复位脏标记，下个周期会重试
			log.Printf("回写视频计数失败 videoID=%d: %v", videoID, err)
			continue
		}

		if resetLiked {
			if _, err := client.Eval(clearVideoFlagScript, []string{key}, "liked", "favorite", favoriteSnapshot).Result(); err != nil {
				log.Printf("条件复位 liked 标记失败 key=%s: %v", key, err)
			}
		}
		if resetCommented {
			if _, err := client.Eval(clearVideoFlagScript, []string{key}, "commented", "comment", commentSnapshot).Result(); err != nil {
				log.Printf("条件复位 commented 标记失败 key=%s: %v", key, err)
			}
		}
	}
}

// WriteRedisUserToMySQL 把 Redis 中脏的用户计数写回 MySQL。
func WriteRedisUserToMySQL() {
	keys, err := scanKeys(UserRedisPrefix + "*")
	if err != nil {
		log.Printf("扫描用户计数 key 失败: %v", err)
		return
	}

	for _, key := range keys {
		userIDStr := strings.TrimPrefix(key, UserRedisPrefix)
		userID, err := strconv.ParseInt(userIDStr, 10, 64)
		if err != nil {
			log.Printf("无法解析用户 key: %s", key)
			continue
		}

		data, err := client.HGetAll(key).Result()
		if err != nil {
			log.Printf("读取用户计数失败 key=%s: %v", key, err)
			continue
		}
		if data["statusChanged"] != "true" {
			continue
		}

		fieldMap := map[string]string{
			"totalFavorited": "total_favorited",
			"favoriteCount":  "favorite_count",
			"followerCount":  "follower_count",
			"followCount":    "follow_count",
		}
		updateData := make(map[string]interface{}, len(fieldMap))
		snapshots := make(map[string]string, len(fieldMap))
		hasInvalid := false
		for redisField, column := range fieldMap {
			value, ok := parseInt64(data[redisField])
			if !ok {
				log.Printf("Redis 用户计数字段缺失或非法 key=%s field=%s raw=%q", key, redisField, data[redisField])
				hasInvalid = true
				continue
			}
			updateData[column] = value
			snapshots[redisField] = strconv.FormatInt(value, 10)
		}
		if hasInvalid || len(updateData) == 0 {
			// 字段不完整时不回写，避免把缺失字段写成 0 覆盖 MySQL
			continue
		}

		if err := db.Table("user").Model(&userRow{}).Where("id = ?", userID).Updates(updateData).Error; err != nil {
			log.Printf("回写用户计数失败 userID=%d: %v", userID, err)
			continue
		}

		if _, err := client.Eval(clearUserFlagScript, []string{key},
			snapshots["totalFavorited"], snapshots["favoriteCount"],
			snapshots["followerCount"], snapshots["followCount"]).Result(); err != nil {
			log.Printf("条件复位 statusChanged 标记失败 key=%s: %v", key, err)
		}
	}
}

// ---------- 计数读取 ----------

// GetVideoFavoriteAndCommentCount 获取视频点赞数和评论数；Redis 中没有时查 MySQL 并初始化缓存。
// 返回值：(点赞数, 评论数, error)
func GetVideoFavoriteAndCommentCount(videoID int64) (int64, int64, error) {
	key := videoKey(videoID)
	data, err := client.HGetAll(key).Result()
	if err != nil {
		return 0, 0, err
	}
	if len(data) == 0 {
		var video Video
		if err := db.Table("videos").
			Select("video_id, favorite_count, comment_count").
			Where("video_id = ?", videoID).Take(&video).Error; err != nil {
			return 0, 0, errors.New("视频不存在")
		}
		if err := initVideoHash(key, &video); err != nil {
			return 0, 0, err
		}
		return video.FavoriteCount, video.CommentCount, nil
	}
	favoriteCount, favOK := parseInt64(data["favorite"])
	commentCount, comOK := parseInt64(data["comment"])
	if !favOK || !comOK {
		// 兼容残缺 Hash：缺失字段从 MySQL 补齐，已有字段保持 Redis 当前值
		var video Video
		if e := db.Table("videos").
			Select("video_id, favorite_count, comment_count").
			Where("video_id = ?", videoID).Take(&video).Error; e == nil {
			_ = initVideoHash(key, &video)
			if !favOK {
				favoriteCount = video.FavoriteCount
			}
			if !comOK {
				commentCount = video.CommentCount
			}
		}
	}
	return favoriteCount, commentCount, nil
}

// GetVideosFavoriteAndCommentCount 批量读取多个视频的点赞/评论数：
// 一次 Redis Pipeline 发出所有 HGETALL，缺失或字段不完整的视频再逐个调用
// GetVideoFavoriteAndCommentCount 兜底（会从 MySQL 初始化缓存）。
func GetVideosFavoriteAndCommentCount(videoIDs []int64) map[int64]VideoCounts {
	result := make(map[int64]VideoCounts, len(videoIDs))
	if len(videoIDs) == 0 {
		return result
	}
	pipe := client.Pipeline()
	cmds := make(map[int64]*redis.StringStringMapCmd, len(videoIDs))
	for _, id := range videoIDs {
		if id <= 0 {
			continue
		}
		if _, dup := cmds[id]; dup {
			continue
		}
		cmds[id] = pipe.HGetAll(videoKey(id))
	}
	if _, err := pipe.Exec(); err != nil {
		log.Printf("批量读取视频计数 pipeline 失败: %v", err)
	}
	for id, cmd := range cmds {
		data := cmd.Val()
		favoriteCount, favOK := parseInt64(data["favorite"])
		commentCount, comOK := parseInt64(data["comment"])
		if favOK && comOK {
			result[id] = VideoCounts{FavoriteCount: favoriteCount, CommentCount: commentCount}
			continue
		}
		fc, cc, err := GetVideoFavoriteAndCommentCount(id)
		if err != nil {
			log.Printf("读取视频计数失败 videoID=%d: %v", id, err)
		}
		result[id] = VideoCounts{FavoriteCount: fc, CommentCount: cc}
	}
	return result
}

// ensureVideoHash 确保 Redis 中存在完整的视频计数 Hash，缺失时从 MySQL 初始化（HSETNX 补字段，不覆盖已有值）。
func ensureVideoHash(videoID int64) error {
	key := videoKey(videoID)
	exists, err := client.Exists(key).Result()
	if err != nil {
		return err
	}
	if exists > 0 {
		return nil
	}
	var video Video
	if err := db.Table("videos").
		Select("video_id, favorite_count, comment_count").
		Where("video_id = ?", videoID).Take(&video).Error; err != nil {
		return errors.New("视频不存在")
	}
	return initVideoHash(key, &video)
}

// ensureUserHash 确保 Redis 中存在完整的用户计数 Hash，缺失时从 MySQL 初始化（HSETNX 补字段，不覆盖已有值）。
func ensureUserHash(userID int64) error {
	key := userKey(userID)
	exists, err := client.Exists(key).Result()
	if err != nil {
		return err
	}
	if exists > 0 {
		return nil
	}
	var user userRow
	if err := db.Table("user").
		Select("id, total_favorited, favorite_count, follower_count, follow_count").
		Where("id = ?", userID).Take(&user).Error; err != nil {
		return errors.New("用户不存在")
	}
	return initUserHash(key, &user)
}

// GetUserAllUserData 获取用户 4 项计数（获赞总数、喜欢数、粉丝数、关注数）；Redis 中没有时查 MySQL 并缓存。
// 返回值：(totalFavorited, favoriteCount, followerCount, followCount, error)
func GetUserAllUserData(userID int64) (int64, int64, int64, int64, error) {
	key := userKey(userID)
	data, err := client.HGetAll(key).Result()
	if err != nil {
		return 0, 0, 0, 0, err
	}
	if len(data) == 0 {
		var user userRow
		if err := db.Table("user").
			Select("id, total_favorited, favorite_count, follower_count, follow_count").
			Where("id = ?", userID).Take(&user).Error; err != nil {
			return 0, 0, 0, 0, errors.New("用户不存在")
		}
		if err := initUserHash(key, &user); err != nil {
			return 0, 0, 0, 0, err
		}
		return user.TotalFavorited, user.FavoriteCount, user.FollowerCount, user.FollowCount, nil
	}

	tf, ok1 := parseInt64(data["totalFavorited"])
	fc, ok2 := parseInt64(data["favoriteCount"])
	fw, ok3 := parseInt64(data["followerCount"])
	fl, ok4 := parseInt64(data["followCount"])
	if !ok1 || !ok2 || !ok3 || !ok4 {
		var user userRow
		if e := db.Table("user").
			Select("id, total_favorited, favorite_count, follower_count, follow_count").
			Where("id = ?", userID).Take(&user).Error; e == nil {
			_ = initUserHash(key, &user)
			if !ok1 {
				tf = user.TotalFavorited
			}
			if !ok2 {
				fc = user.FavoriteCount
			}
			if !ok3 {
				fw = user.FollowerCount
			}
			if !ok4 {
				fl = user.FollowCount
			}
		}
	}
	return tf, fc, fw, fl, nil
}

// GetUsersAllUserData 批量读取用户 4 项计数：一次 Redis Pipeline 发出所有 HGETALL，
// Redis 中缺失或字段不完整的用户再逐个调用 GetUserAllUserData 兜底。
func GetUsersAllUserData(userIDs []int64) map[int64]UserCounts {
	result := make(map[int64]UserCounts, len(userIDs))
	if len(userIDs) == 0 {
		return result
	}
	pipe := client.Pipeline()
	cmds := make(map[int64]*redis.StringStringMapCmd, len(userIDs))
	for _, id := range userIDs {
		if id <= 0 {
			continue
		}
		if _, dup := cmds[id]; dup {
			continue
		}
		cmds[id] = pipe.HGetAll(userKey(id))
	}
	if _, err := pipe.Exec(); err != nil {
		log.Printf("批量读取用户计数 pipeline 失败: %v", err)
	}
	for id, cmd := range cmds {
		data := cmd.Val()
		tf, ok1 := parseInt64(data["totalFavorited"])
		fc, ok2 := parseInt64(data["favoriteCount"])
		fw, ok3 := parseInt64(data["followerCount"])
		fl, ok4 := parseInt64(data["followCount"])
		if ok1 && ok2 && ok3 && ok4 {
			result[id] = UserCounts{TotalFavorited: tf, FavoriteCount: fc, FollowerCount: fw, FollowCount: fl}
			continue
		}
		tf, fc, fw, fl, err := GetUserAllUserData(id)
		if err != nil {
			log.Printf("读取用户计数失败 uid=%d: %v", id, err)
		}
		result[id] = UserCounts{TotalFavorited: tf, FavoriteCount: fc, FollowerCount: fw, FollowCount: fl}
	}
	return result
}

// ---------- 计数写入（原子置脏标记 + HIncrBy） ----------

func changeVideoCounter(videoID int64, flagField, countField string, delta int64) error {
	if err := ensureVideoHash(videoID); err != nil {
		return err
	}
	return client.Eval(incrWithFlagScript, []string{videoKey(videoID)}, flagField, countField, delta).Err()
}

func changeUserCounter(userID int64, field string, delta int64) error {
	if err := ensureUserHash(userID); err != nil {
		return err
	}
	return client.Eval(incrWithFlagScript, []string{userKey(userID)}, "statusChanged", field, delta).Err()
}

// SetVideoFavoriteCount 把视频点赞数绝对设置为 count 并标记 liked=true（幂等，供 MQ 消费者使用）。
func SetVideoFavoriteCount(videoID int64, count int64) error {
	if err := ensureVideoHash(videoID); err != nil {
		return err
	}
	return client.Eval(setVideoFavoriteScript, []string{videoKey(videoID)}, strconv.FormatInt(count, 10)).Err()
}

// SetVideoCommentCount 把视频评论数绝对设置为 count 并标记 commented=true（幂等）。
func SetVideoCommentCount(videoID int64, count int64) error {
	if err := ensureVideoHash(videoID); err != nil {
		return err
	}
	return client.Eval(setVideoCommentScript, []string{videoKey(videoID)}, strconv.FormatInt(count, 10)).Err()
}

// SetUserCounts 把用户若干计数字段绝对设置为指定值并置 statusChanged=true（幂等）。
// counts 的 key 只能是 totalFavorited / favoriteCount / followerCount / followCount。
func SetUserCounts(userID int64, counts map[string]int64) error {
	if len(counts) == 0 {
		return nil
	}
	if err := ensureUserHash(userID); err != nil {
		return err
	}
	args := make([]interface{}, 0, len(counts)*2)
	for field, value := range counts {
		args = append(args, field, strconv.FormatInt(value, 10))
	}
	return client.Eval(setUserCountsScript, []string{userKey(userID)}, args...).Err()
}

// LikeVideo 点赞：视频 favorite +1、liked=true。
func LikeVideo(videoID int64) error {
	return changeVideoCounter(videoID, "liked", "favorite", 1)
}

// UnlikeVideo 取消点赞：视频 favorite -1、liked=true。
func UnlikeVideo(videoID int64) error {
	return changeVideoCounter(videoID, "liked", "favorite", -1)
}

// AddComment 评论数 +1：comment +1、commented=true。
func AddComment(videoID int64) error {
	return changeVideoCounter(videoID, "commented", "comment", 1)
}

// DelComment 删除评论：comment -1、commented=true。
func DelComment(videoID int64) error {
	return changeVideoCounter(videoID, "commented", "comment", -1)
}

// IncreaseTotalFavorited 获赞总数 +1（作者的视频被别人点赞）。
func IncreaseTotalFavorited(userID int64) error {
	return changeUserCounter(userID, "totalFavorited", 1)
}

// DecreaseTotalFavorited 获赞总数 -1（取消点赞）。
func DecreaseTotalFavorited(userID int64) error {
	return changeUserCounter(userID, "totalFavorited", -1)
}

// IncreaseFavoriteCount 用户喜欢数 +1（用户点赞了视频）。
func IncreaseFavoriteCount(userID int64) error {
	return changeUserCounter(userID, "favoriteCount", 1)
}

// DecreaseFavoriteCount 用户喜欢数 -1（取消点赞）。
func DecreaseFavoriteCount(userID int64) error {
	return changeUserCounter(userID, "favoriteCount", -1)
}

// IncreaseFollowerCount 粉丝数 +1（A 关注 B 时 B 的粉丝数 +1）。
func IncreaseFollowerCount(userID int64) error {
	return changeUserCounter(userID, "followerCount", 1)
}

// DecreaseFollowerCount 粉丝数 -1（取消关注时）。
func DecreaseFollowerCount(userID int64) error {
	return changeUserCounter(userID, "followerCount", -1)
}

// IncreaseFollowCount 关注数 +1（A 关注 B 时 A 的关注数 +1）。
func IncreaseFollowCount(userID int64) error {
	return changeUserCounter(userID, "followCount", 1)
}

// DecreaseFollowCount 关注数 -1（取消关注时）。
func DecreaseFollowCount(userID int64) error {
	return changeUserCounter(userID, "followCount", -1)
}
