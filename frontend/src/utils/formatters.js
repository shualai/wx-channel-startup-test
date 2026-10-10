import StudioAPI from '../api/studio-api.js';

export function dateText(value, withTime = false) {
  if (!value) return '日期未知';
  let input = value;
  if (/^\d+$/.test(String(value))) input = Number(value) * (Number(value) < 1e12 ? 1000 : 1);
  const date = new Date(input);
  if (Number.isNaN(date.getTime())) return String(value);
  return new Intl.DateTimeFormat('zh-CN', {
    year: 'numeric', month: '2-digit', day: '2-digit',
    ...(withTime ? { hour: '2-digit', minute: '2-digit', hour12: false } : {}),
  }).format(date);
}

export function durationText(milliseconds) {
  const seconds = Math.max(0, Math.round(Number(milliseconds || 0) / 1000));
  if (!seconds || !Number.isFinite(seconds)) return '';
  const minutes = Math.floor(seconds / 60);
  return minutes >= 60
    ? `${Math.floor(minutes / 60)}:${String(minutes % 60).padStart(2, '0')}:${String(seconds % 60).padStart(2, '0')}`
    : `${minutes}:${String(seconds % 60).padStart(2, '0')}`;
}

export function sizeText(bytes) {
  const size = Number(bytes);
  if (!Number.isFinite(size) || size <= 0) return '';
  if (size >= 1024 ** 3) return `${(size / 1024 ** 3).toFixed(2)} GB`;
  return `${(size / 1024 ** 2).toFixed(1)} MB`;
}

export function qualityText(video) {
  if (video?.downloadQuality) return video.downloadQuality;
  try { return StudioAPI.describeDownloadQuality(video); }
  catch { return '下载前获取可用画质'; }
}

export function safeImage(value) {
  try {
    const url = new URL(value);
    return ['https:', 'http:'].includes(url.protocol) ? url.href : '';
  } catch { return ''; }
}
