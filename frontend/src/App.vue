<script setup>
import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import {
  api,
  clearAuth,
  getStoredUserId,
  getStoredUsername,
  getToken,
  saveAuth,
} from './api'
import { normalizeUser } from './utils'
import { connectWS, disconnectWS } from './ws'
import Avatar from './components/Avatar.vue'
import AuthModal from './components/AuthModal.vue'
import FeedView from './components/FeedView.vue'
import ProfileView from './components/ProfileView.vue'
import ChatView from './components/ChatView.vue'
import PublishModal from './components/PublishModal.vue'

const view = ref('feed')
const authToken = ref(getToken())
const currentUserId = ref(getStoredUserId())
const currentUsername = ref(getStoredUsername())
const currentUser = ref(null)
const profileUserId = ref(0)
const chatUserId = ref(0)
const authOpen = ref(false)
const authMode = ref('login')
const publishOpen = ref(false)
const booting = ref(!!getToken())
const feedRef = ref(null)
const pendingAfterLogin = ref(null)

const toastState = reactive({ visible: false, message: '', type: 'info' })
let toastTimer = null

const isLoggedIn = computed(() => !!authToken.value && currentUserId.value > 0)

function showToast(message, type = 'info') {
  if (toastTimer) clearTimeout(toastTimer)
  toastState.message = message
  toastState.type = type
  toastState.visible = true
  toastTimer = setTimeout(() => { toastState.visible = false }, 2800)
}

function onToastEvent(e) {
  showToast(e.detail?.message || '', e.detail?.type || 'info')
}

function onUnauthorized() {
  if (!isLoggedIn.value) return
  disconnectWS()
  disconnectWS()
  clearAuth()
  authToken.value = ''
  currentUserId.value = 0
  currentUsername.value = ''
  currentUser.value = null
  profileUserId.value = 0
  chatUserId.value = 0
  view.value = 'feed'
  showToast('登录已过期，请重新登录', 'warning')
}

async function loadCurrentUser() {
  if (!getToken() || currentUserId.value <= 0) return
  try {
    const data = await api.getUserDetail(currentUserId.value)
    if (data.user) currentUser.value = normalizeUser(data.user)
  } catch (e) {
    // 401 由 md-unauthorized 事件统一处理；其他错误保留本地登录态
  }
}

function go(nextView) {
  view.value = nextView
  window.scrollTo({ top: 0, behavior: 'smooth' })
}

function requireLogin(mode = 'login') {
  authMode.value = mode
  authOpen.value = true
}

function openPublish() {
  if (!isLoggedIn.value) {
    pendingAfterLogin.value = () => { publishOpen.value = true }
    requireLogin('login')
    return
  }
  publishOpen.value = true
}

function openProfile(id) {
  const uid = Number(id || 0)
  if (!uid) return
  if (!isLoggedIn.value) {
    pendingAfterLogin.value = () => openProfile(uid)
    requireLogin('login')
    return
  }
  profileUserId.value = uid
  go('profile')
}

function openOwnProfile() {
  if (!isLoggedIn.value) {
    requireLogin('login')
    return
  }
  profileUserId.value = currentUserId.value
  go('profile')
}

function openChat(userOrId) {
  if (!isLoggedIn.value) {
    pendingAfterLogin.value = () => openChat(userOrId)
    requireLogin('login')
    return
  }
  const id = typeof userOrId === 'object' && userOrId ? Number(userOrId.id || 0) : Number(userOrId || 0)
  chatUserId.value = id
  go('chat')
}

async function onAuthSuccess(payload) {
  // AuthModal 已调用 saveAuth 写入 localStorage
  // authToken 是响应式的：即使重新登录的还是同一个用户 id，也能让 isLoggedIn 重新计算
  authToken.value = getToken()
  currentUserId.value = Number(payload.userId || 0)
  currentUsername.value = payload.username || ''
  connectWS()
  await loadCurrentUser()
  if (feedRef.value) feedRef.value.refresh()
  const pending = pendingAfterLogin.value
  pendingAfterLogin.value = null
  if (pending) pending()
}

async function handleLogout(silent = false) {
  if (!silent && getToken()) {
    try {
      await api.logout()
    } catch (e) {
      // 即使后端登出失败也清理本地登录态
    }
  }
  clearAuth()
  authToken.value = ''
  currentUserId.value = 0
  currentUsername.value = ''
  currentUser.value = null
  profileUserId.value = 0
  chatUserId.value = 0
  pendingAfterLogin.value = null
  view.value = 'feed'
  if (!silent) showToast('已退出登录', 'success')
}

