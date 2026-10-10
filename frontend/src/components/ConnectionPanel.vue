<script setup>
import { inject } from 'vue'
import { useConnection } from '../composables/useConnection.js'
import Icon from './Icon.vue'
const wb = inject('workbench')
const s = wb.state
const c = useConnection(s)
</script>

<template>
  <section class="connection-panel">
    <div class="panel-heading"><h2>微信连接</h2><span id="panel-status" class="small-status" :class="{ ready: s.ready }">{{ c.panelLabel }}</span></div>
    <p v-if="c.hint" id="connection-hint">{{ c.hint }}</p>
    <ol class="connection-steps">
      <li id="step-service" :class="{ complete: s.serviceReady }"><span class="step-indicator"><Icon name="check" /></span><span>本地下载服务</span><span class="step-state">{{ s.serviceReady ? '已启动' : c.starting ? '启动中' : '未启动' }}</span></li>
      <li id="step-wechat" :class="{ complete: c.wechat }"><span class="step-indicator"><Icon name="check" /></span><span>电脑版微信</span><span class="step-state">{{ c.wechat ? '运行中' : c.running ? '请登录' : '等待连接' }}</span></li>
      <li id="step-page" :class="{ complete: s.ready }"><span class="step-indicator"><Icon name="check" /></span><span>视频号数据</span><span class="step-state">{{ c.pageLabel }}</span></li>
    </ol>
    <button id="open-wechat" class="button button-secondary full-width" data-action="open-wechat" :hidden="!c.running || s.ready" @click="wb.openWeChat">连接说明</button>
    <button id="disconnect-button" class="text-button disconnect-button" data-action="disconnect" :hidden="!(s.desktop?.backend?.owned || c.running)" :disabled="s.connecting" @click="wb.disconnect"><Icon name="power" />停止下载服务</button>
    <button id="refresh-wechat" class="text-button" data-action="refresh-wechat" :hidden="!c.running || !Number(s.desktop?.channels?.clients)" @click="wb.refreshWeChat"><Icon name="refresh" />刷新微信连接</button>
  </section>
</template>
