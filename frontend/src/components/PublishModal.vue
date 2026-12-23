<script setup>
import { ref, watch } from 'vue'
import { api } from '../api'
import { toast } from '../utils'

const props = defineProps({
  modelValue: { type: Boolean, default: false },
})
const emit = defineEmits(['update:modelValue', 'published'])

const title = ref('')
const file = ref(null)
const fileInput = ref(null)
const submitting = ref(false)
const error = ref('')

const allowedExts = ['.mp4', '.mov', '.webm', '.avi', '.mkv', '.flv']
const maxSize = 200 * 1024 * 1024

watch(() => props.modelValue, (open) => {
  if (open) {
    title.value = ''
    file.value = null
    error.value = ''
    if (fileInput.value) fileInput.value.value = ''
  }
})

function close() {
  if (submitting.value) return
  emit('update:modelValue', false)
}

function pickFile(e) {
  const f = e.target.files && e.target.files[0]
  error.value = ''
  if (!f) {
    file.value = null
    return
  }
  const name = f.name.toLowerCase()
  if (!allowedExts.some((ext) => name.endsWith(ext))) {
    error.value = '仅支持 mp4 / mov / webm / avi / mkv / flv 格式'
    file.value = null
    e.target.value = ''
    return
  }
  if (f.size > maxSize) {
    error.value = '视频文件不能超过 200MB'
    file.value = null
    e.target.value = ''
    return
  }
  file.value = f
}

async function submit() {
  if (!file.value) {
    error.value = '请选择要上传的视频文件'
    return
  }
  submitting.value = true
  error.value = ''
  try {
    await api.publish(title.value.trim(), file.value)
    toast('视频发布成功', 'success')
    emit('published')
    emit('update:modelValue', false)
  } catch (e) {
    error.value = e.message || '发布失败'
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <Teleport to="body">
    <div v-if="modelValue" class="modal-mask center" @click.self="close">
      <div class="publish-card">
        <button class="modal-close" @click="close">✕</button>
        <h2>发布视频</h2>
        <p class="muted">上传本地视频，分享你的精彩瞬间</p>

        <label class="field">
          <span>视频标题</span>
          <input v-model="title" type="text" maxlength="100" placeholder="给视频起个标题（可选）" />
        </label>

        <label class="upload-drop" :class="{ hasFile: !!file }">
          <input ref="fileInput" type="file" accept="video/mp4,video/quicktime,video/webm,video/x-msvideo,video/x-matroska,video/x-flv" @change="pickFile" />
          <template v-if="file">
            <div class="upload-icon">🎞️</div>
            <strong>{{ file.name }}</strong>
            <small>{{ (file.size / 1024 / 1024).toFixed(2) }} MB · 点击可重新选择</small>
          </template>
          <template v-else>
            <div class="upload-icon">⬆️</div>
            <strong>点击选择视频文件</strong>
            <small>支持 mp4 / mov / webm / avi / mkv / flv，最大 200MB</small>
          </template>
        </label>

        <p v-if="error" class="form-error">{{ error }}</p>
        <div class="publish-actions">
          <button class="btn ghost" :disabled="submitting" @click="close">取消</button>
          <button class="btn primary" :disabled="submitting" @click="submit">
            {{ submitting ? '上传中...' : '立即发布' }}
          </button>
        </div>
      </div>
    </div>
  </Teleport>
</template>
