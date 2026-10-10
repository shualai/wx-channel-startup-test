<script setup>
import { computed, inject } from 'vue'
import Icon from './Icon.vue'
const wb = inject('workbench')
const s = wb.state
const content = computed(() => {
  const status = s.desktop
  if (!status || status.state === 'starting') return { loading: true }
  if (status.state === 'needs_attention') return { title: '视频号连接未完成', message: status.hint || '连接恢复后会自动继续。', icon: 'info', action: 'open-wechat', label: '连接说明' }
  if (status.backend?.running) return { title: '正在连接微信', message: status.hint || '请保持电脑版微信已登录，连接成功后即可在这里操作。', icon: 'search' }
  if (['error', 'backend_missing'].includes(status.state)) return { title: '服务启动需要处理', message: status.hint || '检查提示后，可以重新启动服务。', icon: 'info', action: 'connect', label: '重试启动' }
  return { title: '下载服务已停止', message: '点击启动服务，继续查找视频和下载。', icon: 'search', action: 'connect', label: '启动服务' }
})
</script>

<template>
  <div v-if="content.loading" class="loading-message"><span class="spinner" aria-hidden="true"></span>正在启动本地下载服务，请留意系统权限提示…</div>
  <div v-else class="empty-state">
    <div class="empty-symbol"><Icon :name="content.icon" /></div><h3>{{ content.title }}</h3><p>{{ content.message }}</p>
    <button v-if="content.action" class="button button-secondary" :data-action="content.action" :disabled="s.connecting" @click="content.action === 'connect' ? wb.connect() : wb.openWeChat()">{{ content.label }}</button>
  </div>
</template>
