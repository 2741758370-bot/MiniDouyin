package util

import (
	"demotest/common/config"
	"demotest/douyin-api/global"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"

	"github.com/dgrijalva/jwt-go"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

// parseJWT 校验 JWT 签名算法（只允许 HS256）、签名、过期时间（exp 必须存在），
// 并解析出 sub 中的用户 id。
func parseJWT(tokenString string) (int64, error) {
	token, err := jwt.Parse(tokenString, func(t *jwt.Token) (interface{}, error) {
		if t.Method.Alg() != jwt.SigningMethodHS256.Alg() {
			return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
		}
		return []byte(config.JWTSecret), nil
	})
	if err != nil {
		return 0, err
	}
	if !token.Valid {
		return 0, errors.New("invalid token")
	}
	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		return 0, errors.New("invalid token claims")
	}
	if _, ok := claims["exp"]; !ok {
		return 0, errors.New("token missing exp")
	}
	sub, ok := claims["sub"]
	if !ok {
		return 0, errors.New("token missing sub")
	}
	var uid int64
	switch v := sub.(type) {
	case float64:
		if v <= 0 || v != math.Trunc(v) || v > 1e15 {
			return 0, errors.New("invalid sub claim")
		}
		uid = int64(v)
	case int64:
		uid = v
	case string:
		parsed, perr := strconv.ParseInt(v, 10, 64)
		if perr != nil {
			return 0, errors.New("invalid sub claim")
		}
		uid = parsed
	default:
		return 0, errors.New("invalid sub claim type")
	}
	if uid <= 0 {
		return 0, errors.New("invalid sub claim")
	}
	return uid, nil
}

// VerifyToken 统一校验登录 token：
//  1. JWT 必须为 HS256 签名、未过期、包含正整数 sub；
//  2. token 必须存在于 Redis（login/register 写入的 token -> uid 映射）；
//  3. Redis 中的 uid 必须与 JWT 的 sub 一致。
//
// 校验通过返回当前登录用户 id。
func VerifyToken(token string) (int64, error) {
	if token == "" {
		return 0, errors.New("token 为空")
	}
	jwtUID, err := parseJWT(token)
	if err != nil {
		return 0, fmt.Errorf("JWT 校验失败: %w", err)
	}
	uidStr, err := global.RS.Get(token).Result()
	if err != nil {
		return 0, fmt.Errorf("Redis 查询 token 失败: %w", err)
	}
	if uidStr == "" {
		return 0, errors.New("Redis 中 token 不存在或已过期")
	}
	uid, err := strconv.ParseInt(uidStr, 10, 64)
	if err != nil || uid <= 0 {
		return 0, errors.New("Redis 中的 uid 数据异常")
	}
	if uid != jwtUID {
		return 0, fmt.Errorf("token 用户不一致: jwt=%d redis=%d", jwtUID, uid)
	}
	return uid, nil
}

// ctxUIDKey 是保存在 gin.Context 里的当前登录用户 id 的 key（包内私有，通过 CurrentUID 读取）。
const ctxUIDKey = "ctx_uid"

// AuthMiddleware 校验登录 token 的中间件：读取 URL Query 的 ?token=xxx，
// 调用 VerifyToken 完成 JWT + Redis 校验后把 userId 写入 gin.Context，供 handler 用 CurrentUID 读取。
func AuthMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		token := c.Query("token")
		if token == "" {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
				"status_code": 401,
				"status_msg":  "您尚未登录",
			})
			return
		}
		uid, err := VerifyToken(token)
		if err != nil {
			zap.S().Warnw("登录 token 校验失败", "err", err)
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
				"status_code": 401,
				"status_msg":  "登录已过期，请重新登录",
			})
			return
		}
		c.Set(ctxUIDKey, uid)
		c.Next()
	}
}

// CurrentUID 从 gin.Context 取出 AuthMiddleware/CommentMiddleware 校验后写入的当前用户 id。
func CurrentUID(c *gin.Context) (int64, bool) {
	v, ok := c.Get(ctxUIDKey)
	if !ok {
		return 0, false
	}
	uid, ok := v.(int64)
	if !ok || uid <= 0 {
		return 0, false
	}
	return uid, true
}
