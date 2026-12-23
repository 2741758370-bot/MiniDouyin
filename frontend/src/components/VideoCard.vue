<script setup>
import { computed, ref, watch } from 'vue'
import { api } from '../api'
import { formatCount, mediaUrl, normalizeVideo, toast } from '../utils'
import Avatar from './Avatar.vue'
import CommentPanel from './CommentPanel.vue'

const props = defineProps({
  video: { type: Object, required: true },
  sessionUserId: { type: Number, default: 0 },
  compact: { type: Boolean, default: false },
})
const emit = defineEmits(['openProfile', 'requireLogin'])

const v = ref(normalizeVideo(props.video))
const videoError = ref(false)
const liking = ref(false)
const following = ref(false)
const commentOpen = ref(false)

watch(() => props.video, (val) => {
  v.value = normalizeVideo(val)
  videoError.value = false
})

const playSrc = computed(() => mediaUrl(v.value.play_url))
const coverSrc = computed(() => mediaUrl(v.value.cover_url))
const isOwn = computed(() => props.sessionUserId && v.value.author.id === props.sessionUserId)
const fallbackStyle = computed(() => {
  return coverSrc.value ? { backgroundImage: `url("${coverSrc.value}")` } : {}
})

async function toggleLike() {
  if (!props.sessionUserId) {
    emit('requireLogin')
    return
  }
  if (liking.value) return
  liking.value = true
  const next = !v.value.is_favorite
  try {
    await api.favoriteAction(v.value.id, next ? 1 : 2)
    v.value.is_favorite = next
    v.value.favorite_count = Math.max(0, v.value.favorite_count + (next ? 1 : -1))
  } catch (e) {
    toast(e.message || '操作失败', 'error')
  } finally {
    liking.value = false
  }
}

async function toggleFollow() {
  if (!props.sessionUserId) {
    emit('requireLogin')
    return
  }
  if (following.value) return
  following.value = true
  const next = !v.value.author.is_follow
  try {
    await api.relationAction(v.value.author.id, next ? 1 : 2)
    v.value.author.is_follow = next
    toast(next ? '关注成功' : '已取消关注', 'success')
  } catch (e) {
    toast(e.message || '操作失败', 'error')
  } finally {
    following.value = false
  }
}

function onCountChange(delta) {
  v.value.comment_count = Math.max(0, v.value.comment_count + delta)
}

function openProfile() {
  emit('openProfile', v.value.author.id)
}
</script>

<template>
  <article class="video-card" :class="{ compact }">
    <!-- 列表流卡片 -->
    <template v-if="!compact">
      <div class="video-stage">
        <video
          v-if="playSrc && !videoError"
          class="video-player"
          :src="playSrc"
          :poster="coverSrc || undefined"
          controls
          playsinline
          preload="metadata"
          @error="videoError = true"
        ></video>
        <div v-else class="video-fallback" :style="fallbackStyle">
          <div class="fallback-shade"></div>
          <div class="fallback-content">
            <div class="fallback-icon">▶</div>
            <p>{{ playSrc ? '视频地址无法播放' : '暂无视频地址' }}</p>
            <small v-if="coverSrc">封面加载自 cover_url</small>
          </div>
        </div>

        <div class="video-overlay-top">
          <button class="author-chip" @click="openProfile">
            <Avatar :src="v.author.avatar" :name="v.author.name" :id="v.author.id" :size="44" />
            <span class="author-chip-text">
              <strong>{{ v.author.name || `用户 ${v.author.id}` }}</strong>
              <small>查看主页</small>
            </span>
          </button>
          <button
            v-if="!isOwn"
            class="follow-btn"
            :class="{ following: v.author.is_follow }"
            :disabled="following"
            @click.stop="toggleFollow"
          >
            {{ v.author.is_follow ? '已关注' : '+ 关注' }}
          </button>
        </div>

        <div class="video-actions">
          <button class="action-btn" :class="{ active: v.is_favorite }" title="点赞" :disabled="liking" @click="toggleLike">
            <span class="action-icon">{{ v.is_favorite ? '❤️' : '🤍' }}</span>
            <span>{{ formatCount(v.favorite_count) }}</span>
          </button>
          <button class="action-btn" title="评论" @click="commentOpen = true">
            <span class="action-icon">💬</span>
            <span>{{ formatCount(v.comment_count) }}</span>
          </button>
          <button class="action-btn" title="作者主页" @click="openProfile">
            <span class="action-icon">👤</span>
            <span>主页</span>
          </button>
        </div>

        <div class="video-overlay-bottom">
          <h2 class="video-title">{{ v.title || '无标题' }}</h2>
          <p class="video-sub">@{{ v.author.name || `用户 ${v.author.id}` }} · #{{ v.id }}</p>
        </div>
      </div>
    </template>

    <!-- 个人主页等网格卡片 -->
    <template v-else>
      <div class="grid-media">
        <video
          v-if="playSrc && !videoError"
          class="grid-video"
          :src="playSrc"
          :poster="coverSrc || undefined"
          controls
          playsinline
          preload="metadata"
          @error="videoError = true"
        ></video>
        <div v-else class="video-fallback grid-fallback" :style="fallbackStyle">
          <div class="fallback-shade"></div>
          <div class="fallback-content">
            <div class="fallback-icon small">▶</div>
            <small>{{ playSrc ? '视频无法播放' : '暂无视频' }}</small>
          </div>
        </div>
      </div>
      <div class="grid-info">
        <h4 class="grid-title" :title="v.title">{{ v.title || '无标题' }}</h4>
        <div class="grid-actions">
          <button class="mini-btn" :class="{ active: v.is_favorite }" :disabled="liking" @click="toggleLike">
            {{ v.is_favorite ? '❤️' : '🤍' }} {{ formatCount(v.favorite_count) }}
          </button>
          <button class="mini-btn" @click="commentOpen = true">💬 {{ formatCount(v.comment_count) }}</button>
          <button class="mini-btn" @click="openProfile">👤 {{ v.author.name || '主页' }}</button>
        </div>
      </div>
    </template>

    <CommentPanel
      :video="v"
      :open="commentOpen"
      :session-user-id="sessionUserId"
      @close="commentOpen = false"
      @countChange="onCountChange"
      @requireLogin="emit('requireLogin')"
    />
  </article>
</template>
