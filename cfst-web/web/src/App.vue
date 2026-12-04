<template>
  <div class="app">
    <el-header class="header">
      <div class="title">
        <el-icon><Timer /></el-icon>
        <span>CF 节点测速</span>
      </div>
      <div class="header-right">
        <el-tag :type="status.running ? 'warning' : 'success'" size="small">
          {{ status.running ? '测速中...' : '空闲' }}
        </el-tag>
        <el-tag v-if="status.queueLen > 0" type="info" size="small">
          排队: {{ status.queueLen }}
        </el-tag>
        <el-button size="small" @click="exportDBData">
          <el-icon><Download /></el-icon> 导出数据库
        </el-button>
        <el-button size="small" @click="importDBData">
          <el-icon><Upload /></el-icon> 导入数据库
        </el-button>
        <el-button type="primary" size="small" @click="openCreate">
          <el-icon><Plus /></el-icon> 新建配置
        </el-button>
      </div>
    </el-header>

    <el-main>
      <div class="page-container">
        <!-- 配置列表 -->
        <el-card shadow="never" class="config-card">
          <template #header>
            <div class="card-header">
              <span>测速配置</span>
              <el-button size="small" text @click="refreshConfigs">
                <el-icon><Refresh /></el-icon> 刷新
              </el-button>
              <el-button size="small" text @click="exportCSVData('configs')">
                <el-icon><Download /></el-icon> 导出 CSV
              </el-button>
            </div>
          </template>

          <el-table :data="configs" border stripe size="small" v-loading="configLoading">
            <el-table-column prop="name" label="名称" min-width="140" />
            <el-table-column prop="description" label="描述" min-width="160" show-overflow-tooltip />
            <el-table-column label="测速模式" width="110">
              <template #default="{ row }">
                <el-tag :type="row.httping ? 'warning' : 'info'" size="small">
                  {{ row.httping ? 'HTTPing' : 'TCPing' }}
                </el-tag>
              </template>
            </el-table-column>
            <el-table-column label="定时任务" width="150">
              <template #default="{ row }">
                <span v-if="row.cronEnabled && row.cronExpr">
                  <el-tag type="success" size="small">已启用</el-tag>
                  <code class="cron-mini">{{ row.cronExpr }}</code>
                </span>
                <span v-else class="muted">未启用</span>
              </template>
            </el-table-column>
            <el-table-column prop="url" label="测速地址" min-width="180" show-overflow-tooltip />
            <el-table-column label="操作" width="330" fixed="right">
              <template #default="{ row }">
                <el-button type="primary" size="small" :loading="runningId === row.id" @click="runTest(row, 'full')">
                  一键测速
                </el-button>
                <el-button type="warning" size="small" :loading="runningId === row.id" @click="runTest(row, 'ping')">
                  单测延迟
                </el-button>
                <el-button size="small" @click="openEdit(row)">编辑</el-button>
                <el-button type="danger" size="small" @click="removeConfig(row)">删除</el-button>
              </template>
            </el-table-column>
          </el-table>
        </el-card>

        <!-- 延迟测速结果（IP 列表） -->
        <el-card shadow="never" class="ping-card">
          <template #header>
            <div class="card-header">
              <span>延迟测速结果（IP 列表）</span>
              <el-button size="small" text @click="refreshPingResults">
                <el-icon><Refresh /></el-icon> 刷新
              </el-button>
              <el-button size="small" text @click="exportCSVData('ping')">
                <el-icon><Download /></el-icon> 导出 CSV
              </el-button>
            </div>
          </template>
          <el-table :data="pingResults" border stripe size="small">
            <el-table-column prop="name" label="名称" min-width="200" show-overflow-tooltip />
            <el-table-column prop="configName" label="配置" min-width="120" show-overflow-tooltip />
            <el-table-column label="IP 数量" width="90">
              <template #default="{ row }">{{ row.items.length }}</template>
            </el-table-column>
            <el-table-column label="创建时间" width="150">
              <template #default="{ row }">{{ formatTime(row.createdAt) }}</template>
            </el-table-column>
            <el-table-column label="操作" width="310" fixed="right">
              <template #default="{ row }">
                <el-input-number
                  v-model="row.retestLimit"
                  :min="1"
                  :max="1000"
                  size="small"
                  controls-position="right"
                  style="width: 85px; margin-right: 6px"
                />
                <el-tooltip content="按丢包率最低、延迟最低排序，取前 N 项重新测延迟并测带宽" placement="top">
                  <el-button
                    type="success"
                    size="small"
                    :loading="runningId === row.configId"
                    style="margin-right: 6px"
                    @click="runRetestFromPingResult(row)"
                  >优选复测</el-button>
                </el-tooltip>
                <el-button type="primary" size="small" @click="runSpeedFromPingResult(row)">真实测速</el-button>
                <el-button type="danger" size="small" @click="removePingResult(row)">删除</el-button>
              </template>
            </el-table-column>
            <template #empty>
              <span class="muted">暂无延迟结果，点击「单测延迟」或「一键测速」后会自动保存到这里</span>
            </template>
          </el-table>
        </el-card>

        <!-- 历史测速结果（SQLite 存储，替代 CSV 文件） -->
        <el-card shadow="never" class="speed-card">
          <template #header>
            <div class="card-header">
              <span>历史测速结果</span>
              <el-button size="small" text @click="refreshSpeedResults">
                <el-icon><Refresh /></el-icon> 刷新
              </el-button>
              <el-button size="small" text @click="exportCSVData('speed')">
                <el-icon><Download /></el-icon> 导出 CSV
              </el-button>
            </div>
          </template>
          <el-table :data="speedResults" border stripe size="small" max-height="360">
            <el-table-column prop="configName" label="配置" min-width="140" show-overflow-tooltip />
            <el-table-column label="模式" width="100">
              <template #default="{ row }">
                {{ row.mode === 'ping' ? '单测延迟' : row.mode === 'speed' ? '真实测速' : row.mode === 'retest' ? '优选复测' : '一键测速' }}
              </template>
            </el-table-column>
            <el-table-column label="IP 数量" width="90">
              <template #default="{ row }">{{ (row.items || []).length }}</template>
            </el-table-column>
            <el-table-column prop="duration" label="耗时" width="110" />
            <el-table-column label="创建时间" width="150">
              <template #default="{ row }">{{ formatTime(row.createdAt) }}</template>
            </el-table-column>
            <el-table-column label="操作" width="210" fixed="right">
              <template #default="{ row }">
                <el-button
                  type="success"
                  size="small"
                  :loading="clashGeneratingId === row.id"
                  @click="generateClashFromResult(row)"
                >生成 YAML</el-button>
                <el-button type="danger" size="small" @click="removeSpeedResult(row)">删除</el-button>
              </template>
            </el-table-column>
            <template #empty>
              <span class="muted">暂无历史测速结果，完成测速后会自动保存到数据库</span>
            </template>
          </el-table>
        </el-card>

        <!-- 测速结果 -->
        <el-card shadow="never" class="result-card">
          <template #header>
            <div class="card-header">
              <span>测速结果</span>
              <span v-if="currentConfig" class="muted">当前配置：{{ currentConfig.name }}</span>
            </div>
          </template>
          <ResultPanel :progress="progress" :result="result" :loading="runningId !== ''" />
        </el-card>

        <!-- 运行日志（cfst 命令行实时输出） -->
        <el-card shadow="never" class="log-card">
          <template #header>
            <div class="card-header">
              <span>运行日志</span>
              <el-button size="small" text @click="clearLogs">
                <el-icon><Delete /></el-icon> 清空
              </el-button>
            </div>
          </template>
          <div ref="logBox" class="log-box">
            <div v-if="logs.length === 0" class="log-empty">
              暂无日志，点击「测速」后将在此实时显示 cfst 的命令行输出
            </div>
            <div v-for="line in logs" :key="line.id" class="log-line">{{ line.text }}</div>
          </div>
        </el-card>
      </div>
    </el-main>

    <!-- 配置编辑弹窗 -->
    <ConfigDialog
      v-model="dialogVisible"
      :config="editingConfig"
      @saved="onSaved"
    />
  </div>
