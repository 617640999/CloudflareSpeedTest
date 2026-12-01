<template>
  <div class="cron-editor">
    <el-input
      :model-value="modelValue"
      placeholder="秒 分 时 日 月 周，如 0 */30 * * * *"
      @update:model-value="$emit('update:modelValue', $event)"
    />
    <div class="cron-presets">
      <span class="muted">快捷：</span>
      <el-button
        v-for="p in presets"
        :key="p.value"
        size="small"
        text
        type="primary"
        @click="$emit('update:modelValue', p.value)"
      >
        {{ p.label }}
      </el-button>
    </div>
    <div class="muted cron-hint">
      6 段式（含秒）：秒 分 时 日 月 周。例如「0 */30 * * * *」表示每 30 分钟执行一次。
    </div>
  </div>
</template>

<script setup>
defineProps({
  modelValue: String,
})
defineEmits(['update:modelValue'])

const presets = [
  { label: '每30分钟', value: '0 */30 * * * *' },
  { label: '每小时', value: '0 0 * * * *' },
  { label: '每天9点', value: '0 0 9 * * *' },
  { label: '每天3点', value: '0 0 3 * * *' },
  { label: '每周一9点', value: '0 0 9 * * 1' },
  { label: '每月1号9点', value: '0 0 9 1 * *' },
]
</script>

<style scoped>
.cron-editor {
  width: 100%;
}
.cron-presets {
  margin-top: 8px;
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 4px;
}
.cron-hint {
  margin-top: 6px;
}
</style>
