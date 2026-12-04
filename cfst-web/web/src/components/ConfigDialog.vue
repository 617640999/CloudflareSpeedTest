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
      <el-form-item>
        <template #label>
          <span>配置名称</span>
          <el-tooltip :content="tips.name" placement="top" :show-after="150">
            <el-icon class="tip-icon"><QuestionFilled /></el-icon>
          </el-tooltip>
        </template>
        <el-input v-model="form.name" placeholder="请输入配置名称" />
      </el-form-item>
      <el-form-item>
        <template #label>
          <span>配置描述</span>
          <el-tooltip :content="tips.description" placement="top" :show-after="150">
            <el-icon class="tip-icon"><QuestionFilled /></el-icon>
          </el-tooltip>
        </template>
        <el-input v-model="form.description" placeholder="可选" />
      </el-form-item>

      <el-divider content-position="left">测速地址与模式</el-divider>
      <el-form-item>
        <template #label>
          <span>测速地址 (-url)</span>
          <el-tooltip :content="tips.url" placement="top" :show-after="150">
            <el-icon class="tip-icon"><QuestionFilled /></el-icon>
          </el-tooltip>
        </template>
        <el-input v-model="form.url" placeholder="如 https://你的域名/test/data.bin?size=10" />
      </el-form-item>
      <el-form-item>
        <template #label>
          <span>测速模式</span>
          <el-tooltip :content="tips.httping" placement="top" :show-after="150">
            <el-icon class="tip-icon"><QuestionFilled /></el-icon>
          </el-tooltip>
        </template>
        <el-radio-group v-model="form.httping">
          <el-radio :value="false">TCPing</el-radio>
          <el-radio :value="true">HTTPing</el-radio>
        </el-radio-group>
      </el-form-item>
      <el-form-item v-if="form.httping">
        <template #label>
          <span>有效状态码 (-httping-code)</span>
          <el-tooltip :content="tips.httpingStatusCode" placement="top" :show-after="150">
            <el-icon class="tip-icon"><QuestionFilled /></el-icon>
          </el-tooltip>
        </template>
        <el-input-number v-model="form.httpingStatusCode" :min="0" :max="599" />
        <span class="muted" style="margin-left:8px">0 表示默认 200/301/302</span>
      </el-form-item>
      <el-form-item v-if="form.httping">
        <template #label>
          <span>匹配地区 (-cfcolo)</span>
          <el-tooltip :content="tips.httpingCFColo" placement="top" :show-after="150">
            <el-icon class="tip-icon"><QuestionFilled /></el-icon>
          </el-tooltip>
        </template>
        <el-input v-model="form.httpingCFColo" placeholder="如 HKG,SIN,TPE,KHH,NRT,KIX,ICN，留空表示全部" />
      </el-form-item>
      <el-form-item>
        <template #label>
          <span>测速端口 (-tp)</span>
          <el-tooltip :content="tips.tcpPort" placement="top" :show-after="150">
            <el-icon class="tip-icon"><QuestionFilled /></el-icon>
          </el-tooltip>
        </template>
        <el-input-number v-model="form.tcpPort" :min="1" :max="65535" />
      </el-form-item>

      <el-divider content-position="left">延迟测速参数</el-divider>
      <el-form-item>
        <template #label>
          <span>并发线程 (-n)</span>
          <el-tooltip :content="tips.routines" placement="top" :show-after="150">
            <el-icon class="tip-icon"><QuestionFilled /></el-icon>
          </el-tooltip>
        </template>
        <el-input-number v-model="form.routines" :min="1" :max="1000" />
      </el-form-item>
      <el-form-item>
        <template #label>
          <span>每段随机 IP 数 (-random-ip-num)</span>
          <el-tooltip :content="tips.randomIpNum" placement="top" :show-after="150">
            <el-icon class="tip-icon"><QuestionFilled /></el-icon>
          </el-tooltip>
        </template>
        <el-input-number v-model="form.randomIpNum" :min="1" :max="100" />
      </el-form-item>
      <el-form-item>
        <template #label>
          <span>测速次数 (-t)</span>
          <el-tooltip :content="tips.pingTimes" placement="top" :show-after="150">
            <el-icon class="tip-icon"><QuestionFilled /></el-icon>
          </el-tooltip>
        </template>
        <el-input-number v-model="form.pingTimes" :min="1" :max="100" />
      </el-form-item>

      <el-divider content-position="left">下载测速参数</el-divider>
      <el-form-item>
        <template #label>
          <span>测速数量 (-dn)</span>
          <el-tooltip :content="tips.testCount" placement="top" :show-after="150">
            <el-icon class="tip-icon"><QuestionFilled /></el-icon>
          </el-tooltip>
        </template>
        <el-input-number v-model="form.testCount" :min="1" :max="100" />
      </el-form-item>
      <el-form-item>
        <template #label>
          <span>测速时间/秒 (-dt)</span>
          <el-tooltip :content="tips.downloadTime" placement="top" :show-after="150">
            <el-icon class="tip-icon"><QuestionFilled /></el-icon>
          </el-tooltip>
        </template>
        <el-input-number v-model="form.downloadTime" :min="1" :max="60" />
      </el-form-item>
      <el-form-item>
        <template #label>
          <span>速度下限 MB/s (-sl)</span>
          <el-tooltip :content="tips.minSpeed" placement="top" :show-after="150">
            <el-icon class="tip-icon"><QuestionFilled /></el-icon>
          </el-tooltip>
        </template>
        <el-input-number v-model="form.minSpeed" :min="0" :max="1000" :precision="1" />
      </el-form-item>

      <el-divider content-position="left">过滤条件</el-divider>
      <el-form-item>
        <template #label>
          <span>延迟上限 ms (-tl)</span>
          <el-tooltip :content="tips.maxDelay" placement="top" :show-after="150">
            <el-icon class="tip-icon"><QuestionFilled /></el-icon>
          </el-tooltip>
        </template>
        <el-input-number v-model="form.maxDelay" :min="0" :max="99999" />
      </el-form-item>
      <el-form-item>
        <template #label>
          <span>延迟下限 ms (-tll)</span>
          <el-tooltip :content="tips.minDelay" placement="top" :show-after="150">
            <el-icon class="tip-icon"><QuestionFilled /></el-icon>
          </el-tooltip>
        </template>
        <el-input-number v-model="form.minDelay" :min="0" :max="99999" />
      </el-form-item>
      <el-form-item>
        <template #label>
          <span>丢包率上限 (-tlr)</span>
          <el-tooltip :content="tips.maxLossRate" placement="top" :show-after="150">
            <el-icon class="tip-icon"><QuestionFilled /></el-icon>
          </el-tooltip>
        </template>
        <el-input-number v-model="form.maxLossRate" :min="0" :max="1" :precision="2" :step="0.05" />
      </el-form-item>

      <el-divider content-position="left">IP 段与输出</el-divider>
      <el-form-item>
        <template #label>
          <span>IP 段文件 (-f)</span>
          <el-tooltip :content="tips.ipFile" placement="top" :show-after="150">
            <el-icon class="tip-icon"><QuestionFilled /></el-icon>
          </el-tooltip>
        </template>
        <el-input v-model="form.ipFile" placeholder="默认 ip.txt" />
      </el-form-item>
      <el-form-item>
        <template #label>
          <span>指定 IP 段 (-ip)</span>
          <el-tooltip :content="tips.ipText" placement="top" :show-after="150">
            <el-icon class="tip-icon"><QuestionFilled /></el-icon>
          </el-tooltip>
        </template>
        <el-input v-model="form.ipText" placeholder="如 1.1.1.1,2.2.2.2/24，逗号分隔；留空使用文件" />
      </el-form-item>
      <el-form-item>
        <template #label>
          <span>结果文件 (-o)</span>
          <el-tooltip :content="tips.output" placement="top" :show-after="150">
            <el-icon class="tip-icon"><QuestionFilled /></el-icon>
          </el-tooltip>
        </template>
        <el-input v-model="form.output" placeholder="留空默认为当前时间，如 20261201160903.csv" />
      </el-form-item>
      <el-form-item>
        <template #label>
          <span>显示结果数 (-p)</span>
          <el-tooltip :content="tips.printNum" placement="top" :show-after="150">
            <el-icon class="tip-icon"><QuestionFilled /></el-icon>
          </el-tooltip>
        </template>
        <el-input-number v-model="form.printNum" :min="0" :max="1000" />
      </el-form-item>

      <el-divider content-position="left">Clash 配置生成</el-divider>
      <el-form-item>
        <template #label>
          <span>生成节点数量 (前 N 名)</span>
          <el-tooltip :content="tips.clashTopN" placement="top" :show-after="150">
            <el-icon class="tip-icon"><QuestionFilled /></el-icon>
          </el-tooltip>
        </template>
        <el-input-number v-model="form.clashTopN" :min="1" :max="100" />
      </el-form-item>

      <el-divider content-position="left">开关</el-divider>
      <el-form-item>
        <template #label>
          <span>禁用下载测速 (-dd)</span>
          <el-tooltip :content="tips.disable" placement="top" :show-after="150">
            <el-icon class="tip-icon"><QuestionFilled /></el-icon>
          </el-tooltip>
        </template>
        <el-switch v-model="form.disable" />
      </el-form-item>
      <el-form-item>
        <template #label>
          <span>测速全部 IP (-allip)</span>
          <el-tooltip :content="tips.testAll" placement="top" :show-after="150">
            <el-icon class="tip-icon"><QuestionFilled /></el-icon>
          </el-tooltip>
        </template>
        <el-switch v-model="form.testAll" />
      </el-form-item>
      <el-form-item>
        <template #label>
          <span>调试模式 (-debug)</span>
          <el-tooltip :content="tips.debug" placement="top" :show-after="150">
            <el-icon class="tip-icon"><QuestionFilled /></el-icon>
          </el-tooltip>
        </template>
        <el-switch v-model="form.debug" />
      </el-form-item>

      <el-divider content-position="left">定时任务</el-divider>
      <el-form-item>
        <template #label>
          <span>启用定时任务</span>
          <el-tooltip :content="tips.cronEnabled" placement="top" :show-after="150">
            <el-icon class="tip-icon"><QuestionFilled /></el-icon>
          </el-tooltip>
        </template>
        <el-switch v-model="form.cronEnabled" />
      </el-form-item>
      <el-form-item v-if="form.cronEnabled">
        <template #label>
          <span>Cron 表达式</span>
          <el-tooltip :content="tips.cronExpr" placement="top" :show-after="150">
            <el-icon class="tip-icon"><QuestionFilled /></el-icon>
          </el-tooltip>
        </template>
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

