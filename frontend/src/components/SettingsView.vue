<script setup>
import { computed, inject } from 'vue'
import Icon from './Icon.vue'
const wb = inject('workbench')
const s = wb.state
const busy = computed(() => s.settingsLoading || s.settingsSaving || s.settingsPicking)
const available = computed(() => Boolean(s.settings && s.token))
async function changeRemoteLogs(event) {
  const checkbox=event.target
  await wb.setRemoteLogs(checkbox.checked)
  checkbox.checked=Boolean(s.settings?.remoteLogEnabled)
}
</script>

<template>
  <section id="view-settings" class="view" aria-label="下载设置" :hidden="s.view !== 'settings'">
    <div class="section-toolbar"><div><h2>视频保存位置</h2><p class="muted">选择保存视频的文件夹，软件会记住你的设置。</p></div></div>
    <form id="download-settings-form" class="settings-form" @submit.prevent="wb.saveDownloadDirectory">
      <label for="download-directory">下载文件夹</label>
      <div class="directory-control"><input id="download-directory" v-model="s.settingsDraft" type="text" autocomplete="off" spellcheck="false" placeholder="例如 D:\视频号下载" aria-describedby="directory-help" :disabled="busy || !available"><button id="choose-download-directory" class="button button-secondary" type="button" data-action="choose-downloads" :disabled="busy || !available" @click="wb.chooseDownloadDirectory"><Icon v-if="!s.settingsPicking" name="folder" />{{ s.settingsPicking ? '正在选择…' : '选择文件夹' }}</button></div>
      <p id="directory-help" class="input-hint">新下载使用新目录，已有文件保留原位置。有未完成的下载时，请先完成或取消任务。</p>
      <div class="directory-current"><span>当前保存位置</span><p id="current-download-directory">{{ s.settings?.downloadsDir || (s.settingsLoading ? '正在读取…' : '未设置') }}</p></div>
      <div class="button-group">
        <button id="save-download-directory" class="button button-primary" type="submit" :disabled="busy || !available || !s.settingsDraft.trim() || s.settingsDraft.trim() === s.settings?.downloadsDir">{{ s.settingsSaving ? '保存中…' : s.desktop?.backend?.running ? '保存并重新连接' : '保存位置' }}</button>
        <button id="reset-download-directory" class="text-button" type="button" data-action="reset-downloads" :disabled="busy || !available" @click="wb.resetDownloadDirectory">使用默认目录</button>
        <button class="text-button" type="button" data-action="open-downloads" @click="wb.openDownloads"><Icon name="folder" />打开当前目录</button>
      </div>
      <p id="settings-message" class="settings-message" :class="{ 'is-error': s.settingsError }" role="status">{{ s.settingsMessage }}</p>
    </form>
    <div class="diagnostic-settings">
      <label class="diagnostic-option" for="send-diagnostics"><input id="send-diagnostics" type="checkbox" :checked="s.settings?.remoteLogEnabled" :disabled="!available || !s.settings?.remoteLogAvailable || s.remoteLogsSaving" @change="changeRemoteLogs"><span>发送故障日志</span></label>
      <p class="input-hint">自动发送运行日志，帮助作者排查问题。日志会隐藏密钥等敏感信息，可能包含文件名。</p>
    </div>
  </section>
</template>
