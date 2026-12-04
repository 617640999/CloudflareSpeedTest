<template>
  <div>
    <!-- 进度条 -->
    <div v-if="loading || progress" class="progress-stage">
      <el-icon v-if="loading" class="is-loading"><Loading /></el-icon>
      <el-progress
        v-if="progress"
        :percentage="Math.round(progress.percent)"
        :status="progress.stage === 'error' ? 'exception' : undefined"
        style="flex: 1"
      />
      <span v-if="progress" class="muted">
        {{ progress.message }}
        <template v-if="progress.total > 0">
          · 第 {{ Number(progress.current || 0).toLocaleString() }} / {{ Number(progress.total).toLocaleString() }} 个
        </template>
      </span>
    </div>

    <!-- 错误提示 -->
    <el-alert
      v-if="result && result.error"
      :title="result.error"
      type="error"
      :closable="false"
      show-icon
      style="margin-bottom: 12px"
    />

    <!-- 非致命警告，例如结果不足 N 个 -->
    <el-alert
      v-if="result && result.warning"
      :title="result.warning"
      type="warning"
      :closable="false"
      show-icon
      style="margin-bottom: 12px"
    />

    <!-- 自动生成的 Clash 配置下载 -->
    <div v-if="result && result.clashFile" class="result-meta" style="margin-bottom: 12px">
      已生成 Clash 配置：
      <el-link type="primary" :href="`/api/clash/download/${result.clashFile}`" target="_blank">
        {{ result.clashFile }}
      </el-link>
      <span class="muted">（{{ result.clashCount }} 个节点）</span>
    </div>

    <!-- 结果表格 -->
    <template v-if="result && result.items && result.items.length">
      <div class="result-meta muted" style="margin-bottom: 12px">
        {{ isPing ? '延迟测速完成' : '测速完成' }}，耗时 {{ result.duration }}，共 {{ result.items.length }} 条结果
        <span v-if="result.output"> · 输出文件：{{ result.output }}</span>
      </div>
      <el-table :data="result.items" border stripe size="small" max-height="400">
        <el-table-column type="index" label="#" width="50" />
        <el-table-column prop="ip" label="IP 地址" min-width="140" />
        <el-table-column prop="delayMs" label="延迟 (ms)" width="100" sortable />
        <el-table-column label="丢包率" width="90">
          <template #default="{ row }">
            {{ (row.lossRate * 100).toFixed(2) }}%
          </template>
        </el-table-column>
        <el-table-column v-if="!isPing" label="下载速度 (MB/s)" width="150" sortable prop="downloadSpeed">
          <template #default="{ row }">
            <span :style="{ color: speedColor(row.downloadSpeed) }">
              {{ row.downloadSpeed.toFixed(2) }}
            </span>
          </template>
        </el-table-column>
        <el-table-column prop="colo" label="地区" width="90" />
        <el-table-column prop="sended" label="发送" width="80" />
        <el-table-column prop="received" label="接收" width="80" />
      </el-table>
    </template>

    <!-- 空状态 -->
    <div v-else-if="!loading" class="result-empty">
      {{ result && result.error ? '测速失败，详见上方错误信息' : '暂无测速结果，请点击「一键测速」「单测延迟」「真实测速」或「优选复测」开始' }}
    </div>
  </div>
</template>

<script setup>
import { computed } from 'vue'

const props = defineProps({
  progress: Object,
  result: Object,
  loading: Boolean,
})

// 是否为「单测延迟」结果（无下载速度）
const isPing = computed(() => props.result && props.result.mode === 'ping')

// 下载速度越高越红（符合国内习惯：数值大=好）
function speedColor(speed) {
  if (speed >= 20) return '#f56c6c'
  if (speed >= 10) return '#e6a23c'
  return '#67c23a'
}
</script>

<style scoped>
.result-meta {
  font-size: 13px;
}
</style>
