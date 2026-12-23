<script setup>
import { onMounted, ref, watch } from 'vue'
import { api } from '../api'
import { normalizeVideo } from '../utils'
import VideoCard from './VideoCard.vue'

const props = defineProps({
  sessionUserId: { type: Number, default: 0 },
})
const emit = defineEmits(['requireLogin', 'openProfile'])

const videos = ref([])
const loading = ref(false)
const loadingMore = ref(false)
const error = ref('')
const nextTime = ref(0)
const hasMore = ref(true)

async function load(reset = false) {
  if (reset) {
    loading.value = true
    error.value = ''
    nextTime.value = 0
    hasMore.value = true
  } else {
    if (loadingMore.value || !hasMore.value) return
    loadingMore.value = true
  }
  try {
    const data = await api.feed(reset ? 0 : nextTime.value)
    const list = (data.video_list || []).map(normalizeVideo).filter(Boolean)
    if (reset) {
      videos.value = list
    } else {
      const existing = new Set(videos.value.map((x) => x.id))
      videos.value.push(...list.filter((x) => !existing.has(x.id)))
    }
    const nt = Number(data.next_time || 0)
    if (!list.length || !nt || nt === nextTime.value) {
      hasMore.value = false
    } else {
      nextTime.value = nt
    }
  } catch (e) {
    error.value = e.message || '视频流加载失败'
  } finally {
    loading.value = false
    loadingMore.value = false
  }
}

function refresh() {
  return load(true)
}

watch(() => props.sessionUserId, () => {
  // 登录状态变化后刷新点赞/关注状态
  load(true)
})

onMounted(() => load(true))

defineExpose({ refresh })
</script>

<template>
  <section class="feed-page">
    <div class="feed-head">
      <div>
        <h1>推荐</h1>
        <p>发现精彩短视频，双击生活每一刻</p>
      </div>
      <button class="btn ghost" :disabled="loading" @click="load(true)">刷新</button>
    </div>

    <div v-if="loading" class="state-box">
      <div class="spinner"></div>
      <p>正在加载视频...</p>
    </div>

    <div v-else-if="error && !videos.length" class="state-box">
      <div class="empty-icon">⚠️</div>
      <p>{{ error }}</p>
      <button class="btn primary" @click="load(true)">重试</button>
    </div>

    <div v-else-if="!videos.length" class="state-box">
      <div class="empty-icon">🎬</div>
      <p>还没有视频，去发布第一条吧</p>
    </div>

    <div v-else class="feed-list">
      <VideoCard
        v-for="video in videos"
        :key="video.id"
        :video="video"
        :session-user-id="sessionUserId"
        @openProfile="(id) => emit('openProfile', id)"
        @requireLogin="emit('requireLogin')"
      />
      <div class="load-more">
        <button v-if="hasMore" class="btn ghost" :disabled="loadingMore" @click="load(false)">
          {{ loadingMore ? '加载中...' : '加载更多' }}
        </button>
        <span v-else class="muted">已经到底啦</span>
      </div>
    </div>
  </section>
</template>
