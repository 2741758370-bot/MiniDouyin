<script setup>
import { computed, ref, watch } from 'vue'
import { api } from '../api'
import { displayName, formatCount, mediaUrl, normalizeUser, normalizeVideo, toast } from '../utils'
import Avatar from './Avatar.vue'
import VideoCard from './VideoCard.vue'

const props = defineProps({
  userId: { type: Number, required: true },
  sessionUserId: { type: Number, default: 0 },
})
const emit = defineEmits(['openProfile', 'openChat', 'requireLogin', 'logout'])

const user = ref(null)
const loading = ref(false)
const error = ref('')
const tab = ref('works')
const loadingTab = ref(false)
const tabError = ref('')
const videos = ref([])
const users = ref([])
const busyFollow = ref(0)

const tabs = [
  { key: 'works', label: '作品' },
  { key: 'likes', label: '喜欢' },
  { key: 'following', label: '关注' },
  { key: 'followers', label: '粉丝' },
  { key: 'friends', label: '好友' },
]

const isSelf = computed(() => props.sessionUserId && props.userId === props.sessionUserId)
const coverStyle = computed(() => {
  const bg = mediaUrl(user.value?.background_image || '')
  return bg ? { backgroundImage: `url("${bg}")` } : {}
})

async function loadProfile() {
  user.value = null
  videos.value = []
  users.value = []
  error.value = ''
  if (!props.sessionUserId) {
    error.value = '请先登录后查看用户主页'
    return
  }
  if (!props.userId || props.userId <= 0) {
    error.value = '用户 ID 无效'
    return
  }
  loading.value = true
  try {
    const data = await api.getUserDetail(props.userId)
    if (!data.user) throw new Error('用户不存在')
    user.value = normalizeUser(data.user)
    tab.value = 'works'
    await loadTab('works')
  } catch (e) {
    error.value = e.message || '加载用户信息失败'
  } finally {
    loading.value = false
  }
}

async function loadTab(nextTab = tab.value) {
  loadingTab.value = true
  tabError.value = ''
  try {
    if (nextTab === 'works') {
      const data = await api.publishList(props.userId)
      videos.value = (data.video_list || []).map(normalizeVideo).filter(Boolean)
      users.value = []
    } else if (nextTab === 'likes') {
      const data = await api.favoriteList(props.userId)
      videos.value = (data.video_list || []).map(normalizeVideo).filter(Boolean)
      users.value = []
    } else {
      let data
      if (nextTab === 'following') data = await api.followList(props.userId)
      else if (nextTab === 'followers') data = await api.followerList(props.userId)
      else data = await api.friendList(props.userId)
      users.value = (data.user_list || []).map(normalizeUser).filter(Boolean)
      videos.value = []
    }
  } catch (e) {
    tabError.value = e.message || '加载失败'
    videos.value = []
    users.value = []
  } finally {
    loadingTab.value = false
  }
}

function switchTab(key) {
  if (tab.value === key) return
  tab.value = key
  loadTab(key)
}

async function toggleHeaderFollow() {
  if (!user.value || busyFollow.value) return
  busyFollow.value = user.value.id
  const next = !user.value.is_follow
  try {
    await api.relationAction(user.value.id, next ? 1 : 2)
    user.value.is_follow = next
    user.value.follower_count = Math.max(0, user.value.follower_count + (next ? 1 : -1))
    toast(next ? '关注成功' : '已取消关注', 'success')
  } catch (e) {
    toast(e.message || '操作失败', 'error')
  } finally {
    busyFollow.value = 0
  }
}

async function toggleItemFollow(item) {
  if (!item || item.id === props.sessionUserId || busyFollow.value) return
  busyFollow.value = item.id
  const next = !item.is_follow
  try {
    await api.relationAction(item.id, next ? 1 : 2)
    item.is_follow = next
    toast(next ? '关注成功' : '已取消关注', 'success')
  } catch (e) {
    toast(e.message || '操作失败', 'error')
  } finally {
    busyFollow.value = 0
  }
}

function openUser(id) {
  if (!id || id === props.userId) return
  emit('openProfile', id)
}

watch(() => [props.userId, props.sessionUserId], () => {
  loadProfile()
}, { immediate: true })
</script>

