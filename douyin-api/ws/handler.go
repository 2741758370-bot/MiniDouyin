package ws

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"demotest/common/config"
	"demotest/douyin-api/util"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"go.uber.org/zap"
)

var upgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
	CheckOrigin:     checkOrigin,
}

// checkOrigin 限制 WebSocket 跨域来源：空 Origin、同源、localhost/127.0.0.1 以及配置的 WS_ALLOWED_ORIGINS。
func checkOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	if strings.EqualFold(origin, "http://"+r.Host) || strings.EqualFold(origin, "https://"+r.Host) {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host == "localhost" || host == "127.0.0.1" || host == "::1" {
		return true
	}
	if config.WSAllowedOrigins != "" {
		for _, allowed := range strings.Split(config.WSAllowedOrigins, ",") {
			if strings.EqualFold(strings.TrimSpace(allowed), origin) {
				return true
			}
		}
	}
	return false
}

// ServeWS 处理 WebSocket 握手：GET /douyin/ws/?token=...
// 校验 JWT + Redis token 后升级连接并注册到 Hub，登录期间保持长连接。
func ServeWS(c *gin.Context) {
	token := c.Query("token")
	if token == "" {
		c.JSON(http.StatusUnauthorized, gin.H{
			"status_code": 401,
			"status_msg":  "您尚未登录",
		})
		return
	}
	uid, err := util.VerifyToken(token)
	if err != nil {
		zap.S().Warnw("WebSocket token 校验失败", "err", err)
		c.JSON(http.StatusUnauthorized, gin.H{
			"status_code": 401,
			"status_msg":  "登录已过期，请重新登录",
		})
		return
	}

	conn, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		zap.S().Warnw("WebSocket 升级失败", "uid", uid, "err", err)
		return
	}

	client := &Client{
		uid:  uid,
		conn: conn,
		send: make(chan []byte, sendBufferSize),
		hub:  DefaultHub,
	}
	DefaultHub.Register(client)
	zap.S().Infof("WebSocket 连接建立 uid=%d", uid)

	if welcome, err := json.Marshal(Event{Type: "connected", UserID: uid}); err == nil {
		select {
		case client.send <- welcome:
		default:
		}
	}
	go client.writePump()
	go client.readPump()
}
