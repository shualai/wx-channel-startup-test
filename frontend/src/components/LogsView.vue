<script setup>
import { computed, inject, nextTick, ref, watch } from 'vue'
import Icon from './Icon.vue'
const wb = inject('workbench')
const s = wb.state
const output = ref(null)
const updated = computed(() => {
  if (!s.logs?.updatedAt) return ''
  const time = new Date(s.logs.updatedAt)
  return Number.isNaN(time.getTime()) ? '' : time.toLocaleString('zh-CN', { hour12: false })
})
watch(() => s.logs, async () => {
  await nextTick()
  if (output.value) output.value.scrollTop = s.logSource === 'diagnostics' ? 0 : output.value.scrollHeight
})
</script>

<template>
  <section id="view-logs" class="view" aria-label="查看日志" :hidden="s.view !== 'logs'">
    <div class="section-toolbar logs-toolbar">
      <div><h2>运行日志</h2><p class="muted">遇到问题时，选择“诊断报告”查看原因和处理建议。</p></div>
      <button id="refresh-logs" class="button button-secondary" :disabled="!s.token || s.logsLoading" @click="wb.loadLogs()"><Icon name="refresh" />{{ s.logsLoading ? '正在读取…' : '刷新' }}</button>
    </div>
    <div class="logs-controls">
      <div class="logs-source"><label for="log-source">日志来源</label><select id="log-source" :value="s.logSource" :disabled="!s.token" @change="wb.loadLogs($event.target.value)"><option value="diagnostics">诊断报告</option><option value="backend">下载引擎</option><option value="desktop">工作台</option></select></div>
      <div class="button-group"><button id="export-diagnostics" class="text-button" :disabled="!s.token || s.logsLoading" @click="wb.exportDiagnostics"><Icon name="download" />导出诊断报告</button><button id="copy-logs" class="text-button" :disabled="!s.logs?.text || s.logsLoading" @click="wb.copyLogs"><Icon name="copy" />复制日志</button><button id="open-logs" class="text-button" :disabled="!s.token" @click="wb.openLogFolder"><Icon name="folder" />打开日志文件夹</button></div>
    </div>
    <p v-if="s.logsError" id="logs-error" class="logs-error" role="alert">{{ s.logsError }}<button class="text-button" @click="wb.loadLogs()">重试</button></p>
    <div v-if="s.logsLoading && !s.logs" class="loading-message" role="status"><span class="spinner" aria-hidden="true"></span>正在读取日志…</div>
    <template v-else-if="s.logs?.text">
      <div class="logs-meta"><span>{{ s.logs.fileName }}</span><span v-if="updated">文件更新于 {{ updated }}</span></div>
      <label class="sr-only" for="log-output">日志内容</label><textarea id="log-output" ref="output" class="log-output" :value="s.logs.text" readonly spellcheck="false" wrap="soft" :aria-busy="s.logsLoading"></textarea>
      <p class="input-hint">{{ s.logs.truncated ? '仅显示最近 500 行（最多 64 KB），更早记录可在日志文件夹查看。' : '显示当前日志内容。' }} 页面已隐藏连接令牌、签名链接参数等敏感信息。</p>
    </template>
    <div v-else-if="!s.logsError" class="empty-state"><div class="empty-symbol"><Icon name="logs" /></div><h3>暂无日志</h3><p>{{ s.logSource === 'backend' ? '下载引擎启动后会生成运行日志，稍后点击刷新查看。' : '工作台尚未生成日志，稍后点击刷新查看。' }}</p></div>
  </section>
</template>
