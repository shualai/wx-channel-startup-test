<script setup>
import { computed, inject, nextTick, ref } from 'vue'
import Icon from './Icon.vue'
import MediaImage from './MediaImage.vue'
import ConnectionEmpty from './ConnectionEmpty.vue'

const wb = inject('workbench')
const s = wb.state
const modes = [
  { value: 'video', label: '搜索视频' },
  { value: 'author', label: '搜索作者' },
  { value: 'link', label: '粘贴链接' },
]
const tabButtons = {}
const queryInput = ref(null)
const linkInput = ref(null)
const authorMode = computed(() => s.mode === 'author' && !s.author)
const results = computed(() => authorMode.value ? s.authors : s.items)
const title = computed(() => s.author ? `${s.author.name} 的作品` : authorMode.value ? '作者列表' : s.mode === 'link' ? '解析结果' : '视频列表')
const downloadable = computed(() => s.items.filter(video => video.canDownload === true))
const selectedOnPage = computed(() => downloadable.value.filter(video => s.selected.has(String(video.id))).length)
const allSelected = computed(() => downloadable.value.length > 0 && selectedOnPage.value === downloadable.value.length)
const partlySelected = computed(() => selectedOnPage.value > 0 && selectedOnPage.value < downloadable.value.length)
const emptyResult = computed(() => {
  if (s.query || s.author) {
    return {
      title: authorMode.value ? '没有找到匹配的作者' : '没有找到视频',
      message: s.mode === 'link' ? '请检查分享链接是否有效，或重新从微信复制链接。' : '试试更短的关键词，或者换一个名称再次搜索。',
      icon: 'search',
    }
  }
  if (s.mode === 'link') return { title: '把分享链接粘贴到上方', message: '解析后可以一次选择多个视频进行下载。', icon: 'link' }
  if (authorMode.value) return { title: '找到作者，浏览 TA 的作品', message: '输入作者名称，选择结果中的“查看作品”。', icon: 'user' }
  return { title: '查找你想保存的视频', message: '输入视频关键词，搜索后勾选需要的内容。', icon: 'search' }
})

async function moveTab(event) {
  if (!['ArrowLeft', 'ArrowRight', 'Home', 'End'].includes(event.key)) return
  const current = modes.findIndex(mode => mode.value === s.mode)
  const next = event.key === 'Home' ? 0 : event.key === 'End' ? modes.length - 1 : (current + (event.key === 'ArrowRight' ? 1 : -1) + modes.length) % modes.length
  event.preventDefault()
  wb.setMode(modes[next].value)
  await nextTick()
  tabButtons[modes[next].value]?.focus()
}

function submit() {
  wb.submitSearch()
  if (!(s.mode === 'link' ? s.linkText : s.queryText).trim()) {
    const input = s.mode === 'link' ? linkInput : queryInput
    input.value?.focus()
  }
}

function linkKeydown(event) {
  if (event.key === 'Enter' && (event.ctrlKey || event.metaKey)) {
    event.preventDefault()
    submit()
  }
}
</script>

