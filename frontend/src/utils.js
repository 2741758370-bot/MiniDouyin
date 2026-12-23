// 把后端返回的本地媒体地址（http://127.0.0.1:8080/media/...）转为同源相对路径，
// 这样开发时走 Vite proxy、部署时走 Nginx /media 代理都能正常加载。
export function mediaUrl(url) {
  if (!url) return ''
  try {
    const u = new URL(url, window.location.origin)
    if ((u.hostname === '127.0.0.1' || u.hostname === 'localhost') && (u.port === '8080' || u.port === '')) {
      return u.pathname + u.search
    }
    return url
  } catch (e) {
    return url
  }
}

export function formatCount(n) {
  const num = Number(n || 0)
  if (num >= 10000) {
    const w = num / 10000
    return `${w >= 10 ? w.toFixed(0) : w.toFixed(1)}w`
  }
  return String(num)
}

export function formatDateTime(value) {
  if (!value) return ''
  // 毫秒时间戳字符串/数字
  if (/^\d+$/.test(String(value))) {
    const ms = Number(value)
    const d = new Date(ms)
    if (Number.isNaN(d.getTime())) return String(value)
    const pad = (x) => String(x).padStart(2, '0')
    return `${d.getMonth() + 1}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`
  }
  return String(value)
}

export function normalizeUser(u) {
  if (!u) return null
  return {
    id: Number(u.id || 0),
    name: u.name || '',
    follow_count: Number(u.follow_count || 0),
    follower_count: Number(u.follower_count || 0),
    is_follow: !!u.is_follow,
    avatar: u.avatar || '',
    background_image: u.background_image || '',
    signature: u.signature || '',
    total_favorited: Number(u.total_favorited || 0),
    work_count: Number(u.work_count || 0),
    favorite_count: Number(u.favorite_count || 0),
    message: u.message || '',
    msgType: Number(u.msgType || u.msg_type || 0),
  }
}

export function normalizeVideo(v) {
  if (!v) return null
  return {
    id: Number(v.id || 0),
    author: normalizeUser(v.author) || { id: 0, name: '未知用户', is_follow: false },
    play_url: v.play_url || '',
    cover_url: v.cover_url || '',
    favorite_count: Number(v.favorite_count || 0),
    comment_count: Number(v.comment_count || 0),
    is_favorite: !!v.is_favorite,
    title: v.title || '',
  }
}

export function displayName(name, id) {
  return name || `用户 ${id || ''}`
}

export function toast(message, type = 'info') {
  window.dispatchEvent(new CustomEvent('md-toast', { detail: { message, type } }))
}
