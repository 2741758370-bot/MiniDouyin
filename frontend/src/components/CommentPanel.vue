<script setup>
import { ref, watch } from 'vue'
import { api } from '../api'
import { normalizeUser, toast } from '../utils'
import Avatar from './Avatar.vue'

const props = defineProps({
  video: { type: Object, required: true },
  open: { type: Boolean, default: false },
  sessionUserId: { type: Number, default: 0 },
})
const emit = defineEmits(['close', 'countChange', 'requireLogin'])

const comments = ref([])
const loading = ref(false)
const error = ref('')
const text = ref('')
const submitting = ref(false)
const listRef = ref(null)

function normalizeComment(c) {
  return {
    id: Number(c.id || 0),
    user: normalizeUser(c.user) || { id: 0, name: '未知用户' },
    content: c.content || '',
    create_date: c.create_date || '',
  }
}

async function load() {
  loading.value = true
  error.value = ''
  try {
    const data = await api.commentList(props.video.id)
    comments.value = (data.comment_list || []).map(normalizeComment)
  } catch (e) {
    error.value = e.message || '评论加载失败'
  } finally {
    loading.value = false
  }
}

watch(() => [props.open, props.video?.id], ([open]) => {
  if (open) {
    text.value = ''
    error.value = ''
    load()
  }
}, { immediate: true })

async function submit() {
  if (!props.sessionUserId) {
    emit('requireLogin')
    return
  }
  const content = text.value.trim()
  if (!content) {
    toast('评论内容不能为空', 'warning')
    return
  }
  submitting.value = true
  try {
    const data = await api.commentAction(props.video.id, 1, { commentText: content })
    if (data.comment) {
      comments.value.push(normalizeComment(data.comment))
    } else {
      await load()
    }
    text.value = ''
    emit('countChange', 1)
    toast('评论成功', 'success')
    requestAnimationFrame(() => {
      if (listRef.value) listRef.value.scrollTop = listRef.value.scrollHeight
    })
  } catch (e) {
    toast(e.message || '评论失败', 'error')
  } finally {
    submitting.value = false
  }
}

async function remove(c) {
  try {
    await api.commentAction(props.video.id, 2, { commentId: c.id })
    comments.value = comments.value.filter((x) => x.id !== c.id)
    emit('countChange', -1)
    toast('评论已删除', 'success')
  } catch (e) {
    toast(e.message || '删除失败', 'error')
  }
}
</script>

<template>
  <Teleport to="body">
    <div v-if="open" class="modal-mask comment-mask" @click.self="emit('close')">
      <aside class="comment-panel">
        <header class="comment-header">
          <h3>评论 <span>{{ video.comment_count || 0 }}</span></h3>
          <button class="modal-close inline" @click="emit('close')">✕</button>
        </header>

        <div ref="listRef" class="comment-list">
          <div v-if="loading" class="empty small">评论加载中...</div>
          <div v-else-if="error" class="empty small error-text">{{ error }}</div>
          <div v-else-if="!comments.length" class="empty small">
            <div class="empty-icon">💬</div>
            <p>还没有评论，快来抢沙发吧</p>
          </div>
          <div v-for="c in comments" :key="c.id" class="comment-item">
            <Avatar :src="c.user.avatar" :name="c.user.name" :id="c.user.id" :size="34" />
            <div class="comment-body">
              <div class="comment-meta">
                <span class="comment-name">{{ c.user.name || `用户 ${c.user.id}` }}</span>
                <span class="comment-date">{{ c.create_date }}</span>
              </div>
              <p class="comment-content">{{ c.content }}</p>
            </div>
            <button
              v-if="sessionUserId && c.user.id === sessionUserId"
              class="icon-btn danger small"
              title="删除评论"
              @click="remove(c)"
            >删除</button>
          </div>
        </div>

        <footer class="comment-footer">
          <input
            v-model="text"
            type="text"
            maxlength="500"
            :placeholder="sessionUserId ? '留下你的精彩评论...' : '登录后参与评论'"
            @keyup.enter="submit"
          />
          <button class="btn primary" :disabled="submitting" @click="submit">
            {{ submitting ? '发送中' : '发送' }}
          </button>
        </footer>
      </aside>
    </div>
  </Teleport>
</template>
