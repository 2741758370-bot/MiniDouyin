<script setup>
import { nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { api } from '../api'
import { isWSConnected, onWSMessage } from '../ws'
import { displayName, formatDateTime, normalizeUser, toast } from '../utils'
import Avatar from './Avatar.vue'

const props = defineProps({
  initialUserId: { type: Number, default: 0 },
  sessionUserId: { type: Number, default: 0 },
})
const emit = defineEmits(['openProfile', 'requireLogin'])

const friends = ref([])
const friendsLoading = ref(false)
const friendsError = ref('')
const selectedId = ref(0)
const peer = ref(null)
const messages = ref([])
const loadingChat = ref(false)
const chatError = ref('')
const text = ref('')
const sending = ref(false)
const chatListRef = ref(null)
let pollTimer = null
let polling = false
let offWs = null
const wsConnected = ref(isWSConnected())

function normalizeMessage(m) {
  return {
    id: Number(m.id || 0),
    to_user_id: Number(m.to_user_id || 0),
    from_user_id: Number(m.from_user_id || 0),
    content: m.content || '',
    create_time: m.create_time || '',
  }
}

function calcLastTime() {
  let max = 0
  for (const m of messages.value) {
    const n = Number(m.create_time || 0)
    if (n > max) max = n
  }
  return max
}

function scrollBottom() {
  nextTick(() => {
    if (chatListRef.value) chatListRef.value.scrollTop = chatListRef.value.scrollHeight
  })
}

function updateFriendPreview(msg) {
  const f = friends.value.find((x) => x.id === selectedId.value)
  if (f && msg) f.message = msg.content || ''
}

async function loadFullChat(silent = false) {
  if (!selectedId.value) return
  if (!silent) loadingChat.value = true
  chatError.value = ''
  try {
    const data = await api.messageChat(selectedId.value, 0)
    messages.value = (data.message_list || []).map(normalizeMessage)
    scrollBottom()
  } catch (e) {
    chatError.value = e.message || '聊天记录加载失败'
  } finally {
    loadingChat.value = false
  }
}

async function pollOnce() {
  if (!selectedId.value || polling) return
  polling = true
  try {
    const pre = calcLastTime()
    const data = await api.messageChat(selectedId.value, pre)
    const list = (data.message_list || []).map(normalizeMessage)
    if (list.length) {
      const existing = new Set(messages.value.map((m) => m.id))
      const fresh = list.filter((m) => !existing.has(m.id))
      if (fresh.length) {
        messages.value.push(...fresh)
        updateFriendPreview(fresh[fresh.length - 1])
        scrollBottom()
      }
    }
  } catch (e) {
    // 轮询失败静默忽略，下次继续
  } finally {
    polling = false
  }
}

function startPolling() {
  stopPolling()
  pollTimer = setInterval(pollOnce, 3000)
}

function stopPolling() {
  if (pollTimer) {
    clearInterval(pollTimer)
    pollTimer = null
  }
}

async function selectPeer(item) {
  selectedId.value = item.id
  peer.value = normalizeUser(item)
  messages.value = []
  chatError.value = ''
  text.value = ''
  await loadFullChat()
  if (isWSConnected()) {
    wsConnected.value = true
    stopPolling()
  } else {
    wsConnected.value = false
    startPolling()
  }
}

async function loadFriends() {
  friendsLoading.value = true
  friendsError.value = ''
  try {
    const data = await api.friendList(props.sessionUserId)
    const list = (data.user_list || []).map(normalizeUser).filter(Boolean)
    friends.value = list

    if (props.initialUserId) {
      let target = list.find((f) => f.id === props.initialUserId)
      if (!target) {
        // 从主页点“发消息”进来的非好友，补一个临时会话对象
        try {
          const u = await api.getUserDetail(props.initialUserId)
          target = normalizeUser(u.user)
          if (target) friends.value = [target, ...list]
        } catch (e) {
          target = { id: props.initialUserId, name: `用户 ${props.initialUserId}`, avatar: '' }
          friends.value = [target, ...list]
        }
      }
      if (target) await selectPeer(target)
    } else if (list.length) {
      await selectPeer(list[0])
    }
  } catch (e) {
    friendsError.value = e.message || '好友列表加载失败'
  } finally {
    friendsLoading.value = false
  }
}

async function send() {
  const content = text.value.trim()
  if (!selectedId.value) return
  if (!content) {
    toast('消息内容不能为空', 'warning')
    return
  }
  if (sending.value) return
  sending.value = true
  try {
    await api.messageAction(selectedId.value, content)
    text.value = ''
    await loadFullChat(true)
    updateFriendPreview({ content })
    scrollBottom()
  } catch (e) {
    toast(e.message || '发送失败', 'error')
  } finally {
    sending.value = false
  }
}

function onKeydown(e) {
  if (e.key === 'Enter' && !e.shiftKey) {
    e.preventDefault()
    send()
  }
}

onMounted(() => {
  if (!props.sessionUserId) {
    emit('requireLogin')
    return
  }
  offWs = onWSMessage((evt) => {
    if (evt.type === 'ws_connected') {
      wsConnected.value = true
      stopPolling()
    } else if (evt.type === 'ws_disconnected') {
      wsConnected.value = false
      if (selectedId.value) startPolling()
    } else if (evt.type === 'new_message') {
      if (evt.from_user_id === selectedId.value) {
        pollOnce()
      } else {
        toast('收到一条新私信', 'info')
      }
    }
  })
  loadFriends()
})

watch(() => props.initialUserId, (val) => {
  if (val && val !== selectedId.value && props.sessionUserId) loadFriends()
})

onUnmounted(() => {
  stopPolling()
  if (offWs) offWs()
})
</script>

<template>
  <section class="chat-page">
    <div v-if="!sessionUserId" class="state-box">
      <div class="empty-icon">💬</div>
      <p>登录后查看私信</p>
      <button class="btn primary" @click="emit('requireLogin')">去登录</button>
    </div>

    <div v-else class="chat-layout">
      <aside class="chat-sidebar">
        <div class="chat-sidebar-head">
          <h2>私信</h2>
          <span class="badge">{{ friends.length }} 位好友</span>
        </div>
        <div v-if="friendsLoading" class="state-box small"><div class="spinner"></div></div>
        <div v-else-if="friendsError" class="state-box small">
          <p class="error-text">{{ friendsError }}</p>
          <button class="btn ghost small" @click="loadFriends">重试</button>
        </div>
        <div v-else-if="!friends.length" class="state-box small">
          <div class="empty-icon">👥</div>
          <p>还没有互关好友</p>
          <small>互相关注后即可在这里聊天</small>
        </div>
        <div v-else class="friend-list">
          <button
            v-for="f in friends"
            :key="f.id"
            class="friend-item"
            :class="{ active: f.id === selectedId }"
            @click="selectPeer(f)"
          >
            <Avatar :src="f.avatar" :name="f.name" :id="f.id" :size="44" />
            <div class="friend-text">
              <strong>{{ displayName(f.name, f.id) }}</strong>
              <span>{{ f.message || '暂无聊天记录' }}</span>
            </div>
          </button>
        </div>
      </aside>

      <div class="chat-main">
        <template v-if="peer">
          <header class="chat-header">
            <Avatar :src="peer.avatar" :name="peer.name" :id="peer.id" :size="40" />
            <div class="chat-peer-name">
              <strong>{{ displayName(peer.name, peer.id) }}</strong>
              <small>ID {{ peer.id }}</small>
            </div>
            <button class="btn ghost small" @click="emit('openProfile', peer.id)">查看主页</button>
          </header>

          <div ref="chatListRef" class="chat-messages">
            <div v-if="loadingChat" class="state-box small"><div class="spinner"></div></div>
            <div v-else-if="chatError" class="state-box small">
              <p class="error-text">{{ chatError }}</p>
              <button class="btn ghost small" @click="loadFullChat()">重试</button>
            </div>
            <div v-else-if="!messages.length" class="state-box small">
              <div class="empty-icon">👋</div>
              <p>还没有消息，打个招呼吧</p>
            </div>
            <template v-else>
              <div
                v-for="m in messages"
                :key="m.id"
                class="message-row"
                :class="{ mine: m.from_user_id === sessionUserId }"
              >
                <Avatar
                  v-if="m.from_user_id !== sessionUserId"
                  :src="peer.avatar"
                  :name="peer.name"
                  :id="peer.id"
                  :size="32"
                />
                <div class="message-bubble">
                  <p>{{ m.content }}</p>
                  <span class="message-time">{{ formatDateTime(m.create_time) }}</span>
                </div>
              </div>
            </template>
          </div>

          <footer class="chat-input">
            <textarea
              v-model="text"
              rows="2"
              maxlength="1000"
              placeholder="输入消息，Enter 发送，Shift+Enter 换行"
              @keydown="onKeydown"
            ></textarea>
            <button class="btn primary" :disabled="sending" @click="send">{{ sending ? '发送中...' : '发送' }}</button>
          </footer>
        </template>
        <div v-else class="state-box">
          <div class="empty-icon">💬</div>
          <p>选择一位好友开始聊天</p>
        </div>
      </div>
    </div>
  </section>
</template>
