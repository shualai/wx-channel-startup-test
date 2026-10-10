<script setup>
defineProps({ name: { type: String, default: 'video' }, size: [Number, String] })
const paths = {
  video: 'm10 8 6 4-6 4Z', search: 'm16 16 5 5',
  download: 'M12 3v12m-5-5 5 5 5-5M4 16v4h16v-4',
  folder: 'M3 7V5h6l2 2h10v13H3Zm0 4h18', clock: 'M12 7v5l3 2',
  link: 'm10 13 4-4m-6 7-2 2a4 4 0 0 1-6-6l5-5a4 4 0 0 1 6 0m2 0 2-2a4 4 0 0 1 6 6l-5 5a4 4 0 0 1-6 0',
  user: 'M4 21v-2a8 8 0 0 1 16 0v2', arrow: 'M5 12h14m-5-5 5 5-5 5',
  check: 'm5 12 4 4L19 6', refresh: 'M20 8a8 8 0 1 0 0 8M20 3v5h-5',
  close: 'm6 6 12 12M6 18 18 6', pause: 'M8 5v14M16 5v14',
  play: 'm7 4 13 8-13 8Z', info: 'M12 11v6m0-11v1', power: 'M12 2v10M6 5a9 9 0 1 0 12 0',
  settings: 'M4 6h6m4 0h6M4 12h10m4 0h2M4 18h2m4 0h10',
  logs: 'M8 3H5v18h14V7l-4-4H8Zm7 0v5h4M8 12h8m-8 4h6',
  copy: 'M9 9h12v12H9ZM15 5V3H3v12h2',
}
</script>

<template>
  <svg class="icon" viewBox="0 0 24 24" aria-hidden="true" focusable="false" :style="size ? { width: `${size}px`, height: `${size}px` } : undefined">
    <rect v-if="name === 'video'" x="3" y="4" width="18" height="16" rx="4" />
    <circle v-if="name === 'search'" cx="10.5" cy="10.5" r="6.5" />
    <circle v-if="name === 'clock' || name === 'info'" cx="12" cy="12" r="9" />
    <circle v-if="name === 'user'" cx="12" cy="8" r="4" />
    <template v-if="name === 'settings'"><circle cx="12" cy="6" r="2" /><circle cx="16" cy="12" r="2" /><circle cx="8" cy="18" r="2" /></template>
    <path :d="paths[name] || paths.video" :transform="name === 'link' ? 'translate(1 0)' : undefined" />
  </svg>
</template>
