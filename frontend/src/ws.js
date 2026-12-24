import { getToken } from './api'

let socket = null
let reconnectTimer = null
let retryCount = 0
let manualClose = false
const listeners = new Set()

function emit(evt) {
  for (const fn of [...listeners]) {
    try {
      fn(evt)
    } catch (e) {
      console.error('ws listener error', e)
    }
  }
}

function buildUrl() {
  const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:'
  return `${proto}//${window.location.host}/douyin/ws/?token=${encodeURIComponent(getToken())}`
}

function scheduleReconnect() {
  if (reconnectTimer) return
  const delay = Math.min(1000 * 2 ** retryCount, 30000)
  retryCount += 1
  reconnectTimer = setTimeout(() => {
    reconnectTimer = null
    connectWS()
  }, delay)
}

export function connectWS() {
  const token = getToken()
  if (!token) return
  if (socket && (socket.readyState === WebSocket.OPEN || socket.readyState === WebSocket.CONNECTING)) return
  if (reconnectTimer) {
    clearTimeout(reconnectTimer)
    reconnectTimer = null
  }
  manualClose = false
  let ws
  try {
    ws = new WebSocket(buildUrl())
  } catch (e) {
    scheduleReconnect()
    return
  }
  socket = ws
  ws.onopen = () => {
    retryCount = 0
    emit({ type: 'ws_connected' })
  }
  ws.onmessage = (event) => {
    try {
      const data = JSON.parse(event.data)
      emit(data)
    } catch (e) {
      // 忽略无法解析的消息
    }
  }
  ws.onclose = () => {
    if (socket === ws) socket = null
    emit({ type: 'ws_disconnected' })
    if (!manualClose && getToken()) scheduleReconnect()
  }
  ws.onerror = () => {
    // onclose 会负责重连
  }
}

export function disconnectWS() {
  manualClose = true
  if (reconnectTimer) {
    clearTimeout(reconnectTimer)
    reconnectTimer = null
  }
  retryCount = 0
  if (socket) {
    const ws = socket
    socket = null
    try {
      ws.close()
    } catch (e) {
      // ignore
    }
  }
  emit({ type: 'ws_disconnected' })
}

export function isWSConnected() {
  return !!socket && socket.readyState === WebSocket.OPEN
}

export function onWSMessage(cb) {
  listeners.add(cb)
  return () => listeners.delete(cb)
}