</template>

<script setup>
import { ref, onMounted, onBeforeUnmount, nextTick } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import {
  listConfigs,
  deleteConfig,
  runSpeedTest,
  runRetest,
  generateClashFromSpeedResult,
  getStatus,
  exportCSV,
  exportDB,
  importDB,
  listPingResults,
  deletePingResult,
  listSpeedResults,
  deleteSpeedResult,
  connectWS,
} from './api'
import ConfigDialog from './components/ConfigDialog.vue'
import ResultPanel from './components/ResultPanel.vue'

const configs = ref([])
const configLoading = ref(false)
const runningId = ref('')
const currentConfig = ref(null)
const status = ref({ running: false, queueLen: 0 })
const progress = ref(null)
const result = ref(null)
const dialogVisible = ref(false)
const editingConfig = ref(null)
const logs = ref([])
const logBox = ref(null)
let logSeq = 0
const pingResults = ref([])
const speedResults = ref([])
const clashGeneratingId = ref('')

let ws = null
let importInput = null

async function refreshConfigs() {
  configLoading.value = true
  try {
    configs.value = await listConfigs()
  } finally {
    configLoading.value = false
  }
}

async function refreshStatus() {
  status.value = await getStatus()
}

function openCreate() {
  editingConfig.value = null
  dialogVisible.value = true
}

