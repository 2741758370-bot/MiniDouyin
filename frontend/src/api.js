export class ApiError extends Error {
  constructor(message, code) {
    super(message)
    this.name = 'ApiError'
    this.code = code
  }
}

const TOKEN_KEY = 'minidouyin_token'
const USER_ID_KEY = 'minidouyin_user_id'
const USERNAME_KEY = 'minidouyin_username'

export function getToken() {
  return localStorage.getItem(TOKEN_KEY) || ''
}

export function getStoredUserId() {
  return Number(localStorage.getItem(USER_ID_KEY) || 0)
}

export function getStoredUsername() {
  return localStorage.getItem(USERNAME_KEY) || ''
}

export function saveAuth({ token, userId, username }) {
  if (token) localStorage.setItem(TOKEN_KEY, token)
  if (userId) localStorage.setItem(USER_ID_KEY, String(userId))
  if (username) localStorage.setItem(USERNAME_KEY, username)
}

export function clearAuth() {
  localStorage.removeItem(TOKEN_KEY)
  localStorage.removeItem(USER_ID_KEY)
  localStorage.removeItem(USERNAME_KEY)
}

function buildUrl(path, params = {}, includeToken = true) {
  const search = new URLSearchParams()
  Object.entries(params).forEach(([key, value]) => {
    if (value === undefined || value === null || value === '') return
    search.set(key, String(value))
  })
  const token = getToken()
  if (includeToken && token && !search.has('token')) {
    search.set('token', token)
  }
  const qs = search.toString()
  return qs ? `${path}?${qs}` : path
}

async function request(path, options = {}) {
  const {
    method = 'GET',
    params = {},
    body,
    formData,
    includeToken = true,
  } = options

  const fetchOptions = { method, headers: {} }
  if (formData) {
    fetchOptions.body = formData
  } else if (body !== undefined) {
    fetchOptions.headers['Content-Type'] = 'application/json'
    fetchOptions.body = JSON.stringify(body)
  }

  let resp
  try {
    resp = await fetch(buildUrl(path, params, includeToken), fetchOptions)
  } catch (e) {
    throw new ApiError('无法连接后端服务，请确认服务已启动', 0)
  }

  let data = null
  try {
    data = await resp.json()
  } catch (e) {
    data = null
  }

  if (!resp.ok) {
    if (resp.status === 401) {
      window.dispatchEvent(new CustomEvent('md-unauthorized'))
    }
    throw new ApiError(data?.status_msg || `请求失败（HTTP ${resp.status}）`, data?.status_code ?? resp.status)
  }
  if (!data) {
    throw new ApiError('服务器返回了空响应', 500)
  }
  if (Number(data.status_code) !== 0) {
    if (Number(data.status_code) === 401) {
      window.dispatchEvent(new CustomEvent('md-unauthorized'))
    }
    throw new ApiError(data.status_msg || '操作失败', Number(data.status_code))
  }
  return data
}

export const api = {
  // 用户
  login(username, password) {
    return request('/douyin/user/login/', {
      method: 'POST',
      body: { username, password },
      includeToken: false,
    })
  },
  register(username, password) {
    return request('/douyin/user/register/', {
      method: 'POST',
      body: { username, password },
      includeToken: false,
    })
  },
  logout() {
    return request('/douyin/user/logout/', { method: 'POST' })
  },
  getUserDetail(userId) {
    return request('/douyin/user/', { params: { user_id: userId } })
  },

  // 视频
  feed(latestTime = 0) {
    return request('/douyin/feed/', {
      params: { latest_time: latestTime || '' },
    })
  },
  publish(title, file) {
    const fd = new FormData()
    fd.append('token', getToken())
    fd.append('title', title)
    fd.append('data', file, file.name)
    return request('/douyin/publish/action/', {
      method: 'POST',
      formData: fd,
      includeToken: false,
    })
  },
  publishList(userId) {
    return request('/douyin/publish/list/', { params: { user_id: userId } })
  },

  // 点赞 / 喜欢
  favoriteList(userId) {
    return request('/douyin/favorite/list/', { params: { user_id: userId } })
  },
  favoriteAction(videoId, actionType) {
    return request('/douyin/favorite/action/', {
      method: 'POST',
      params: { video_id: videoId, action_type: actionType },
    })
  },

  // 评论
  commentList(videoId) {
    return request('/douyin/comment/list/', { params: { video_id: videoId } })
  },
  commentAction(videoId, actionType, extra = {}) {
    const params = { video_id: videoId, action_type: actionType }
    if (extra.commentText !== undefined) params.comment_text = extra.commentText
    if (extra.commentId !== undefined) params.comment_id = extra.commentId
    return request('/douyin/comment/action/', { method: 'POST', params })
  },

  // 关注关系
  relationAction(toUserId, actionType) {
    return request('/douyin/relation/action/', {
      method: 'POST',
      params: { to_user_id: toUserId, action_type: actionType },
    })
  },
  followList(userId) {
    return request('/douyin/relation/follow/list/', { params: { user_id: userId } })
  },
  followerList(userId) {
    return request('/douyin/relation/follower/list/', { params: { user_id: userId } })
  },
  friendList(userId) {
    return request('/douyin/relation/friend/list/', { params: { user_id: userId } })
  },

  // 私信
  messageChat(toUserId, preMsgTime = 0) {
    return request('/douyin/message/chat/', {
      params: { to_user_id: toUserId, pre_msg_time: preMsgTime || '' },
    })
  },
  messageAction(toUserId, content) {
    return request('/douyin/message/action/', {
      method: 'POST',
      params: { to_user_id: toUserId, action_type: 1, content },
    })
  },
}