function onPublished() {
  if (feedRef.value) feedRef.value.refresh()
  showToast('视频已发布，去首页看看', 'success')
}

onMounted(async () => {
  window.addEventListener('md-toast', onToastEvent)
  window.addEventListener('md-unauthorized', onUnauthorized)
  if (getToken() && currentUserId.value > 0) {
    await loadCurrentUser()
    connectWS()
  } else if (getToken()) {
    clearAuth()
    authToken.value = ''
  }
  booting.value = false
})

onBeforeUnmount(() => {
  window.removeEventListener('md-toast', onToastEvent)
  window.removeEventListener('md-unauthorized', onUnauthorized)
  if (toastTimer) clearTimeout(toastTimer)
  disconnectWS()
})
</script>

<template>
  <div v-if="booting" class="boot-screen">
    <div class="spinner"></div>
    <p>MiniDouyin 加载中...</p>
  </div>

  <div v-else class="app-shell">
    <aside class="sidebar">
      <button class="brand" @click="go('feed')">
        <span class="brand-note">♪</span>
        <span>Mini<em>Douyin</em></span>
      </button>

      <nav class="nav">
        <button :class="{ active: view === 'feed' }" @click="go('feed')">
          <span class="nav-ico">🏠</span><span>推荐</span>
        </button>
        <button @click="openPublish">
          <span class="nav-ico">➕</span><span>发布视频</span>
        </button>
        <button :class="{ active: view === 'profile' && profileUserId === currentUserId }" @click="openOwnProfile">
          <span class="nav-ico">👤</span><span>我的主页</span>
        </button>
        <button :class="{ active: view === 'chat' }" @click="openChat(0)">
          <span class="nav-ico">💬</span><span>私信</span>
        </button>
      </nav>

      <div class="sidebar-footer">
        <template v-if="isLoggedIn">
          <button class="me-card" @click="openOwnProfile">
            <Avatar :src="currentUser?.avatar" :name="currentUser?.name || currentUsername" :id="currentUserId" :size="42" />
            <div class="me-text">
              <strong>{{ currentUser?.name || currentUsername || `用户 ${currentUserId}` }}</strong>
              <small>查看个人主页</small>
            </div>
          </button>
          <button class="btn ghost small block" @click="handleLogout()">退出登录</button>
        </template>
        <template v-else>
          <p class="login-tip">登录后即可点赞、评论、发布视频</p>
          <button class="btn primary block" @click="requireLogin('login')">登录 / 注册</button>
        </template>
      </div>
    </aside>

    <main class="main-content">
      <header class="mobile-topbar">
        <button class="brand small" @click="go('feed')">
          <span class="brand-note">♪</span>
          <span>Mini<em>Douyin</em></span>
        </button>
        <div class="mobile-auth">
          <template v-if="isLoggedIn">
            <button class="mobile-user" @click="openOwnProfile">
              <Avatar :src="currentUser?.avatar" :name="currentUser?.name || currentUsername" :id="currentUserId" :size="28" />
              <span>{{ currentUser?.name || currentUsername || `用户 ${currentUserId}` }}</span>
            </button>
            <button class="btn ghost small" @click="handleLogout()">退出</button>
          </template>
          <button v-else class="btn primary small" @click="requireLogin('login')">登录 / 注册</button>
        </div>
      </header>

      <FeedView
        v-if="view === 'feed'"
        ref="feedRef"
        :session-user-id="currentUserId"
        @requireLogin="requireLogin"
        @openProfile="openProfile"
      />
      <ProfileView
        v-else-if="view === 'profile'"
        :key="`profile-${profileUserId}`"
        :user-id="profileUserId"
        :session-user-id="currentUserId"
        @openProfile="openProfile"
        @openChat="openChat"
        @requireLogin="requireLogin"
        @logout="handleLogout()"
      />
      <ChatView
        v-else-if="view === 'chat'"
        :key="`chat-${chatUserId}`"
        :initial-user-id="chatUserId"
        :session-user-id="currentUserId"
        @openProfile="openProfile"
        @requireLogin="requireLogin"
      />
    </main>

    <AuthModal v-model="authOpen" :initial-mode="authMode" @success="onAuthSuccess" />
    <PublishModal v-model="publishOpen" @published="onPublished" />

    <Transition name="toast">
      <div v-if="toastState.visible" class="toast" :class="toastState.type">
        {{ toastState.message }}
      </div>
    </Transition>
  </div>
</template>
