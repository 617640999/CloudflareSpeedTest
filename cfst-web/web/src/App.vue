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
        <el-button size="small" @click="exportCfg">
          <el-icon><Download /></el-icon> 导出配置
        </el-button>
        <el-button size="small" @click="importCfg">
          <el-icon><Upload /></el-icon> 导入配置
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
            <el-table-column label="操作" width="220" fixed="right">
              <template #default="{ row }">
                <el-button type="primary" size="small" :loading="runningId === row.id" @click="runTest(row)">
                  测速
                </el-button>
                <el-button size="small" @click="openEdit(row)">编辑</el-button>
                <el-button type="danger" size="small" @click="removeConfig(row)">删除</el-button>
              </template>
            </el-table-column>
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
import { ref, onMounted, onBeforeUnmount } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import {
  listConfigs,
  deleteConfig,
  runSpeedTest,
  getStatus,
  exportConfigs,
  importConfigs,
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

async function runTest(row) {
  runningId.value = row.id
  currentConfig.value = row
  result.value = null
  progress.value = null
  try {
    await runSpeedTest(row.id)
    ElMessage.success('测速任务已提交')
  } catch (e) {
    runningId.value = ''
    ElMessage.error('提交失败')
  }
}

async function onSaved() {
  dialogVisible.value = false
  await refreshConfigs()
}

async function exportCfg() {
  await exportConfigs()
  ElMessage.success('配置已导出')
}

async function importCfg() {
  if (!importInput) {
    importInput = document.createElement('input')
    importInput.type = 'file'
    importInput.accept = '.json'
    importInput.onchange = async (e) => {
      const file = e.target.files[0]
      if (!file) return
      const text = await file.text()
      try {
        const list = JSON.parse(text)
        const arr = Array.isArray(list) ? list : [list]
        await importConfigs(arr)
        ElMessage.success(`已导入 ${arr.length} 条配置`)
        refreshConfigs()
      } catch (err) {
        ElMessage.error('导入失败：文件格式错误')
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
      break
    case 'progress':
      if (msg.configId === runningId.value) {
        progress.value = msg.progress
      }
      break
    case 'result':
      if (msg.configId === runningId.value) {
        result.value = msg.result
        runningId.value = ''
        ElMessage.success('测速完成')
        refreshStatus()
      }
      break
    case 'job_done':
      refreshStatus()
      break
  }
}

onMounted(() => {
  refreshConfigs()
  refreshStatus()
  ws = connectWS(handleWSMessage)
})

onBeforeUnmount(() => {
  if (ws) ws.close()
})
</script>
