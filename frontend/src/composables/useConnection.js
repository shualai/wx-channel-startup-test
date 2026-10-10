import { computed } from 'vue'

export function useConnection(s) {
  return computed(() => {
    const status = s.desktop || {}
    const starting = !s.desktop || Boolean(status.backend?.starting || status.state === 'starting')
    const running = Boolean(status.backend?.running || starting)
    const attention = status.state === 'needs_attention' && !s.ready
    const error = attention || ['error', 'backend_missing'].includes(status.state)
    const labels = { idle: '下载服务已停止', backend_missing: '缺少下载组件', starting: '正在启动服务', waiting_wechat: '等待微信登录', page_preparing: '正在连接视频号', reconnecting: '正在恢复连接', needs_attention: '连接未完成', ready: '微信已连接', error: '连接需要处理' }
    return {
      starting, running, attention,
      className: s.ready ? 'ready' : error ? 'error' : running ? 'starting' : '',
      label: s.ready ? '微信已连接' : labels[status.state] || (starting ? '正在启动服务' : running ? '正在连接微信' : '尚未连接微信'),
      panelLabel: s.ready ? '已连接' : attention ? '连接未完成' : status.state === 'reconnecting' ? '重连中' : starting ? '启动中' : running ? '连接中' : '未连接',
      hint: s.ready ? '' : status.hint || status.backend?.hint || status.backend?.error || (status.state === 'idle' ? '点击“启动服务”连接微信。' : '正在检查连接。'),
      wechat: Boolean(status.channels?.wechatRunning || status.runtime?.lifecycle?.wechat_running || s.ready),
      pageLabel: s.ready ? '已就绪' : attention ? '未连接' : status.state === 'reconnecting' ? '重连中' : running ? '准备中' : '等待连接',
      buttonDisabled: Boolean(s.connecting || starting || (running && !attention)),
      buttonText: s.ready ? '已连接' : starting || s.connecting ? '启动中…' : attention ? '连接说明' : status.state === 'reconnecting' ? '正在重连…' : running ? '等待微信就绪' : error ? '重试启动' : '启动服务',
    }
  })
}