<template>
  <section id="view-find" class="view" aria-label="查找视频" :hidden="s.view !== 'find'">
    <div class="search-surface">
      <div class="search-tabs" role="tablist" aria-label="查找方式" @keydown="moveTab">
        <button v-for="mode in modes" :id="`tab-${mode.value}`" :key="mode.value" :ref="el => { tabButtons[mode.value] = el }" type="button" role="tab" :data-mode="mode.value" aria-controls="search-panel" :aria-selected="s.mode === mode.value" :tabindex="s.mode === mode.value ? 0 : -1" @click="wb.setMode(mode.value)">{{ mode.label }}</button>
      </div>
      <form id="search-form" novalidate @submit.prevent="submit">
        <div id="search-panel" role="tabpanel" :aria-labelledby="`tab-${s.mode}`">
          <label id="search-label" for="search-input" class="sr-only">{{ s.mode === 'author' ? '作者名称' : '视频关键词' }}</label>
          <div class="search-input-row">
            <Icon name="search" class="search-icon" :hidden="s.mode === 'link'" />
            <input id="search-input" ref="queryInput" v-model="s.queryText" name="query" autocomplete="off" maxlength="500" :placeholder="s.mode === 'author' ? '输入作者名称，查看 TA 的视频作品' : '输入视频关键词，例如摄影、旅行、美食'" :hidden="s.mode === 'link'">
            <textarea id="link-input" ref="linkInput" v-model="s.linkText" class="link-input" aria-label="视频号分享链接，每行一个" rows="3" placeholder="粘贴视频号分享链接，多条链接请换行" :hidden="s.mode !== 'link'" @keydown="linkKeydown"></textarea>
            <button id="search-button" class="button button-primary search-submit" type="submit" :disabled="!s.ready || s.loading || !s.api">{{ s.loading ? '查找中…' : s.mode === 'link' ? '解析链接' : '搜索' }}</button>
          </div>
          <p id="search-hint" class="input-hint">{{ s.mode === 'link' ? '支持微信视频号分享链接。多条链接每行一条，解析后可批量选择。' : '搜索结果来自当前已登录的微信账号。' }}</p>
        </div>
      </form>
    </div>

    <div class="results-toolbar">
      <div class="results-heading">
        <button id="back-to-authors" class="text-button" type="button" :hidden="!s.author" @click="wb.backToAuthors()"><Icon name="arrow" class="flip" />{{ s.authorSource === 'following' ? '返回我的关注' : '返回作者' }}</button>
        <h2 id="results-title">{{ title }}</h2>
        <span id="results-count" class="muted">{{ results.length ? `${results.length} ${authorMode ? '位作者' : '个视频'}` : '' }}</span>
      </div>
      <label id="select-all-wrap" class="select-all" :hidden="authorMode || !s.items.length"><input id="select-all" type="checkbox" :disabled="!downloadable.length" :checked="allSelected" :indeterminate="partlySelected" @change="wb.selectAll($event.target.checked)">全选本页</label>
    </div>

    <div id="search-results" class="results-list" aria-live="polite" :aria-busy="s.loading">
      <div v-if="s.loading && !results.length" class="loading-message"><span class="spinner" aria-hidden="true"></span>{{ s.mode === 'link' ? '正在解析分享链接…' : s.author ? '正在获取作者作品…' : '正在查找，请稍候…' }}</div>
      <template v-else-if="!results.length">
        <ConnectionEmpty v-if="!s.ready" />
        <div v-else class="empty-state"><div class="empty-symbol"><Icon :name="emptyResult.icon" /></div><h3>{{ emptyResult.title }}</h3><p>{{ emptyResult.message }}</p></div>
      </template>
      <template v-else-if="authorMode">
        <article v-for="author in results" :key="author.id || author.username" class="result-row author-row">
          <div class="avatar"><MediaImage :src="author.avatar" alt=""><Icon name="user" /></MediaImage></div>
          <div class="result-main"><h3>{{ author.name || '未命名作者' }}</h3><p class="author-description">{{ author.description || '查看作者发布的视频作品' }}</p></div>
          <button class="button button-secondary" type="button" data-action="author" :data-id="author.id || author.username" :disabled="!s.ready || s.loading" @click="wb.showAuthor(String(author.id || author.username))">查看作品</button>
        </article>
      </template>
      <template v-else>
        <article v-for="video in results" :key="String(video.id)" class="result-row" :class="{ 'is-focused': String(s.focus) === String(video.id) }" :data-row-id="String(video.id)">
          <label class="result-check"><input type="checkbox" :data-video-check="String(video.id)" :aria-label="`选择 ${video.title || '视频'}`" :checked="s.selected.has(String(video.id))" :disabled="video.canDownload !== true" @change="wb.selectVideo(String(video.id), $event.target.checked)"></label>
          <div class="thumbnail"><MediaImage :src="video.cover" alt="" /><span v-if="wb.durationText(video.duration)" class="duration">{{ wb.durationText(video.duration) }}</span></div>
          <button class="result-main" type="button" data-action="inspect" :data-id="String(video.id)" @click="wb.inspect(String(video.id))">
            <span class="result-title">{{ video.title || '未命名视频' }}</span>
            <span class="result-meta"><span>{{ video.author || '未知作者' }}</span><span v-if="video.publishTime">· {{ wb.dateText(video.publishTime) }}</span><span v-if="video.canDownload !== true">· 此类型暂不支持下载</span></span>
          </button>
          <button class="icon-button row-action" type="button" data-action="download-one" :data-id="String(video.id)" :aria-label="`下载 ${video.title || '视频'}`" :disabled="s.submitting || !s.ready || video.canDownload !== true" @click="wb.download([video])"><Icon name="download" /></button>
        </article>
      </template>
    </div>

    <div class="load-more-wrap"><button id="load-more" class="button button-secondary" type="button" :hidden="!s.hasMore" :disabled="s.loading || !s.ready" @click="wb.search(true)">{{ s.loading ? '加载中…' : '加载更多' }}</button></div>
    <div id="selection-bar" class="selection-bar" :hidden="s.selected.size === 0">
      <div><strong id="selection-count">已选 {{ s.selected.size }} 个视频</strong><button class="text-button" type="button" data-action="clear-selection" @click="wb.clearSelection()">清空选择</button></div>
      <button id="download-selected" class="button button-primary" type="button" data-action="download-selected" :disabled="s.submitting || !s.ready" @click="wb.downloadSelected()"><Icon v-if="!s.submitting" name="download" />{{ s.submitting ? '正在确认最高画质…' : '下载所选' }}</button>
    </div>
  </section>
</template>
