<template>
  <el-dialog
    :model-value="modelValue"
    :title="config && config.id ? '编辑配置' : '新建配置'"
    width="720px"
    @update:model-value="$emit('update:modelValue', $event)"
    @open="initForm"
  >
    <el-form :model="form" label-width="150px" size="small">
      <el-divider content-position="left">基本信息</el-divider>
      <el-form-item label="配置名称">
        <el-input v-model="form.name" placeholder="请输入配置名称" />
      </el-form-item>
      <el-form-item label="配置描述">
        <el-input v-model="form.description" placeholder="可选" />
      </el-form-item>

      <el-divider content-position="left">测速地址与模式</el-divider>
      <el-form-item label="测速地址 (-url)">
        <el-input v-model="form.url" placeholder="如 https://你的域名/test/data.bin?size=10" />
      </el-form-item>
      <el-form-item label="测速模式">
        <el-radio-group v-model="form.httping">
          <el-radio :value="false">TCPing</el-radio>
          <el-radio :value="true">HTTPing</el-radio>
        </el-radio-group>
      </el-form-item>
      <el-form-item v-if="form.httping" label="有效状态码 (-httping-code)">
        <el-input-number v-model="form.httpingStatusCode" :min="0" :max="599" />
        <span class="muted" style="margin-left:8px">0 表示默认 200/301/302</span>
      </el-form-item>
      <el-form-item v-if="form.httping" label="匹配地区 (-cfcolo)">
        <el-input v-model="form.httpingCFColo" placeholder="如 HKG,KHH,NRT，留空表示全部" />
      </el-form-item>
      <el-form-item label="测速端口 (-tp)">
        <el-input-number v-model="form.tcpPort" :min="1" :max="65535" />
      </el-form-item>

      <el-divider content-position="left">延迟测速参数</el-divider>
      <el-form-item label="并发线程 (-n)">
        <el-input-number v-model="form.routines" :min="1" :max="1000" />
      </el-form-item>
      <el-form-item label="测速次数 (-t)">
        <el-input-number v-model="form.pingTimes" :min="1" :max="20" />
      </el-form-item>

      <el-divider content-position="left">下载测速参数</el-divider>
      <el-form-item label="测速数量 (-dn)">
        <el-input-number v-model="form.testCount" :min="1" :max="100" />
      </el-form-item>
      <el-form-item label="测速时间/秒 (-dt)">
        <el-input-number v-model="form.downloadTime" :min="1" :max="60" />
      </el-form-item>
      <el-form-item label="速度下限 MB/s (-sl)">
        <el-input-number v-model="form.minSpeed" :min="0" :max="1000" :precision="1" />
      </el-form-item>

      <el-divider content-position="left">过滤条件</el-divider>
      <el-form-item label="延迟上限 ms (-tl)">
        <el-input-number v-model="form.maxDelay" :min="0" :max="99999" />
      </el-form-item>
      <el-form-item label="延迟下限 ms (-tll)">
        <el-input-number v-model="form.minDelay" :min="0" :max="99999" />
      </el-form-item>
      <el-form-item label="丢包率上限 (-tlr)">
        <el-input-number v-model="form.maxLossRate" :min="0" :max="1" :precision="2" :step="0.05" />
      </el-form-item>

      <el-divider content-position="left">IP 段与输出</el-divider>
      <el-form-item label="IP 段文件 (-f)">
        <el-input v-model="form.ipFile" placeholder="默认 ip.txt" />
      </el-form-item>
      <el-form-item label="指定 IP 段 (-ip)">
        <el-input v-model="form.ipText" placeholder="如 1.1.1.1,2.2.2.2/24，逗号分隔；留空使用文件" />
      </el-form-item>
      <el-form-item label="结果文件 (-o)">
        <el-input v-model="form.output" placeholder="默认 result.csv" />
      </el-form-item>
      <el-form-item label="显示结果数 (-p)">
        <el-input-number v-model="form.printNum" :min="0" :max="1000" />
      </el-form-item>

      <el-divider content-position="left">开关</el-divider>
      <el-form-item label="禁用下载测速 (-dd)">
        <el-switch v-model="form.disable" />
      </el-form-item>
      <el-form-item label="测速全部 IP (-allip)">
        <el-switch v-model="form.testAll" />
      </el-form-item>
      <el-form-item label="调试模式 (-debug)">
        <el-switch v-model="form.debug" />
      </el-form-item>

      <el-divider content-position="left">定时任务</el-divider>
      <el-form-item label="启用定时任务">
        <el-switch v-model="form.cronEnabled" />
      </el-form-item>
      <el-form-item v-if="form.cronEnabled" label="Cron 表达式">
        <CronEditor v-model="form.cronExpr" />
      </el-form-item>
    </el-form>

    <template #footer>
      <el-button @click="$emit('update:modelValue', false)">取消</el-button>
      <el-button type="primary" :loading="saving" @click="save">保存</el-button>
    </template>
  </el-dialog>
</template>

<script setup>
import { ref } from 'vue'
import { ElMessage } from 'element-plus'
import { createConfig, updateConfig } from '../api'
import CronEditor from './CronEditor.vue'

const props = defineProps({
  modelValue: Boolean,
  config: Object,
})
const emit = defineEmits(['update:modelValue', 'saved'])

const form = ref({})
const saving = ref(false)

function defaultForm() {
  return {
    name: '默认配置',
    description: '',
    url: 'https://cf.xiu2.xyz/url',
    httping: false,
    httpingStatusCode: 0,
    httpingCFColo: '',
    tcpPort: 443,
    routines: 200,
    pingTimes: 4,
    testCount: 10,
    downloadTime: 10,
    minSpeed: 0,
    maxDelay: 9999,
    minDelay: 0,
    maxLossRate: 1.0,
    ipFile: 'ip.txt',
    ipText: '',
    output: 'result.csv',
    printNum: 10,
    disable: false,
    testAll: false,
    debug: false,
    cronEnabled: false,
    cronExpr: '',
  }
}

function initForm() {
  if (props.config && props.config.id) {
    form.value = { ...defaultForm(), ...props.config }
  } else {
    form.value = defaultForm()
  }
}

async function save() {
  saving.value = true
  try {
    if (form.value.id) {
      await updateConfig(form.value.id, form.value)
      ElMessage.success('已更新')
    } else {
      await createConfig(form.value)
      ElMessage.success('已创建')
    }
    emit('saved')
  } catch (e) {
    ElMessage.error('保存失败：' + (e.response?.data?.error || e.message))
  } finally {
    saving.value = false
  }
}
</script>
