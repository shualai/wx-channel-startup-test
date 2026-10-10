<script setup>
import { computed, inject } from 'vue'
import Icon from './Icon.vue'
import ConnectionEmpty from './ConnectionEmpty.vue'

const wb = inject('workbench')
const s = wb.state
const activeStatuses = ['pending', 'queued', 'downloading', 'running', 'paused']
const statusNames = { pending: '等待下载', queued: '等待下载', downloading: '下载中', running: '下载中', decrypting: '正在处理文件', completed: '已完成', done: '已完成', failed: '下载失败', paused: '已暂停', cancelled: '已取消', canceled: '已取消' }
const tasks = computed(() => s.batch?.tasks || [])
const unfinished = computed(() => tasks.value.filter(task => activeStatuses.includes(task.status)).length)
const controlsDisabled = computed(() => !unfinished.value || !s.serviceReady || s.batchBusy)
const summary = computed(() => {
  const total = Number(s.batch?.total || 0)
  const done = Number(s.batch?.done || 0)
  const failed = Number(s.batch?.failed || 0)
  return total ? `共 ${total} 个 · 完成 ${done} 个${failed ? ` · 失败 ${failed} 个` : ''}${s.batchPaused ? ' · 已暂停' : ''}` : '尚未开始下载'
})
function taskStatus(task) {
  return s.batchPaused && ['pending', 'queued', 'downloading', 'running'].includes(task.status) ? 'paused' : task.status
}
function statusClass(task) {
  const status = taskStatus(task)
  return Object.prototype.hasOwnProperty.call(statusNames, status) ? status : 'unknown'
}
function statusLabel(task) {
  const status = taskStatus(task)
  return Object.prototype.hasOwnProperty.call(statusNames, status) ? statusNames[status] : '等待状态更新'
}
function progress(task) {
  const value = Number(task.progress)
  return Number.isFinite(value) ? Math.min(100, Math.max(0, value)) : 0
}
function measurement(task) {
  const total = Number(task.totalMB)
  const downloaded = Number(task.downloadedMB)
  return Number.isFinite(total) && total > 0 ? `${Number.isFinite(downloaded) ? Math.max(0, downloaded).toFixed(1) : '0.0'} / ${total.toFixed(1)} MB` : `${Math.round(progress(task))}%`
}
</script>

<template>
  <section id="view-tasks" class="view" aria-label="下载任务" :hidden="s.view !== 'tasks'">
    <div class="section-toolbar">
      <div><h2>当前批次</h2><p id="batch-summary" class="muted">{{ summary }}</p></div>
      <div class="button-group">
        <button id="pause-batch" class="button button-secondary" type="button" data-action="pause" :hidden="s.batchPaused" :disabled="controlsDisabled" @click="wb.pauseBatch()"><Icon name="pause" />暂停</button>
        <button id="resume-batch" class="button button-secondary" type="button" data-action="resume" :hidden="!s.batchPaused" :disabled="controlsDisabled" @click="wb.resumeBatch()"><Icon name="play" />继续</button>
        <button id="cancel-batch" class="text-button danger" type="button" data-action="cancel" :disabled="controlsDisabled" @click="wb.cancelBatch()">取消未完成任务</button>
      </div>
    </div>
    <div id="task-list" class="task-list" aria-live="polite">
      <ConnectionEmpty v-if="!s.serviceReady" />
      <div v-else-if="!tasks.length" class="empty-state"><div class="empty-symbol"><Icon name="download" /></div><h3>还没有下载任务</h3><p>在查找视频中选择内容，然后点击“下载所选”。</p><button class="button button-secondary" type="button" data-action="go-find" @click="wb.setView('find')">去查找视频</button></div>
      <template v-else>
        <article v-for="(task, index) in tasks" :key="task.id || task.taskId || index" class="task-row">
          <div class="task-title-row"><h3>{{ task.title || '视频下载' }}</h3><span class="task-status" :class="statusClass(task)">{{ statusLabel(task) }}</span></div>
          <div class="task-meta"><span>{{ task.author || '' }}</span><span>{{ measurement(task) }}</span></div>
          <div class="progress-track" role="progressbar" :aria-label="`${task.title || '视频'}下载进度`" :aria-valuenow="Math.round(progress(task))" aria-valuemin="0" aria-valuemax="100"><div class="progress-fill" :style="{ transform: `scaleX(${progress(task) / 100})` }"></div></div>
          <p v-if="task.error" class="task-error">{{ task.error }}</p>
        </article>
      </template>
    </div>
  </section>
</template>
