import { markRaw, reactive } from 'vue';
import StudioAPI from '../api/studio-api.js';
import { reportUIError } from '../api/diagnostics.js';
import { dateText, durationText, qualityText, safeImage, sizeText } from '../utils/formatters.js';

export const descriptions = {
  find: ['查找视频', '搜索视频、查看作者作品，或粘贴分享链接。'],
  following: ['我的关注', '查看当前微信账号关注的作者，直接选择作品下载。'],
  tasks: ['下载任务', '查看真实下载进度，暂停或继续当前批次。'],
  history: ['下载记录', '下载过的内容，在本机有迹可循。'],
  settings: ['下载设置', '设置视频保存位置，下次打开也会保留。'],
  logs: ['查看日志', '查看本地服务的运行信息，排查连接和下载问题。'],
};

const unfinishedStatuses = ['pending', 'queued', 'downloading', 'running', 'paused'];

// The launcher owns process startup. Polling reports its state but must never
// restart a service the user deliberately stopped.
export function useWorkbench() {
  const state = reactive({
    token: '', api: null, view: 'find', mode: 'video', desktop: null,
    ready: false, serviceReady: false, connecting: false, loading: false,
    query: '', queryText: '', linkText: '', items: [], authors: [], author: null,
    cursor: null, hasMore: false, selected: new Map(), focus: null,
    searching: null, generation: 0, submitting: false,
    batch: null, batchPaused: false, batchBusy: false,
    historyPage: 1, history: null, historyLoading: false, historyGeneration: 0,
    following: { items: [], cursor: null, hasMore: false, total: null, loaded: false },
    followingFilter: '', followingLoading: false, followingError: '', followingErrorCode: null,
    authorSource: '', settings: null, settingsDraft: '', settingsLoading: false,
    settingsSaving: false, settingsPicking: false, settingsMessage: '', settingsError: false, remoteLogsSaving: false,
    statusPolling: false, batchPolling: false, stopped: false, initialized: false,
    notice: null, toast: '', statusText: '正在准备工作台',
    logSource: 'backend', logs: null, logsLoading: false, logsError: '',
  });

  let statusTimer;
  let batchTimer;
  let toastTimer;
  let initialPromise;
  let disposed = false;
  let followingGeneration = 0;
  let logsGeneration = 0;
  const desktopControllers = new Set();
  const apiControllers = new Set();

  function notice(message, success = false) { state.notice = { message, success }; }
  function dismissNotice() { state.notice = null; }
  function statusText(message) { state.statusText = message; }
  function toast(message) {
    clearTimeout(toastTimer);
    state.toast = message;
    toastTimer = setTimeout(() => { state.toast = ''; }, 4200);
  }
  function settingsMessage(message, error = false) {
    state.settingsMessage = message;
    state.settingsError = error;
  }

  async function desktopRequest(path, method = 'GET', body) {
    const controller = new AbortController();
    desktopControllers.add(controller);
    const timeout = setTimeout(() => controller.abort(), path === 'choose-downloads' ? 300000 : path === 'connect' ? 15000 : 10000);
    try {
      const response = await fetch(`/desktop/${path}`, {
        method,
        headers: {
          ...(state.token ? { 'X-Desktop-Token': state.token } : {}),
          ...(body !== undefined ? { 'Content-Type': 'application/json' } : {}),
        },
        body: body === undefined ? undefined : JSON.stringify(body),
        cache: 'no-store', signal: controller.signal,
      });
      const payload = await response.json().catch(() => ({}));
      if (!response.ok || payload.ok === false) throw new Error(payload.error || payload.message || `操作未完成（${response.status}）`);
      return payload;
    } catch (error) {
      if (!disposed && !state.stopped && error.name !== 'AbortError') void reportUIError(error, `desktop:${path.split('?')[0]}`);
      throw error;
    } finally {
      clearTimeout(timeout);
      desktopControllers.delete(controller);
    }
  }

  async function apiRequest(callback) {
    const controller = new AbortController();
    apiControllers.add(controller);
    try { return await callback(controller.signal); }
    finally { apiControllers.delete(controller); }
  }

  function updateConnection(status) {
    const wasReady = state.ready;
    const wasServiceReady = state.serviceReady;
    const previousStatus = state.desktop;
    state.desktop = status;
    state.ready = Boolean(status.channels?.ready);
    state.serviceReady = Boolean(status.backend?.apiReady || status.backend?.ready);
    const starting = Boolean(status.backend?.starting || status.state === 'starting');
    const needsAttention = status.state === 'needs_attention' && !state.ready;
    const changed = previousStatus?.state !== status.state || previousStatus?.hint !== status.hint;
    if (!wasServiceReady && state.serviceReady) {
      void pollBatch();
      if (state.view === 'history') void loadHistory();
    }
    if (!wasReady && state.ready) {
      toast('微信已连接，可以开始查找视频');
      statusText('微信连接已就绪');
      if (state.view === 'following' && !state.following.loaded) void loadFollowing(false);
    }
    if (['error', 'backend_missing'].includes(status.state) && changed) statusText(status.hint || status.backend?.error || '服务启动失败，请查看日志');
    else if (starting && changed) statusText(status.hint || '正在启动本地下载服务');
    else if (needsAttention && changed) statusText(status.hint || '视频号连接未完成，请重新打开连接页面。');
    else if (wasReady && !state.ready) statusText(status.state === 'idle' ? '下载服务已停止' : '微信连接中断，正在等待恢复');
  }

  async function pollStatus() {
    if (state.statusPolling || state.stopped || disposed) return;
    state.statusPolling = true;
    try {
      const status = await desktopRequest('status');
      if (!disposed && !state.stopped) updateConnection(status);
    } catch (error) {
      if (disposed || state.stopped) return;
      updateConnection({ state: 'error', hint: '无法连接工作台服务。请重新打开“视频号下载工作台”。', backend: { running: false }, channels: {} });
      statusText(error.message);
    } finally { state.statusPolling = false; }
  }

  async function connect() {
    if (state.connecting || disposed) return;
    if (!state.token || !state.api) { notice('工作台尚未初始化完成，请重新打开软件。'); return; }
    state.connecting = true;
    dismissNotice();
    statusText('正在连接微信，首次运行请留意系统权限提示');
    try {
      const status = await desktopRequest('connect', 'POST');
      if (!disposed) updateConnection(status);
    } catch (error) { if (!disposed) notice(`连接未完成：${error.message}`); }
    finally { state.connecting = false; await pollStatus(); }
  }

  async function disconnect() {
    if (state.connecting || disposed) return;
    if (state.batch && (state.batch.running > 0 || state.batch.pending > 0) && !window.confirm('当前还有下载任务。停止服务将中断这些任务，确定停止吗？')) return;
    state.connecting = true;
    try {
      await desktopRequest('disconnect', 'POST');
      if (disposed) return;
      state.batch = null;
      state.batchPaused = false;
      toast('下载服务已停止');
      await pollStatus();
    } catch (error) { if (!disposed) notice(error.message); }
    finally { state.connecting = false; }
  }

  function setView(view) {
    if (!Object.prototype.hasOwnProperty.call(descriptions, view)) return;
    state.view = view;
    if (view === 'tasks') void pollBatch();
    if (view === 'history') void loadHistory();
    if (view === 'following' && !state.following.loaded && state.ready) void loadFollowing(false);
    if (view === 'settings' && !state.settings) void loadSettings();
    if (view === 'logs') void loadLogs();
    window.history.replaceState(null, '', `#${view}`);
  }

  function setMode(mode) {
    if (!['video', 'author', 'link'].includes(mode)) return;
    state.searching?.abort();
    state.generation += 1;
    state.mode = mode;
    state.loading = false;
    state.author = null;
    state.query = '';
    state.authorSource = '';
    state.items = [];
    state.authors = [];
    state.selected.clear();
    state.focus = null;
    state.cursor = null;
    state.hasMore = false;
    dismissNotice();
  }

  async function search(append = false) {
    if (!state.ready || !state.api) { notice('请先连接微信，待视频号数据就绪后再查找。'); return; }
    if (state.loading && append) return;
    const query = append ? state.query : (state.mode === 'link' ? state.linkText : state.queryText).trim();
    if (!query && !state.author) { notice(state.mode === 'link' ? '请先粘贴视频号分享链接。' : '请输入要查找的关键词。'); return; }
    state.searching?.abort();
    const controller = new AbortController();
    state.searching = markRaw(controller);
    const generation = ++state.generation;
    state.loading = true;
    dismissNotice();
    if (!append) {
      state.query = query;
      state.items = [];
      state.authors = [];
      state.selected.clear();
      state.focus = null;
      state.cursor = null;
      state.hasMore = false;
    }
    statusText(state.author ? `正在获取 ${state.author.name} 的作品` : '正在查询微信视频号');
    try {
      const options = { signal: controller.signal, cursor: append ? state.cursor : null, pageSize: 20 };
      let result;
      if (state.author) result = await state.api.authorVideos(state.author.username || state.author.id, options);
      else if (state.mode === 'author') result = await state.api.searchAuthors(query, options);
      else if (state.mode === 'link') {
        const urls = [...new Set((query.match(/https?:\/\/[^\s<>"']+/g) || []).map(url => url.replace(/[，。；！？）】》]+$/g, '')))];
        if (!urls.length) throw new Error('没有找到有效链接，请复制视频号的分享链接再试。');
        result = await state.api.resolveLinks(urls, { signal: controller.signal });
      } else result = await state.api.searchVideos(query, options);
      if (generation !== state.generation || disposed) return;
      const collection = state.mode === 'author' && !state.author ? 'authors' : 'items';
      const seen = new Set(state[collection].map(item => String(item.id || item.username)));
      for (const item of result.items || []) {
        const key = String(item.id || item.username || item.sourceURL || '');
        if (key && !seen.has(key)) { state[collection].push(item); seen.add(key); }
      }
      state.cursor = result.nextCursor;
      state.hasMore = Boolean(result.hasMore);
      if (state.items.length && !state.focus) state.focus = state.items[0].id;
      if (result.errors?.length) notice(`${result.errors.length} 条链接未解析成功：${result.errors.map(error => error.message || error.error || '请确认链接有效').join('；')}`);
      statusText(`已找到 ${state[collection].length} ${collection === 'authors' ? '位作者' : '个视频'}`);
    } catch (error) {
      if (generation !== state.generation || disposed || error.name === 'AbortError') return;
      notice(error.message || '查找失败，请确认微信连接正常后重试。');
      statusText('查找未完成');
    } finally {
      if (generation === state.generation) { state.loading = false; state.searching = null; }
    }
  }

  function submitSearch() {
    state.author = null;
    state.authorSource = '';
    return search(false);
  }

  async function showAuthor(id) {
    const author = state.authors.find(item => String(item.id || item.username) === String(id));
    if (!author) return;
    state.author = author;
    state.authorSource = 'search';
    await search(false);
  }

  function backToAuthors() {
    state.searching?.abort();
    state.generation += 1;
    state.loading = false;
    state.author = null;
    state.items = [];
    state.selected.clear();
    state.focus = null;
    if (state.authorSource === 'following') {
      state.authorSource = '';
      setView('following');
      return;
    }
    state.authorSource = '';
    return search(false);
  }

  async function loadFollowing(append = false) {
    if (state.followingLoading || !state.api || !state.ready) return;
    const generation = ++followingGeneration;
    state.followingLoading = true;
    state.followingError = '';
    state.followingErrorCode = null;
    dismissNotice();
    try {
      const result = await apiRequest(signal => state.api.following({ cursor: append ? state.following.cursor : null, signal }));
      if (disposed || generation !== followingGeneration) return;
      const items = append ? [...state.following.items] : [];
      const seen = new Set(items.map(author => author.username || author.id));
      for (const author of result.items) {
        const id = author.username || author.id;
        if (id && !seen.has(id)) { items.push(author); seen.add(id); }
      }
      state.following = { items, total: result.total, cursor: result.nextCursor, hasMore: result.hasMore, loaded: true };
      statusText(`已读取 ${items.length} 位关注作者`);
    } catch (error) {
      if (disposed || generation !== followingGeneration || error.name === 'AbortError') return;
      state.followingError = error.message || '关注列表读取失败，请稍后重试。';
      state.followingErrorCode = error.code;
      notice(state.followingError);
      statusText('关注列表读取未完成');
    } finally { if (generation === followingGeneration) state.followingLoading = false; }
  }

  async function showFollowingAuthor(id) {
    const author = state.following.items.find(item => String(item.username || item.id) === String(id));
    if (!author) return;
    setMode('author');
    state.author = author;
    state.authorSource = 'following';
    state.queryText = author.name;
    setView('find');
    await search(false);
  }

  function inspect(id) { state.focus = String(id); }
  function selectVideo(id, selected) {
    const key = String(id);
    const video = state.items.find(item => String(item.id) === key);
    if (!video || video.canDownload !== true) return;
    if (selected) state.selected.set(key, video);
    else state.selected.delete(key);
    state.focus = video.id;
  }
  function selectAll(selected) {
    for (const video of state.items) {
      if (selected && video.canDownload === true) state.selected.set(String(video.id), video);
      else state.selected.delete(String(video.id));
    }
  }
  function clearSelection() { state.selected.clear(); }
  function downloadSelected() { return download([...state.selected.values()]); }
  function downloadOne(id) {
    const video = state.items.find(item => String(item.id) === String(id));
    if (video) return download([video]);
  }
  async function download(videos) {
    if (state.submitting || !videos.length) return;
    if (!state.ready || !state.api) { notice('微信尚未就绪，请连接后再下载。'); return; }
    state.submitting = true;
    dismissNotice();
    statusText('正在获取最新详情，确认最高可用画质');
    try {
      const result = await apiRequest(signal => state.api.startDownload(videos, { signal }));
      if (disposed) return;
      // Keep the selected rendition visible in the details panel after hydration.
      for (const video of result.videos || []) {
        const index = state.items.findIndex(item => String(item.id) === String(video.id));
        if (index !== -1) state.items[index] = video;
      }
      state.batchPaused = false;
      state.selected.clear();
      toast(`已提交 ${result.total ?? videos.length} 个视频`);
      setView('tasks');
      await pollBatch();
      statusText('下载已提交，进度会自动更新');
    } catch (error) {
      if (disposed || error.name === 'AbortError') return;
      notice(error.message || '下载未开始，请重试。');
      statusText('下载未开始');
    } finally { state.submitting = false; }
  }

  async function pollBatch() {
    if (state.batchPolling || !state.serviceReady || !state.api || state.stopped || disposed) return;
    state.batchPolling = true;
    try {
      const previous = state.batch;
      const batch = await apiRequest(signal => state.api.batchProgress({ signal }));
      if (disposed || state.stopped) return;
      state.batch = batch;
      if (typeof batch.isRunning === 'boolean') state.batchPaused = !batch.isRunning && batch.tasks.some(task => unfinishedStatuses.includes(task.status));
      if (previous?.total && batch.done > previous.done && batch.done + batch.failed >= batch.total) {
        toast(batch.failed ? '本批次处理结束，部分任务失败，请查看详情' : '本批次下载完成');
        state.batchPaused = false;
        if (state.view === 'history') void loadHistory();
      }
    } catch (error) {
      if (!disposed && !state.stopped && state.view === 'tasks') statusText(`暂时无法更新进度：${error.message}`);
    } finally { state.batchPolling = false; }
  }

  async function batchAction(action) {
    if (state.batchBusy || !state.api) return;
    if (action === 'cancel' && !window.confirm('确定取消当前未完成的任务吗？已完成的视频会保留。')) return;
    state.batchBusy = true;
    try {
      if (action === 'pause') { await apiRequest(signal => state.api.pauseBatch({ signal })); state.batchPaused = true; toast('当前批次已暂停'); }
      if (action === 'resume') { await apiRequest(signal => state.api.resumeBatch({ signal })); state.batchPaused = false; toast('正在继续下载'); }
      if (action === 'cancel') { await apiRequest(signal => state.api.cancelBatch({ signal })); state.batchPaused = false; toast('已取消未完成任务'); }
      await pollBatch();
    } catch (error) { if (!disposed && error.name !== 'AbortError') notice(error.message); }
    finally { state.batchBusy = false; }
  }
  const pauseBatch = () => batchAction('pause');
  const resumeBatch = () => batchAction('resume');
  const cancelBatch = () => batchAction('cancel');

  async function loadHistory() {
    if (!state.serviceReady || !state.api || state.historyLoading) return;
    const generation = ++state.historyGeneration;
    state.historyLoading = true;
    try {
      const result = await apiRequest(signal => state.api.downloads({ page: state.historyPage, pageSize: 20, signal }));
      if (generation === state.historyGeneration && !disposed) state.history = result;
    } catch (error) { if (!disposed && error.name !== 'AbortError') notice(`下载记录读取失败：${error.message}`); }
    finally { state.historyLoading = false; }
  }
  function changeHistoryPage(delta) {
    if (state.historyLoading) return;
    if (delta < 0 && state.historyPage > 1) state.historyPage--;
    else if (delta > 0 && state.history?.hasMore) state.historyPage++;
    else return;
    return loadHistory();
  }

  async function setRemoteLogs(enabled) {
    if (!state.settings || state.remoteLogsSaving) return;
    state.remoteLogsSaving = true;
    try {
      const result = await desktopRequest('diagnostics', 'POST', { enabled });
      if (!disposed) {
        state.settings.remoteLogEnabled = result.enabled;
        state.settings.remoteLogAvailable = result.available;
        toast(result.enabled ? '故障日志上报已开启' : '故障日志上报已关闭');
      }
    } catch (error) { if (!disposed) notice(error.message); }
    finally { state.remoteLogsSaving = false; }
  }
  async function loadSettings() {
    if (state.settingsLoading || !state.token) return;
    state.settingsLoading = true;
    settingsMessage('');
    try {
      const settings = await desktopRequest('settings');
      if (disposed) return;
      state.settings = settings;
      state.settingsDraft = settings.downloadsDir || '';
    } catch (error) { if (!disposed) settingsMessage(`无法读取保存位置：${error.message}`, true); }
    finally { state.settingsLoading = false; }
  }
  async function chooseDownloadDirectory() {
    if (state.settingsPicking || !state.settings) return;
    state.settingsPicking = true;
    settingsMessage('请在文件夹选择窗口中选择目录。');
    try {
      const result = await desktopRequest('choose-downloads', 'POST');
      if (disposed) return;
      if (!result.cancelled && result.path) { state.settingsDraft = result.path; settingsMessage('已选择文件夹，点击保存后生效。'); }
      else settingsMessage('已取消选择，保存位置未变。');
    } catch (error) { if (!disposed) settingsMessage(`未能选择文件夹：${error.message}。也可以直接输入完整路径。`, true); }
    finally { state.settingsPicking = false; }
  }
  function resetDownloadDirectory() {
    if (!state.settings) return;
    state.settingsDraft = state.settings.defaultDownloadsDir || '';
    settingsMessage('点击保存后使用默认目录。');
  }
  async function saveDownloadDirectory() {
    if (state.settingsSaving || !state.settings) return;
    const downloadsDir = state.settingsDraft.trim();
    if (!downloadsDir) { settingsMessage('请选择文件夹或输入完整路径。', true); return; }
    state.settingsSaving = true;
    settingsMessage('正在保存…');
    try {
      const result = await desktopRequest('settings', 'POST', { downloadsDir });
      if (disposed) return;
      state.settings = { ...state.settings, ...result };
      state.settingsDraft = result.downloadsDir;
      if (state.desktop) state.desktop.downloadsDir = result.downloadsDir;
      settingsMessage(result.reconnectRequired ? '保存位置已更新，正在重新连接下载服务。' : '保存位置已更新，新下载会保存在这个文件夹。');
      await pollStatus();
      if (result.reconnectRequired) await connect();
    } catch (error) { if (!disposed) settingsMessage(error.message, true); }
    finally { state.settingsSaving = false; }
  }

  async function openDownloads() {
    try { await desktopRequest('open-downloads', 'POST'); }
    catch (error) { if (!disposed) notice(error.message); }
  }
  async function loadLogs(source = state.logSource) {
    if (!state.token || disposed || !['desktop', 'backend', 'diagnostics'].includes(source)) return;
    const generation = ++logsGeneration;
    if (state.logSource !== source) state.logs = null;
    state.logSource = source;
    state.logsLoading = true;
    state.logsError = '';
    try {
      const result = await desktopRequest(`logs?source=${source}`);
      if (disposed || generation !== logsGeneration) return;
      state.logs = result;
    } catch (error) {
      if (!disposed && generation === logsGeneration) state.logsError = `日志读取失败：${error.message}`;
    } finally { if (generation === logsGeneration) state.logsLoading = false; }
  }
  async function openLogFolder() {
    try { await desktopRequest('open-logs', 'POST', { source: state.logSource }); }
    catch (error) { if (!disposed) notice(error.message); }
  }
  async function copyLogs() {
    if (!state.logs?.text || state.logsLoading) return;
    try {
      await navigator.clipboard.writeText(state.logs.text);
      if (!disposed) toast('日志已复制');
    } catch {
      if (!disposed) notice('无法自动复制，请点击日志内容后按 Ctrl+A、Ctrl+C 复制。');
    }
  }
  async function exportDiagnostics() {
    await loadLogs('diagnostics');
    if (disposed || state.logsError || state.logs?.source !== 'diagnostics') return;
    const url = URL.createObjectURL(new Blob(['\uFEFF', state.logs.text], { type: 'text/plain;charset=utf-8' }));
    const link = document.createElement('a');
    link.href = url;
    link.download = `工作台诊断-${new Date().toISOString().replace(/[:.]/g, '-')}.txt`;
    document.body.appendChild(link);
    link.click();
    link.remove();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
  }
  async function openWeChat() {
    notice('请在微信中手动打开视频号，工作台会自动检测连接。');
  }

  async function refreshWeChat() {
    try {
      await desktopRequest('refresh-wechat', 'POST');
      if (disposed) return;
      followingGeneration++;
      state.followingLoading = false;
      state.following.loaded = false;
      toast('已请求刷新微信连接，连接恢复后会重新读取');
    } catch (error) { if (!disposed) notice(error.message); }
  }

  function suspend() {
    state.stopped = true;
    state.searching?.abort();
    for (const controller of desktopControllers) controller.abort();
    for (const controller of apiControllers) controller.abort();
  }
  function resume() {
    if (disposed) return;
    state.stopped = false;
    void pollStatus();
  }
  function init() {
    if (initialPromise) return initialPromise;
    if (disposed) return Promise.resolve();
    window.addEventListener('pagehide', suspend);
    window.addEventListener('pageshow', resume);
    initialPromise = (async () => {
      setView(window.location.hash.slice(1) || 'find');
      try {
        const session = await desktopRequest('session');
        if (disposed) return;
        if (!session.token) throw new Error('无法建立本地工作台会话。');
        state.token = session.token;
        state.api = markRaw(new StudioAPI({ desktopToken: state.token }));
        await pollStatus();
        if (state.view === 'settings' && !state.settings) await loadSettings();
        if (state.view === 'logs' && !state.logs) await loadLogs();
        state.initialized = true;
      } catch (error) {
        if (!disposed) notice(`工作台初始化失败：${error.message}。请使用桌面启动器打开此页面。`);
      }
      if (disposed) return;
      statusTimer = setInterval(pollStatus, 1000);
      batchTimer = setInterval(() => { if (!document.hidden || state.batch?.running) void pollBatch(); }, 1800);
    })();
    return initialPromise;
  }
  function dispose() {
    if (disposed) return;
    disposed = true;
    suspend();
    state.generation++;
    state.historyGeneration++;
    followingGeneration++;
    logsGeneration++;
    clearInterval(statusTimer);
    clearInterval(batchTimer);
    clearTimeout(toastTimer);
    window.removeEventListener('pagehide', suspend);
    window.removeEventListener('pageshow', resume);
    state.token = '';
    state.api = null;
  }

  return {
    state, descriptions, init, dispose, setView, setMode, search, submitSearch,
    inspect, selectVideo, selectAll, clearSelection, showAuthor, backToAuthors,
    showFollowingAuthor, loadFollowing, download, downloadOne, downloadSelected,
    pauseBatch, resumeBatch, cancelBatch, loadHistory, changeHistoryPage,
    loadSettings, setRemoteLogs, chooseDownloadDirectory, saveDownloadDirectory, resetDownloadDirectory,
    connect, disconnect, openDownloads, openWeChat, refreshWeChat, refreshWechat: refreshWeChat,
    loadLogs, openLogFolder, copyLogs, exportDiagnostics,
    notice, dismissNotice, toast, pollStatus, pollBatch,
    dateText, durationText, sizeText, qualityText, safeImage,
  };
}
