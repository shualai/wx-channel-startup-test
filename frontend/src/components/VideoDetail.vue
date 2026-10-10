<script setup>
import { computed, inject } from 'vue'
import Icon from './Icon.vue'
import MediaImage from './MediaImage.vue'
import StudioAPI from '../api/studio-api.js'
const wb = inject('workbench')
const s = wb.state
const video = computed(() => s.items.find(item => String(item.id) === String(s.focus)))
const quality = computed(() => StudioAPI.downloadQualityInfo(video.value))
const dimensions = (width, height) => `${width}×${height}`
const resolution = (width, height) => `${Math.min(width, height)}p`
const availableQuality = computed(() => {
  const q = quality.value
  if (!q.canDownload) return '此类型暂不支持下载'
  if (q.mode === 'original') return '原片地址（文件尺寸待校验）'
  if (q.width > 0 && q.height > 0) return `${resolution(q.width, q.height)} · ${dimensions(q.width, q.height)}`
  return q.mode === 'specific' ? '最高可用规格（尺寸待确认）' : '下载前确认最高画质'
})
const qualityNote = computed(() => {
  const q = quality.value
  if (!q.canDownload) return '图集或直播等内容暂不支持视频下载。'
  if (q.mode === 'original') return '已获取原片地址，下载前会重新核对详情，下载时校验文件。'
  if (q.width > 0 && q.height > 0 && q.sourceWidth * q.sourceHeight > q.width * q.height) {
    return `微信标注原视频为 ${resolution(q.sourceWidth, q.sourceHeight)}，当前返回的最高下载规格为 ${resolution(q.width, q.height)}。下载前会重新获取详情，优先使用原片或更高规格。`
  }
  return '下载前重新获取完整详情，优先原片；没有原片地址时，选择实际返回的最高分辨率规格。'
})
</script>

<template>
  <section id="detail-panel" class="detail-panel">
    <h2>视频详情</h2><div id="video-detail">
      <template v-if="video">
        <MediaImage v-if="video.cover" class="detail-cover" :src="video.cover" alt="视频封面"><template #default><span></span></template></MediaImage>
        <h3 class="detail-title">{{ video.title || '未命名视频' }}</h3>
        <dl class="detail-facts">
          <dt>作者</dt><dd>{{ video.author || '未知作者' }}</dd><dt>时长</dt><dd>{{ wb.durationText(video.duration) || '待获取' }}</dd>
          <dt>发布于</dt><dd>{{ video.publishTime ? wb.dateText(video.publishTime) : '待获取' }}</dd><dt>可用画质</dt><dd class="quality-current" id="available-quality">{{ availableQuality }}</dd>
          <template v-if="quality.sourceWidth > 0 && quality.sourceHeight > 0"><dt>微信标注</dt><dd>{{ dimensions(quality.sourceWidth, quality.sourceHeight) }}<p class="quality-explanation">原视频尺寸，不代表可下载画质</p></dd></template>
        </dl>
        <button class="button button-primary full-width" data-action="download-one" :data-id="video.id" :disabled="s.submitting || !s.ready || video.canDownload !== true" @click="wb.downloadOne(video.id)"><Icon name="download" />{{ s.submitting ? '正在确认最高画质…' : '按最高画质下载' }}</button>
        <p class="detail-note">{{ qualityNote }}</p>
      </template>
      <div v-else class="detail-placeholder"><Icon name="video" /><p>选择一个视频<br>在这里查看详情</p></div>
    </div>
  </section>
</template>
