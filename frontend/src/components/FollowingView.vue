<script setup>
import { computed, inject } from 'vue'
import Icon from './Icon.vue'
import MediaImage from './MediaImage.vue'
import ConnectionEmpty from './ConnectionEmpty.vue'

const wb = inject('workbench')
const s = wb.state
const filter = computed(() => s.followingFilter.trim().toLocaleLowerCase())
const authors = computed(() => s.following.items.filter(author => !filter.value || `${author.name || ''} ${author.description || ''}`.toLocaleLowerCase().includes(filter.value)))
const summary = computed(() => {
  if (!s.following.loaded) return '读取当前微信账号关注的作者'
  return `${filter.value ? `匹配 ${authors.value.length} 位 · ` : ''}已加载 ${s.following.items.length} 位${s.following.total != null ? ` / 共 ${s.following.total} 位` : ''}${!s.ready ? ' · 当前显示本次已读取的列表' : ''}`
})
const refreshRequired = computed(() => Number(s.followingErrorCode) === 501)
</script>

<template>
  <section id="view-following" class="view" aria-label="我的关注" :hidden="s.view !== 'following'">
    <div class="section-toolbar">
      <div><h2>我关注的视频号</h2><p id="following-summary" class="muted">{{ summary }}</p></div>
      <button id="refresh-following" class="button button-secondary" type="button" data-action="refresh-following" :disabled="!s.ready || s.followingLoading" @click="wb.loadFollowing(false)"><Icon v-if="!s.followingLoading" name="refresh" />{{ s.followingLoading ? '正在读取…' : '刷新列表' }}</button>
    </div>
    <div class="following-filter"><Icon name="search" /><label class="sr-only" for="following-filter">筛选已加载的关注作者</label><input id="following-filter" v-model="s.followingFilter" type="search" autocomplete="off" placeholder="筛选已加载的作者名称"></div>
    <div id="following-list" class="results-list" aria-live="polite" :aria-busy="s.followingLoading">
      <div v-if="s.followingLoading && !s.following.items.length" class="loading-message"><span class="spinner" aria-hidden="true"></span>正在读取你关注的视频号…</div>
      <ConnectionEmpty v-else-if="!s.following.items.length && !s.ready" />
      <div v-else-if="s.followingError && !s.following.items.length" class="empty-state">
        <div class="empty-symbol"><Icon name="user" /></div><h3>关注列表未能读取</h3><p>{{ s.followingError }}</p>
        <button class="button button-secondary" type="button" :data-action="refreshRequired ? 'refresh-wechat' : 'refresh-following'" :disabled="s.followingLoading" @click="refreshRequired ? wb.refreshWeChat() : wb.loadFollowing(false)">{{ refreshRequired ? '刷新微信连接' : '重新读取' }}</button>
      </div>
      <div v-else-if="s.following.loaded && !s.following.items.length" class="empty-state"><div class="empty-symbol"><Icon name="user" /></div><h3>当前账号还没有关注的视频号</h3><p>关注作者后，点击“刷新列表”同步。</p></div>
      <div v-else-if="!authors.length && filter" class="empty-state"><div class="empty-symbol"><Icon name="user" /></div><h3>已加载的作者中没有匹配结果</h3><p>{{ s.following.hasMore ? '可以清空筛选条件，或加载更多关注作者后再筛选。' : '试试更短的作者名称。' }}</p></div>
      <template v-else>
        <article v-for="author in authors" :key="author.username || author.id" class="result-row author-row">
          <div class="avatar"><MediaImage :src="author.avatar" alt=""><Icon name="user" /></MediaImage></div>
          <div class="result-main"><h3>{{ author.name || '未命名作者' }}</h3><p class="author-description">{{ author.description || '你关注的视频号作者' }}</p></div>
          <button class="button button-secondary" type="button" data-action="following-author" :data-id="author.username || author.id" :disabled="!s.ready || s.loading" @click="wb.showFollowingAuthor(String(author.username || author.id))">查看作品</button>
        </article>
      </template>
    </div>
    <div class="load-more-wrap"><button id="following-more" class="button button-secondary" type="button" data-action="more-following" :hidden="!s.following.hasMore" :disabled="!s.ready || s.followingLoading" @click="wb.loadFollowing(true)">{{ s.followingLoading ? '正在加载…' : '加载更多关注作者' }}</button></div>
  </section>
</template>
