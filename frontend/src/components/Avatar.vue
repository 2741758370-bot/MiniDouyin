<script setup>
import { computed, ref, watch } from 'vue'

const props = defineProps({
  src: { type: String, default: '' },
  name: { type: String, default: '' },
  id: { type: [Number, String], default: '' },
  size: { type: [Number, String], default: 40 },
})

const failed = ref(false)
watch(() => props.src, () => { failed.value = false })

const initial = computed(() => {
  const n = (props.name || '').trim()
  return n ? n.slice(0, 1).toUpperCase() : '?'
})

const hue = computed(() => {
  const s = String(props.id || props.name || 'x')
  let h = 0
  for (let i = 0; i < s.length; i++) h = (h * 31 + s.charCodeAt(i)) % 360
  return h
})

const sizeStyle = computed(() => (typeof props.size === 'number' ? `${props.size}px` : props.size))
</script>

<template>
  <div
    class="avatar"
    :style="{
      width: sizeStyle,
      height: sizeStyle,
      fontSize: `calc(${sizeStyle} * 0.42)`,
      background: `linear-gradient(135deg, hsl(${hue} 72% 48%), hsl(${(hue + 45) % 360} 72% 34%))`,
    }"
  >
    <img v-if="src && !failed" :src="src" alt="" loading="lazy" @error="failed = true" />
    <span v-else>{{ initial }}</span>
  </div>
</template>