// 各配置项的悬浮说明
const tips = {
  name: '给这个测速配置起一个便于识别的名字，例如「香港节点」「晚高峰测速」等。',
  description: '可选的备注信息，用于记录这个配置的用途或注意事项。',
  url: '延迟测速（HTTPing）和下载测速使用的地址。建议填写自建的测速文件地址（如你 VPS 上的大文件），这样测出的延迟和速度更贴近真实使用场景。默认地址不保证可用。',
  httping: 'TCPing：只做 TCP 握手，测「到 CF 节点」的延迟，速度快、更稳定，但拿不到地区码，无法按地区过滤。\nHTTPing：用 HTTP 请求测「本地→CF→源站」的完整延迟，能获取地区码、反映真实访问延迟，但对网络要求更高、更容易超时。',
  httpingStatusCode: 'HTTPing 模式下判定测速成功的 HTTP 状态码。填 0 表示默认接受 200、301、302。',
  httpingCFColo: '只测指定地区的 CF 节点，填 IATA 机场三字码，英文逗号分隔（如 HKG 香港、SIN 新加坡、TPE 台北、NRT 东京、ICN 首尔）。留空表示所有地区。仅 HTTPing 模式生效。',
  tcpPort: '延迟测速和下载测速使用的目标端口，默认 443（HTTPS）。',
  routines: '延迟测速的并发线程数。越大测速越快，但过高会占用大量连接和资源，还可能被网络限制导致超时。建议 100~200，网络环境差时适当调低。',
  randomIpNum: '非 allip 模式下，每个 /24 段随机抽取的 IP 数量，段内会自动去重。默认 1；设为 10 时，原本每个 /24 抽 1 个变成抽 10 个，总测试数约放大 10 倍。allip 开启时该参数无效；IPv6 不受影响。',
  clashTopN: '测速完成后，按最终结果顺序（下载速度降序）取前 N 个可用节点，使用 dev.yaml 的 &p 模板生成 Cloudflare-1...Cloudflare-N，并写入三个 Cloudflare 分组。默认 10。输出文件为 dev.yaml 同目录下的 yyyyMMddHHmmss.yaml。',
  pingTimes: '每个 IP 进行延迟测速的次数，只对成功请求求平均；失败次数计入丢包率。测速次数越多，平均延迟和丢包率越准确，但耗时也更长。默认 10 次，可调到 100 次。',
  testCount: '延迟测速并排序后，从延迟最低的开始，进行真实下载测速的节点数量。默认 10。只会对这前 N 个节点做带宽测试，避免浪费流量。',
  downloadTime: '单个 IP 下载测速的最长时间（秒）。太短会导致测速结果偏低。建议 8~10 秒。',
  minSpeed: '只保留下载速度高于该值（MB/s）的节点。设为 0 表示不设下限。注意：设置下限后程序会测更多节点直到凑够数量，会消耗更多流量。',
  maxDelay: '只保留平均延迟低于该值（毫秒）的节点。默认 9999 表示不限制。HTTPing 模式延迟含回源，建议放宽（如 300~500）。',
  minDelay: '只保留平均延迟高于该值（毫秒）的节点。默认 0 表示不限制。',
  maxLossRate: '只保留丢包率低于或等于该值的节点，范围 0~1。设 0 会过滤掉任何丢包的节点。默认 1 表示不限制。',
  ipFile: '存放要测速的 Cloudflare IP 段（CIDR 格式）的文件路径，每行一个段。默认 ip.txt（首次运行会自动生成）。',
  ipText: '直接指定要测速的 IP 段，英文逗号分隔（如 1.1.1.1,2.2.2.2/24）。留空则使用「IP 段文件」。',
  output: '测速结果 CSV 文件的保存路径。留空则默认以当前时间命名（格式 yyyyMMddHHmmss.csv）。',
  printNum: '测速完成后显示的结果条数，0 表示不显示结果。',
  disable: '开启后跳过下载测速，测速结果将按延迟排序（而非下载速度）。',
  testAll: '开启后对 IP 段内的每个 IP 都测速（而非每个 /24 段随机一个）。仅支持 IPv4，IP 数量过大可能耗尽内存。服务端默认限制 20 万 IP，可在启动时用 -max-allip-ips 调整，设为 0 则不限制。',
  debug: '开启后输出更详细的调试日志，便于排查测速失败的原因。',
  cronEnabled: '开启后按下面的 Cron 表达式定时自动执行测速。',
  cronExpr: '6 段式（含秒）Cron 表达式，例如「0 0 2 * * *」表示每天凌晨 2 点执行。',
}

function defaultForm() {
  return {
    name: '默认配置',
    description: '',
    url: 'https://cf.xiu2.xyz/url',
    httping: false,
    httpingStatusCode: 0,
    httpingCFColo: 'HKG,SIN,TPE,KHH,NRT,KIX,ICN',
    tcpPort: 443,
    routines: 200,
    randomIpNum: 1,
    pingTimes: 10,
    testCount: 10,
    downloadTime: 10,
    minSpeed: 0,
    maxDelay: 9999,
    minDelay: 0,
    maxLossRate: 1.0,
    ipFile: 'ip.txt',
    ipText: '',
    output: '',
    printNum: 10,
    clashTopN: 10,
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

<style scoped>
.tip-icon {
  margin-left: 4px;
  color: #909399;
  cursor: help;
  font-size: 14px;
  vertical-align: -2px;
}
.tip-icon:hover {
  color: #409eff;
}
</style>
