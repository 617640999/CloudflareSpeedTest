// 后端 API 封装
import axios from 'axios'

const http = axios.create({
  baseURL: '/api',
  timeout: 30000,
})

// ---- 配置管理 ----
export const listConfigs = () => http.get('/configs').then(r => r.data.data || [])
export const getConfig = (id) => http.get(`/configs/${id}`).then(r => r.data.data)
export const createConfig = (cfg) => http.post('/configs', cfg).then(r => r.data.data)
export const updateConfig = (id, cfg) => http.put(`/configs/${id}`, cfg).then(r => r.data.data)
export const deleteConfig = (id) => http.delete(`/configs/${id}`).then(r => r.data)

// ---- 测速执行 ----
export const runSpeedTest = (configId, mode = 'full', pingResultId = '') =>
  http.post('/run', { configId, mode, pingResultId }).then(r => r.data)
export const runRetest = (configId, pingResultId, limit = 100) =>
  http.post('/run', { configId, mode: 'retest', pingResultId, limit }).then(r => r.data)
export const generateClashFromSpeedResult = (id) =>
  http.post(`/speed-results/${id}/clash`).then(r => r.data)
export const getStatus = () => http.get('/status').then(r => r.data)

// ---- 延迟测速结果（IP 列表）----
export const listPingResults = () => http.get('/ping-results').then(r => r.data.data || [])
export const deletePingResult = (id) => http.delete(`/ping-results/${id}`).then(r => r.data)

// ---- 定时任务 ----
export const reloadScheduler = () => http.post('/scheduler/reload').then(r => r.data)

// ---- CSV 导出 ----
function downloadBlob(blob, filename) {
  const url = window.URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.setAttribute('download', filename)
  document.body.appendChild(link)
  link.click()
  document.body.removeChild(link)
  window.URL.revokeObjectURL(url)
}

export const exportCSV = (type) => {
  const names = { configs: 'cfst-configs.csv', ping: 'cfst-ping-results.csv', speed: 'cfst-speed-results.csv' }
  return http.get(`/export/csv/${type}`, { responseType: 'blob' }).then((r) => {
    downloadBlob(new Blob([r.data], { type: 'text/csv;charset=utf-8' }), names[type] || `cfst-${type}.csv`)
  })
}

// ---- 数据库一键导出/导入（迁移） ----
export const exportDB = () => {
  // 下载整个 SQLite 数据库文件（配置 + 延迟结果 + 测速结果都在里面）
  return http.get('/export', { responseType: 'blob' }).then(r => {
    const url = window.URL.createObjectURL(new Blob([r.data]))
    const link = document.createElement('a')
    link.href = url
    link.setAttribute('download', 'cfst-backup.db')
    document.body.appendChild(link)
    link.click()
    document.body.removeChild(link)
    window.URL.revokeObjectURL(url)
  })
}

// replace=true 时先清空数据库同名表再导入（覆盖迁移），默认合并导入
export const importDB = (file, replace = false) => {
  const form = new FormData()
  form.append('file', file)
  return http.post(`/import${replace ? '?replace=1' : ''}`, form, {
    headers: { 'Content-Type': 'multipart/form-data' },
    timeout: 120000,
  }).then(r => r.data)
}

// ---- 测速结果（替代 CSV 文件） ----
export const listSpeedResults = () => http.get('/speed-results').then(r => r.data.data || [])
export const deleteSpeedResult = (id) => http.delete(`/speed-results/${id}`).then(r => r.data)

// ---- WebSocket ----
export function connectWS(onMessage) {
  const proto = window.location.protocol === 'https:' ? 'wss' : 'ws'
  const ws = new WebSocket(`${proto}://${window.location.host}/ws`)
  ws.onmessage = (evt) => {
    try {
      onMessage(JSON.parse(evt.data))
    } catch (e) {
      // 忽略非 JSON 消息
    }
  }
  return ws
}
