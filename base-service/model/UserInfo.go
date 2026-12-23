package model

// User 对应用户表 user（不含任何非数据库列字段）。
type User struct {
	Id              int64
	Name            string
	FollowCount     int64
	FollowerCount   int64
	Avatar          string
	BackgroundImage string
	Signature       string
	TotalFavorited  int64
	WorkCount       int64
	FavoriteCount   int64
	Password        string
}
