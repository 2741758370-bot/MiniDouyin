package model

// Attention 对应关注关系表 attention：一行 (user_id, to_user_id) 表示 user_id 关注了 to_user_id。
type Attention struct {
	UserID   int64
	ToUserID int64
}
