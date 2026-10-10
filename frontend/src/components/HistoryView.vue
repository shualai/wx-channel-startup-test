<script setup>
import { computed, inject } from 'vue'
import Icon from './Icon.vue'
import ConnectionEmpty from './ConnectionEmpty.vue'

const wb = inject('workbench')
const s = wb.state
const items = computed(() => s.history?.items || [])
const summary = computed(() => s.history ? `共 ${s.history.total ?? items.value.length} 条下载记录` : '在这里查看下载记录')
const hasPagination = computed(() => s.serviceReady && !s.historyLoading && (s.historyPage > 1 || s.history?.hasMore))
const statusNames = { completed: '已保存', failed: '失败', pending: '等待下载', queued: '等待下载', in_progress: '下载中', downloading: '下载中', running: '下载中', decrypting: '正在处理文件', paused: '已暂停', cancelled: '已取消', canceled: '已取消' }
function statusLabel(status) {
  return Object.prototype.hasOwnProperty.call(statusNames, status) ? statusNames[status] : '状态未知'
}
</script>

<template>
  <section id="view-history" class="view" aria-label="下载记录" :hidden="s.view !== 'history'">
    <div class="section-toolbar">
      <div><h2>已保存的文件</h2><p id="history-summary" class="muted">{{ summary }}</p></div>
      <button class="button button-secondary" type="button" data-action="refresh-history" :disabled="!s.serviceReady || s.historyLoading" @click="wb.loadHistory()"><Icon name="refresh" />{{ s.historyLoading ? '正在读取…' : '刷新' }}</button>
    </div>
    <div id="history-list" class="history-list" aria-live="polite" :aria-busy="s.historyLoading">
      <ConnectionEmpty v-if="!s.serviceReady" />
      <div v-else-if="s.historyLoading" class="loading-message"><span class="spinner" aria-hidden="true"></span>正在读取下载记录…</div>
      <div v-else-if="!items.length" class="empty-state"><div class="empty-symbol"><Icon name="folder" /></div><h3>还没有保存的视频</h3><p>下载完成后，记录会出现在这里。</p><button class="button button-secondary" type="button" data-action="go-find" @click="wb.setView('find')">去查找视频</button></div>
      <template v-else>
        <article v-for="(file, index) in items" :key="file.id || file.filePath || index" class="history-row">
          <div class="file-icon"><Icon name="video" /></div>
          <div class="history-info"><h3>{{ file.title || file.filename || '未命名视频' }}</h3><p>{{ file.author || '未知作者' }} · {{ wb.dateText(file.downloadTime, true) }}<template v-if="file.size"> · {{ wb.sizeText(file.size) }}</template></p><div v-if="file.filePath" class="history-path">{{ file.filePath }}</div></div>
          <span>{{ statusLabel(file.status) }}</span>
        </article>
      </template>
    </div>
    <div id="history-pagination" class="pagination" :hidden="!hasPagination">
      <button id="history-prev" class="button button-secondary" type="button" :disabled="s.historyPage <= 1 || s.historyLoading" @click="wb.changeHistoryPage(-1)">上一页</button>
      <span id="history-page-label">第 {{ s.historyPage }} 页</span>
      <button id="history-next" class="button button-secondary" type="button" :disabled="!s.history?.hasMore || s.historyLoading" @click="wb.changeHistoryPage(1)">下一页</button>
    </div>
  </section>
</template>
