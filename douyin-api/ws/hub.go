// Package ws 封装私信实时推送的 WebSocket Hub：按用户 ID 管理多个在线连接。
package ws

import (
	"encoding/json"
	"log"
	"sync"

	"github.com/gorilla/websocket"
)

// Event 是服务端通过 WebSocket 推送给前端的事件。
type Event struct {
	Type       string `json:"type"`
	UserID     int64  `json:"user_id,omitempty"`
	FromUserID int64  `json:"from_user_id,omitempty"`
	ToUserID   int64  `json:"to_user_id,omitempty"`
	CreatedAt  int64  `json:"created_at,omitempty"`
}

// Client 表示一条 WebSocket 连接（一个浏览器标签页/设备）。
type Client struct {
	uid       int64
	conn      *websocket.Conn
	send      chan []byte
	hub       *Hub
	closeOnce sync.Once
}

// Hub 维护 uid -> 该用户所有在线连接。
type Hub struct {
	mu      sync.RWMutex
	clients map[int64]map[*Client]struct{}
}

// NewHub 创建空 Hub。
func NewHub() *Hub {
	return &Hub{clients: make(map[int64]map[*Client]struct{})}
}

// DefaultHub 是 API 进程内全局使用的 Hub。
var DefaultHub = NewHub()

// Register 登记一条连接。
func (h *Hub) Register(c *Client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.clients[c.uid] == nil {
		h.clients[c.uid] = make(map[*Client]struct{})
	}
	h.clients[c.uid][c] = struct{}{}
}

// Unregister 移除一条连接；用户没有连接时删除 key。
func (h *Hub) Unregister(c *Client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	conns := h.clients[c.uid]
	if conns == nil {
		return
	}
	delete(conns, c)
	if len(conns) == 0 {
		delete(h.clients, c.uid)
	}
}

// PushToUser 给该用户所有在线连接推送事件；0 条连接时静默跳过（离线消息靠数据库拉取）。
func (h *Hub) PushToUser(uid int64, ev Event) {
	data, err := json.Marshal(ev)
	if err != nil {
		log.Printf("WebSocket 事件序列化失败: %v", err)
		return
	}
	h.mu.RLock()
	conns := h.clients[uid]
	targets := make([]*Client, 0, len(conns))
	for c := range conns {
		targets = append(targets, c)
	}
	h.mu.RUnlock()

	for _, c := range targets {
		select {
		case c.send <- data:
		default:
			// 该连接发送队列已满，关闭慢连接，避免阻塞其他连接
			log.Printf("WebSocket 用户 %d 的某条连接发送缓冲已满，主动断开", uid)
			c.Close()
		}
	}
}

// CloseUser 断开某个用户的所有连接（退出登录/踢下线时调用）。
func (h *Hub) CloseUser(uid int64) {
	h.mu.RLock()
	conns := h.clients[uid]
	targets := make([]*Client, 0, len(conns))
	for c := range conns {
		targets = append(targets, c)
	}
	h.mu.RUnlock()
	for _, c := range targets {
		c.Close()
	}
}

// OnlineCount 返回某用户当前在线连接数（调试/测试用）。
func (h *Hub) OnlineCount(uid int64) int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.clients[uid])
}
