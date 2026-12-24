package util

import (
	"fmt"
	"math"
	"net/http"
	"strconv"
	"sync/atomic"
	"time"

	"demotest/common/errcode"
	"demotest/douyin-api/global"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

// rateLimitScript 基于 Redis ZSet 的滑动窗口限流 Lua 脚本。
// KEYS[1]=限流 key；ARGV[1]=窗口毫秒数；ARGV[2]=窗口内最大请求数；ARGV[3]=本次请求唯一 member。
// 返回 {1, 0} 表示放行，{0, 剩余毫秒数} 表示拒绝。
const rateLimitScript = `
local t = redis.call('TIME')
local now = tonumber(t[1]) * 1000 + math.floor(tonumber(t[2]) / 1000)
local window = tonumber(ARGV[1])
local limit = tonumber(ARGV[2])
local member = ARGV[3]

redis.call('ZREMRANGEBYSCORE', KEYS[1], '-inf', now - window)
local count = redis.call('ZCARD', KEYS[1])
if count >= limit then
    local oldest = redis.call('ZRANGE', KEYS[1], 0, 0, 'WITHSCORES')
    local retry = window
    if oldest[2] then
        retry = window - (now - tonumber(oldest[2]))
        if retry < 0 then retry = 0 end
    end
    return {0, retry}
end

redis.call('ZADD', KEYS[1], now, member)
redis.call('PEXPIRE', KEYS[1], window + 1000)
return {1, 0}
`

var rateMemberSeq uint64

func rateLimitKey(policy, identity string) string {
	return "ratelimit:" + policy + ":" + identity
}

// allowRequest 执行滑动窗口限流，返回是否放行以及需要等待的时间。
func allowRequest(policy, identity string, limit int, window time.Duration) (bool, time.Duration, error) {
	key := rateLimitKey(policy, identity)
	member := fmt.Sprintf("%d-%d", time.Now().UnixNano(), atomic.AddUint64(&rateMemberSeq, 1))
	res, err := global.RS.Eval(rateLimitScript, []string{key},
		window.Milliseconds(), limit, member).Result()
	if err != nil {
		return false, 0, err
	}
	arr, ok := res.([]interface{})
	if !ok || len(arr) < 2 {
		return false, 0, fmt.Errorf("限流脚本返回格式异常: %v", res)
	}
	allowed := toInt64Value(arr[0]) == 1
	retryMs := toInt64Value(arr[1])
	return allowed, time.Duration(retryMs) * time.Millisecond, nil
}

func toInt64Value(v interface{}) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case int:
		return int64(x)
	case string:
		n, _ := strconv.ParseInt(x, 10, 64)
		return n
	case []byte:
		n, _ := strconv.ParseInt(string(x), 10, 64)
		return n
	default:
		return 0
	}
}

func rateLimitMiddleware(policy string, limit int, window time.Duration, identityFn func(*gin.Context) string) gin.HandlerFunc {
	return func(c *gin.Context) {
		identity := identityFn(c)
		if identity == "" {
			c.Next()
			return
		}
		allowed, retryAfter, err := allowRequest(policy, identity, limit, window)
		if err != nil {
			// Redis 异常时放行（fail-open），避免限流组件故障拖垮业务
			zap.S().Warnw("限流检查异常，本次放行", "policy", policy, "identity", identity, "err", err)
			c.Next()
			return
		}
		if !allowed {
			retrySec := int(math.Ceil(retryAfter.Seconds()))
			if retrySec < 1 {
				retrySec = 1
			}
			c.Header("Retry-After", strconv.Itoa(retrySec))
			c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{
				"status_code": errcode.TooManyRequests,
				"status_msg":  "请求过于频繁，请稍后再试",
			})
			return
		}
		c.Next()
	}
}

// RateLimitIP 按客户端 IP 限流（用于登录/注册等未登录接口）。
func RateLimitIP(policy string, limit int, window time.Duration) gin.HandlerFunc {
	return rateLimitMiddleware(policy, limit, window, func(c *gin.Context) string {
		return c.ClientIP()
	})
}
