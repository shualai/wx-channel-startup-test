<script setup>
import { computed, ref, watch } from 'vue'
import Icon from './Icon.vue'
defineOptions({ inheritAttrs: false })
const props = defineProps({ src: String, alt: { type: String, default: '' } })
const failed = ref(false)
const safeSource = computed(() => {
  try { const url = new URL(props.src); return ['https:', 'http:'].includes(url.protocol) ? url.href : '' } catch { return '' }
})
watch(() => props.src, () => { failed.value = false })
</script>

<template>
  <img v-if="safeSource && !failed" v-bind="$attrs" :src="safeSource" :alt="alt" referrerpolicy="no-referrer" loading="lazy" @error="failed = true">
  <slot v-else><Icon name="video" /></slot>
</template>
