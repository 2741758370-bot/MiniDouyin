-- 抖音基础版 本地初始化 SQL（对照各服务 model / 手写查询整理）
-- 使用方法：mysql -uroot -p123456 --default-character-set=utf8mb4 < init.sql
--
-- 时间字段约定（DB-07）：业务时间统一为 BIGINT Unix 毫秒级时间戳
--   videos.created_time、message.create_time、favorites.create_time、comments.create_date 均为毫秒
--   例外：comments.deleted_at 为 GORM 软删除时间（DATETIME，本地时区；DSN loc=Local，容器部署 TZ=Asia/Shanghai）

CREATE DATABASE IF NOT EXISTS `douyin`
  DEFAULT CHARACTER SET utf8mb4
  COLLATE utf8mb4_unicode_ci;

USE `douyin`;

-- 1. 用户表（对应 base-service/model/UserInfo.go 的 model.User）
CREATE TABLE IF NOT EXISTS `user` (
  `id`               BIGINT       NOT NULL AUTO_INCREMENT COMMENT '用户ID（自增主键）',
  `name`             VARCHAR(255) NOT NULL DEFAULT ''       COMMENT '用户名',
  `password`         VARCHAR(255) NOT NULL DEFAULT ''       COMMENT 'PBKDF2 密码哈希，格式 $pbkdf2-sha512$盐$哈希',
  `follow_count`     BIGINT       NOT NULL DEFAULT 0        COMMENT '关注总数',
  `follower_count`   BIGINT       NOT NULL DEFAULT 0        COMMENT '粉丝总数',
  `avatar`           VARCHAR(1024) NOT NULL DEFAULT ''      COMMENT '头像URL',
  `background_image` VARCHAR(1024) NOT NULL DEFAULT ''      COMMENT '背景图URL',
  `signature`        VARCHAR(512) NOT NULL DEFAULT ''       COMMENT '个性签名',
  `total_favorited`  BIGINT       NOT NULL DEFAULT 0        COMMENT '获赞总数',
  `work_count`       BIGINT       NOT NULL DEFAULT 0        COMMENT '作品数量',
  `favorite_count`   BIGINT       NOT NULL DEFAULT 0        COMMENT '喜欢数量',
  PRIMARY KEY (`id`),
  UNIQUE KEY `idx_user_name` (`name`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='用户表';

-- 2. 视频表（对应 base-service/handler/video.go、douyin-api/api/video.go 的 Video）
CREATE TABLE IF NOT EXISTS `videos` (
  `video_id`       BIGINT        NOT NULL AUTO_INCREMENT COMMENT '视频ID（自增主键）',
  `user_id`        BIGINT        NOT NULL DEFAULT 0       COMMENT '发布者用户ID',
  `play_url`       VARCHAR(1024) NOT NULL DEFAULT ''      COMMENT '播放地址',
  `cover_url`      VARCHAR(1024) NOT NULL DEFAULT ''      COMMENT '封面地址',
  `favorite_count` BIGINT        NOT NULL DEFAULT 0       COMMENT '点赞数',
  `comment_count`  BIGINT        NOT NULL DEFAULT 0       COMMENT '评论数',
  `title`          VARCHAR(255)  NOT NULL DEFAULT ''      COMMENT '视频标题',
  `created_time`   BIGINT        NOT NULL DEFAULT 0       COMMENT '发布时间（Unix 毫秒级时间戳）',
  `status`         TINYINT       NOT NULL DEFAULT 1       COMMENT '视频封面处理状态：0处理中 1就绪 2失败',
  PRIMARY KEY (`video_id`),
  KEY `idx_videos_user` (`user_id`),
  KEY `idx_videos_created_video` (`created_time`, `video_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='视频表';

-- 3. 点赞（喜欢）表（对应 interaction-service/model/favorite.go 的 model.Favorite）
CREATE TABLE IF NOT EXISTS `favorites` (
  `user_id`     BIGINT   NOT NULL COMMENT '点赞的用户ID',
  `video_id`    BIGINT   NOT NULL COMMENT '被点赞的视频ID',
  `create_time` BIGINT NOT NULL DEFAULT 0 COMMENT '点赞时间（Unix 毫秒级时间戳）',
  PRIMARY KEY (`user_id`, `video_id`),
  KEY `idx_favorites_video` (`video_id`),
  KEY `idx_favorites_user_created` (`user_id`, `create_time`, `video_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='点赞/喜欢关系表';

-- 4. 评论表（对应 interaction-service/model/comment.go 的 model.Comment）
CREATE TABLE IF NOT EXISTS `comments` (
  `comment_id`  BIGINT   NOT NULL AUTO_INCREMENT COMMENT '评论ID',
  `video_id`    BIGINT   NOT NULL COMMENT '评论的视频ID',
  `user_id`     BIGINT   NOT NULL COMMENT '评论的用户ID',
  `content`     TEXT     NULL COMMENT '评论内容',
  `create_date` BIGINT   NOT NULL DEFAULT 0 COMMENT '评论时间（Unix 毫秒级时间戳）',
  `deleted_at`  DATETIME NULL DEFAULT NULL COMMENT '软删除时间（gorm.DeletedAt，NULL 表示未删除，本地时区）',
  PRIMARY KEY (`comment_id`),
  KEY `idx_comments_video_deleted_created` (`video_id`, `deleted_at`, `create_date`),
  KEY `idx_comments_user` (`user_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='评论表';

-- 5. 关注关系表（对应 social-service/handler/relation.go、base-service/handler/video.go 的 Attention）
-- 语义：user_id 关注了 to_user_id 的一条记录；双向都有记录 = 互相关注（好友）
CREATE TABLE IF NOT EXISTS `attention` (
  `user_id`    BIGINT NOT NULL COMMENT '关注者用户ID',
  `to_user_id` BIGINT NOT NULL COMMENT '被关注者用户ID',
  KEY `idx_attention_user` (`user_id`),
  KEY `idx_attention_to_user` (`to_user_id`),
  UNIQUE KEY `uk_attention_pair` (`user_id`, `to_user_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='关注关系表';

-- 6. 私信表（对应 social-service/handler/message.go 的 Message）
CREATE TABLE IF NOT EXISTS `message` (
  `msg_id`      BIGINT NOT NULL AUTO_INCREMENT COMMENT '消息ID',
  `content`     TEXT   NULL COMMENT '消息内容',
  `to_user_id`  BIGINT NOT NULL DEFAULT 0 COMMENT '接收者用户ID',
  `user_id`     BIGINT NOT NULL DEFAULT 0 COMMENT '发送者用户ID',
  `create_time` BIGINT NOT NULL DEFAULT 0 COMMENT '发送时间（毫秒级时间戳）',
  `action_type` INT    NOT NULL DEFAULT 0 COMMENT '消息动作类型',
  PRIMARY KEY (`msg_id`),
  KEY `idx_message_pair` (`user_id`, `to_user_id`, `create_time`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='私信表';

-- 7. 本地消息表（业务事务内写入，RabbitMQ 发布失败时作兜底重试）
CREATE TABLE IF NOT EXISTS `local_messages` (
  `id`            BIGINT      NOT NULL AUTO_INCREMENT COMMENT '自增主键',
  `event_id`      CHAR(36)    NOT NULL COMMENT '事件唯一ID（消费幂等）',
  `event_type`    VARCHAR(64) NOT NULL COMMENT '事件类型 favorite.like / comment.add / follow.add ...',
  `payload`       JSON        NOT NULL COMMENT '事件内容 JSON',
  `status`        TINYINT     NOT NULL DEFAULT 0 COMMENT '0待发送 1已发送 2发送失败',
  `retry_count`   INT         NOT NULL DEFAULT 0 COMMENT '重试次数',
  `next_retry_at` DATETIME    NULL DEFAULT NULL COMMENT '下次重试时间',
  `created_at`    DATETIME(3) NOT NULL COMMENT '创建时间',
  `sent_at`       DATETIME    NULL DEFAULT NULL COMMENT '发送成功时间',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_event_id` (`event_id`),
  KEY `idx_local_messages_status` (`status`, `next_retry_at`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='本地消息表（MQ 可靠投递兜底）';
