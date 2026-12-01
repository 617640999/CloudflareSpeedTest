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
export const runSpeedTest = (configId) => http.post('/run', { configId }).then(r => r.data)
export const getStatus = () => http.get('/status').then(r => r.data)

// ---- 定时任务 ----
export const reloadScheduler = () => http.post('/scheduler/reload').then(r => r.data)

// ---- 配置导入导出 ----
export const exportConfigs = () => {
  // 直接触发浏览器下载 JSON 文件
  return http.get('/export', { responseType: 'blob' }).then(r => {
    const url = window.URL.createObjectURL(new Blob([r.data]))
    const link = document.createElement('a')
    link.href = url
    link.setAttribute('download', 'cfst-configs.json')
    document.body.appendChild(link)
    link.click()
    document.body.removeChild(link)
    window.URL.revokeObjectURL(url)
  })
}
export const importConfigs = (list, replace = false) =>
  http.post(`/import${replace ? '?replace=1' : ''}`, list).then(r => r.data)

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