function openEdit(row) {
  editingConfig.value = row
  dialogVisible.value = true
}

async function removeConfig(row) {
  try {
    await ElMessageBox.confirm(`确定删除配置「${row.name}」吗？`, '提示', { type: 'warning' })
  } catch (e) {
    return
  }
  await deleteConfig(row.id)
  ElMessage.success('已删除')
  refreshConfigs()
}

async function runTest(row, mode = 'full') {
  runningId.value = row.id
  currentConfig.value = row
  result.value = null
  progress.value = null
  logs.value = []
  try {
    await runSpeedTest(row.id, mode)
    ElMessage.success(mode === 'ping' ? '延迟测速任务已提交' : '测速任务已提交')
  } catch (e) {
    runningId.value = ''
    ElMessage.error('提交失败')
  }
}

async function refreshPingResults() {
  try {
    pingResults.value = (await listPingResults()).map((item) => ({
      ...item,
      retestLimit: item.retestLimit || 100,
    }))
  } catch (e) {
    pingResults.value = []
  }
}

async function removePingResult(row) {
  try {
    await ElMessageBox.confirm(`确定删除延迟结果「${row.name}」吗？`, '提示', { type: 'warning' })
  } catch (e) {
    return
  }
  await deletePingResult(row.id)
  ElMessage.success('已删除')
  refreshPingResults()
}

async function refreshSpeedResults() {
  try {
    speedResults.value = await listSpeedResults()
  } catch (e) {
    speedResults.value = []
  }
}

async function generateClashFromResult(row) {
  clashGeneratingId.value = row.id
  try {
    const data = await generateClashFromSpeedResult(row.id)
    if (data.warning) {
      ElMessage.warning(data.warning)
    } else {
      ElMessage.success(`已生成 ${data.clashCount} 个节点`)
    }
    window.open(`/api/clash/download/${encodeURIComponent(data.clashFile)}`, '_blank')
  } catch (e) {
    ElMessage.error(e?.response?.data?.error || '生成 YAML 失败')
  } finally {
    clashGeneratingId.value = ''
  }
}

async function removeSpeedResult(row) {
  try {
    await ElMessageBox.confirm(`确定删除该测速结果（${row.configName} · ${formatTime(row.createdAt)}）吗？`, '提示', { type: 'warning' })
  } catch (e) {
    return
  }
  await deleteSpeedResult(row.id)
  ElMessage.success('已删除')
  refreshSpeedResults()
}

// 用某条延迟结果（IP 列表）针对性地做真实测速
function runSpeedFromPingResult(row) {
  const cfg = configs.value.find((c) => c.id === row.configId)
  if (!cfg) {
    ElMessage.error('该延迟结果关联的配置已被删除，无法执行真实测速')
    return
  }
  runningId.value = cfg.id
  currentConfig.value = cfg
  result.value = null
  progress.value = null
  logs.value = []
  runSpeedTest(cfg.id, 'speed', row.id)
    .then(() => ElMessage.success('真实测速任务已提交'))
    .catch(() => {
      runningId.value = ''
      ElMessage.error('提交失败')
    })
}

