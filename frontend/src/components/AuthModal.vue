<script setup>
import { ref, watch } from 'vue'
import { api, saveAuth } from '../api'
import { toast } from '../utils'

const props = defineProps({
  modelValue: { type: Boolean, default: false },
  initialMode: { type: String, default: 'login' },
})
const emit = defineEmits(['update:modelValue', 'success'])

const mode = ref('login')
const username = ref('')
const password = ref('')
const loading = ref(false)
const error = ref('')

watch(() => props.modelValue, (open) => {
  if (open) {
    mode.value = props.initialMode || 'login'
    error.value = ''
  }
})

function close() {
  if (loading.value) return
  emit('update:modelValue', false)
}

function switchMode(next) {
  mode.value = next
  error.value = ''
}

async function submit() {
  const u = username.value.trim()
  const p = password.value
  if (!u || !p) {
    error.value = '请输入用户名和密码'
    return
  }
  loading.value = true
  error.value = ''
  try {
    const data = mode.value === 'login'
      ? await api.login(u, p)
      : await api.register(u, p)
    saveAuth({ token: data.token, userId: data.user_id, username: u })
    toast(mode.value === 'login' ? '登录成功' : '注册成功', 'success')
    emit('success', { token: data.token, userId: Number(data.user_id), username: u })
    emit('update:modelValue', false)
  } catch (e) {
    error.value = e.message || '操作失败'
  } finally {
    loading.value = false
  }
}
</script>

<template>
  <Teleport to="body">
    <div v-if="modelValue" class="modal-mask center" @click.self="close">
      <div class="auth-card">
        <button class="modal-close" @click="close">✕</button>
        <div class="auth-brand">
          <span class="brand-note">♪</span>
          <span>MiniDouyin</span>
        </div>
        <p class="auth-sub">记录美好生活</p>

        <div class="auth-tabs">
          <button :class="{ active: mode === 'login' }" @click="switchMode('login')">登录</button>
          <button :class="{ active: mode === 'register' }" @click="switchMode('register')">注册</button>
        </div>

        <form class="auth-form" @submit.prevent="submit">
          <label>
            <span>用户名</span>
            <input v-model="username" type="text" autocomplete="username" placeholder="输入用户名" maxlength="64" />
          </label>
          <label>
            <span>密码</span>
            <input v-model="password" type="password" :autocomplete="mode === 'login' ? 'current-password' : 'new-password'" placeholder="输入密码" maxlength="64" />
          </label>
          <p v-if="error" class="form-error">{{ error }}</p>
          <button class="btn primary block" type="submit" :disabled="loading">
            {{ loading ? '请稍候...' : (mode === 'login' ? '登录' : '注册并登录') }}
          </button>
        </form>
        <p class="auth-tip">
          {{ mode === 'login' ? '还没有账号？' : '已有账号？' }}
          <a href="#" @click.prevent="switchMode(mode === 'login' ? 'register' : 'login')">
            {{ mode === 'login' ? '立即注册' : '去登录' }}
          </a>
        </p>
      </div>
    </div>
  </Teleport>
</template>
