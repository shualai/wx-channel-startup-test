<script setup>
import { computed, nextTick, onMounted, onUnmounted, provide, ref, watch } from 'vue'
import { useWorkbench } from './composables/useWorkbench.js'
import { useConnection } from './composables/useConnection.js'
import Icon from './components/Icon.vue'
import SearchView from './components/SearchView.vue'
import FollowingView from './components/FollowingView.vue'
import TasksView from './components/TasksView.vue'
import HistoryView from './components/HistoryView.vue'
import SettingsView from './components/SettingsView.vue'
import LogsView from './components/LogsView.vue'
import ConnectionPanel from './components/ConnectionPanel.vue'
import VideoDetail from './components/VideoDetail.vue'

const wb = useWorkbench()
provide('workbench', wb)
const s = wb.state
const c = useConnection(s)
const navigation = ref(null)
const views = [{ id: 'find', icon: 'search', name: '查找视频' }, { id: 'following', icon: 'user', name: '我的关注' }, { id: 'tasks', icon: 'download', name: '下载任务' }, { id: 'history', icon: 'clock', name: '下载记录' }, { id: 'settings', icon: 'settings', name: '下载设置' }, { id: 'logs', icon: 'logs', name: '查看日志' }]
const description = computed(() => wb.descriptions[s.view] || wb.descriptions.find)
const unfinished = computed(() => (s.batch?.tasks || []).filter(task => ['pending', 'queued', 'downloading', 'running', 'paused'].includes(task.status)).length)
const downloadsDir = computed(() => s.desktop?.downloadsDir || s.settings?.downloadsDir || '下载文件夹')
async function revealActiveNavigation() {
  await nextTick()
  navigation.value?.querySelector('[aria-current="page"]')?.scrollIntoView({ block: 'nearest', inline: 'nearest' })
}
watch(() => s.view, revealActiveNavigation)
onMounted(() => {
  window.addEventListener('resize', revealActiveNavigation)
  void wb.init().then(revealActiveNavigation)
})
onUnmounted(() => {
  window.removeEventListener('resize', revealActiveNavigation)
  wb.dispose()
})
</script>

<template>
  <a class="skip-link" href="#main">跳到主要内容</a>
  <div class="app-shell">
    <aside class="sidebar">
      <a class="brand" href="#find" aria-label="视频号下载工作台首页" @click.prevent="wb.setView('find')"><span class="brand-mark"><img src="/assets/app-icon.png" alt="" width="38" height="38"></span><span>视频号<span class="brand-caption">下载工作台</span></span></a>
      <nav ref="navigation" class="navigation" aria-label="主要导航">
        <button v-for="view in views" :key="view.id" class="nav-item" :class="{ 'is-active': s.view === view.id }" :data-view="view.id" :aria-current="s.view === view.id ? 'page' : undefined" @click="wb.setView(view.id)"><Icon :name="view.icon" /><span>{{ view.name }}</span><span v-if="view.id === 'tasks'" id="task-count" class="nav-count" :hidden="!unfinished">{{ unfinished }}</span></button>
      </nav>
      <div class="sidebar-bottom"><button class="nav-item" data-action="open-downloads" @click="wb.openDownloads"><Icon name="folder" /><span>打开下载文件夹</span></button><div class="local-note"><span class="status-dot"></span>文件保存在本机</div></div>
    </aside>
    <div class="workspace">
      <div class="feedback-bar"><span id="author-contact" class="author-contact">问题反馈 · QQ：877529681</span></div>
      <header class="topbar"><div><h1 id="page-title">{{ description[0] }}</h1><p id="page-description">{{ description[1] }}</p></div><div class="topbar-actions"><span id="connection-label" class="connection-label" :class="c.className" role="status"><span class="status-dot"></span><span>{{ c.label }}</span></span><button id="connect-button" class="button button-primary" :data-action="c.attention ? 'open-wechat' : 'connect'" :disabled="c.buttonDisabled" @click="c.attention ? wb.openWeChat() : wb.connect()">{{ c.buttonText }}</button></div></header>
      <div id="notice" class="notice" :class="{ success: s.notice?.success }" role="alert" :hidden="!s.notice"><Icon name="info" /><span id="notice-text">{{ s.notice?.message }}</span><button class="icon-button" data-action="dismiss-notice" aria-label="关闭提示" @click="wb.dismissNotice"><Icon name="close" /></button></div>
      <div class="content-columns">
        <main id="main" tabindex="-1"><SearchView /><FollowingView /><TasksView /><HistoryView /><SettingsView /><LogsView /></main>
        <aside class="inspector" aria-label="连接状态与视频详情">
          <ConnectionPanel /><VideoDetail />
          <section class="quick-guide" aria-labelledby="usage-heading"><h2 id="usage-heading">使用说明</h2><p>打开软件后，在微信中打开视频号。</p></section>
        </aside>
      </div>
      <footer class="statusbar"><span id="statusbar-text">{{ s.statusText }}</span><button class="text-button" data-action="open-downloads" @click="wb.openDownloads"><Icon name="folder" /><span id="download-path" :title="downloadsDir">{{ downloadsDir }}</span></button></footer>
    </div>
  </div>
  <div id="toast" class="toast" role="status" :hidden="!s.toast">{{ s.toast }}</div>
</template>