// 从某条延迟结果中按「丢包率最低 → 延迟最低」取前 N 项，重新测延迟和带宽
function runRetestFromPingResult(row) {
  const cfg = configs.value.find((c) => c.id === row.configId)
  if (!cfg) {
    ElMessage.error('该延迟结果关联的配置已被删除，无法执行优选复测')
    return
  }
  const limit = Number(row.retestLimit) || 100
  runningId.value = cfg.id
  currentConfig.value = cfg
  result.value = null
  progress.value = null
  logs.value = []
  runRetest(cfg.id, row.id, limit)
    .then(() => ElMessage.success(`优选复测任务已提交（前 ${Math.min(limit, row.items.length)} 项）`))
    .catch(() => {
      runningId.value = ''
      ElMessage.error('提交失败')
    })
}

function formatTime(t) {
  if (!t) return ''
  const d = new Date(t)
  const p = (n) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}`
}

async function onSaved() {
  dialogVisible.value = false
  await refreshConfigs()
}

async function exportDBData() {
  await exportDB()
  ElMessage.success('数据库已导出（配置 + 延迟结果 + 测速结果）')
}

async function exportCSVData(type) {
  try {
    await exportCSV(type)
    ElMessage.success('CSV 已下载')
  } catch (e) {
    ElMessage.error('CSV 导出失败')
  }
}

async function importDBData() {
  if (!importInput) {
    importInput = document.createElement('input')
    importInput.type = 'file'
    importInput.accept = '.db,.sqlite,.sqlite3'
    importInput.onchange = async (e) => {
      const file = e.target.files[0]
      if (!file) return
      let replace = true
      try {
        await ElMessageBox.confirm(
          '「确定」覆盖导入（清空后恢复备份，推荐用于迁移）；「取消」合并导入（保留现有数据，按 ID 覆盖）。',
          '导入方式',
          { type: 'warning', confirmButtonText: '覆盖导入', cancelButtonText: '合并导入' }
        )
      } catch (act) {
        replace = false
      }
      try {
        await importDB(file, replace)
        ElMessage.success('数据库已导入')
        refreshConfigs()
        refreshPingResults()
        refreshSpeedResults()
      } catch (err) {
        ElMessage.error('导入失败：' + (err.response?.data?.error || err.message || '文件格式错误'))
      }
      importInput.value = ''
    }
  }
  importInput.click()
}

function handleWSMessage(msg) {
  switch (msg.type) {
    case 'status':
      status.value = { running: msg.running, queueLen: msg.queueLen }
      if (msg.running && msg.configId && !runningId.value) {
        runningId.value = msg.configId
        currentConfig.value = configs.value.find((c) => c.id === msg.configId) || { id: msg.configId, name: '当前任务' }
      }
      break
    case 'progress':
      if (msg.replay || msg.configId === runningId.value) {
        progress.value = msg.progress
      }
      break
    case 'result':
      if (msg.replay || msg.configId === runningId.value) {
        result.value = msg.result
        if (!msg.replay) {
          runningId.value = ''
          ElMessage.success('测速完成')
          refreshStatus()
        }
        if (['ping', 'full', 'retest'].includes(msg.result.mode)) {
          refreshPingResults()
        }
        if (['full', 'speed', 'retest'].includes(msg.result.mode)) {
          refreshSpeedResults()
        }
      }
      break
    case 'log':
      appendLog(msg.line)
      break
    case 'job_done':
      refreshStatus()
      break
  }
}

// 是否为进度条行（以「计数 / 总数」开头的行，如 "  12 / 456 [---] ..."）
function isProgressBarLine(line) {
  return /^\s*\d+\s*\/\s*\d+\s*\[/.test(line)
}

function appendLog(line) {
  if (typeof line !== 'string' || line === '') return
  const last = logs.value[logs.value.length - 1]
  if (isProgressBarLine(line) && last && isProgressBarLine(last.text)) {
    // 进度条覆盖刷新，替换最后一行而非新增，避免刷屏
    last.text = line
  } else {
    logs.value.push({ id: ++logSeq, text: line })
  }
  if (logs.value.length > 2000) {
    logs.value.splice(0, logs.value.length - 2000)
  }
  scrollLogs()
}

function scrollLogs() {
  nextTick(() => {
    if (logBox.value) {
      logBox.value.scrollTop = logBox.value.scrollHeight
    }
  })
}

function clearLogs() {
  logs.value = []
}

onMounted(() => {
  refreshConfigs()
  refreshPingResults()
  refreshSpeedResults()
  refreshStatus()
  ws = connectWS(handleWSMessage)
})

onBeforeUnmount(() => {
  if (ws) ws.close()
})
</script>