<template>
  <section class="profile-page">
    <div v-if="loading" class="state-box">
      <div class="spinner"></div>
      <p>加载用户信息...</p>
    </div>

    <div v-else-if="error && !user" class="state-box">
      <div class="empty-icon">👤</div>
      <p>{{ error }}</p>
      <button v-if="!sessionUserId" class="btn primary" @click="emit('requireLogin')">去登录</button>
      <button v-else class="btn ghost" @click="loadProfile">重试</button>
    </div>

    <template v-else-if="user">
      <div class="profile-header">
        <div class="profile-cover" :style="coverStyle">
          <div class="profile-cover-shade"></div>
        </div>
        <div class="profile-main">
          <Avatar :src="user.avatar" :name="user.name" :id="user.id" :size="96" />
          <div class="profile-meta">
            <h1>{{ displayName(user.name, user.id) }}</h1>
            <p class="signature">{{ user.signature || '这个人很懒，还没有填写简介' }}</p>
            <div class="profile-badges">
              <span class="badge">ID {{ user.id }}</span>
              <span v-if="isSelf" class="badge accent">这是你</span>
            </div>
          </div>
          <div class="profile-buttons">
            <template v-if="!isSelf">
              <button
                class="btn"
                :class="user.is_follow ? 'ghost' : 'primary'"
                :disabled="busyFollow === user.id"
                @click="toggleHeaderFollow"
              >
                {{ user.is_follow ? '已关注' : '+ 关注' }}
              </button>
              <button class="btn ghost" @click="emit('openChat', user)">发消息</button>
            </template>
            <button v-else class="btn ghost" @click="emit('logout')">退出登录</button>
          </div>
        </div>

        <div class="profile-stats">
          <button class="stat" @click="switchTab('works')">
            <strong>{{ formatCount(user.work_count) }}</strong><span>作品</span>
          </button>
          <button class="stat" @click="switchTab('likes')">
            <strong>{{ formatCount(user.favorite_count) }}</strong><span>喜欢</span>
          </button>
          <button class="stat" @click="switchTab('following')">
            <strong>{{ formatCount(user.follow_count) }}</strong><span>关注</span>
          </button>
          <button class="stat" @click="switchTab('followers')">
            <strong>{{ formatCount(user.follower_count) }}</strong><span>粉丝</span>
          </button>
          <div class="stat">
            <strong>{{ formatCount(user.total_favorited) }}</strong><span>获赞</span>
          </div>
        </div>
      </div>

      <div class="profile-tabs">
        <button v-for="t in tabs" :key="t.key" :class="{ active: tab === t.key }" @click="switchTab(t.key)">
          {{ t.label }}
        </button>
      </div>

      <div v-if="loadingTab" class="state-box small">
        <div class="spinner"></div>
        <p>加载中...</p>
      </div>

      <div v-else-if="tabError" class="state-box small">
        <p class="error-text">{{ tabError }}</p>
        <button class="btn ghost" @click="loadTab()">重试</button>
      </div>

      <template v-else>
        <div v-if="tab === 'works' || tab === 'likes'">
          <div v-if="videos.length" class="video-grid">
            <VideoCard
              v-for="video in videos"
              :key="video.id"
              :video="video"
              :session-user-id="sessionUserId"
              compact
              @openProfile="openUser"
              @requireLogin="emit('requireLogin')"
            />
          </div>
          <div v-else class="state-box small">
            <div class="empty-icon">{{ tab === 'works' ? '🎬' : '❤️' }}</div>
            <p>{{ tab === 'works' ? '还没有发布作品' : '还没有喜欢的视频' }}</p>
          </div>
        </div>

        <div v-else>
          <div v-if="users.length" class="user-list">
            <div v-for="item in users" :key="item.id" class="user-row" @click="openUser(item.id)">
              <Avatar :src="item.avatar" :name="item.name" :id="item.id" :size="52" />
              <div class="user-row-main">
                <div class="user-row-name">
                  {{ displayName(item.name, item.id) }}
                  <span v-if="item.id === sessionUserId" class="badge accent">我</span>
                </div>
                <div class="user-row-sub">
                  {{ item.signature || `粉丝 ${formatCount(item.follower_count)} · 关注 ${formatCount(item.follow_count)}` }}
                </div>
                <div v-if="tab === 'friends' && item.message" class="friend-message">
                  {{ item.msgType === 1 ? '我：' : '' }}{{ item.message }}
                </div>
              </div>
              <div class="user-row-actions" @click.stop>
                <button v-if="tab === 'friends'" class="btn primary small" @click="emit('openChat', item)">聊天</button>
                <button
                  v-if="item.id !== sessionUserId"
                  class="btn small"
                  :class="item.is_follow ? 'ghost' : 'primary'"
                  :disabled="busyFollow === item.id"
                  @click="toggleItemFollow(item)"
                >
                  {{ item.is_follow ? '已关注' : '+ 关注' }}
                </button>
              </div>
            </div>
          </div>
          <div v-else class="state-box small">
            <div class="empty-icon">{{ tab === 'friends' ? '💬' : '👥' }}</div>
            <p>{{ tab === 'following' ? '还没有关注任何人' : tab === 'followers' ? '还没有粉丝' : '还没有互相关注的好友' }}</p>
          </div>
        </div>
      </template>
    </template>
  </section>
</template>
